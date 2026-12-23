package handler

import (
	"context"
	"io"
	"net/http"
	"strings"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/directory"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ===== Import CSV (HU-DIR-2) =====

type importCSVResult struct {
	ImportedCount int                  `json:"importedCount"`
	UpdatedCount  int                  `json:"updatedCount"`
	Errors        []directory.RowError `json:"errors"`
}

// ImportCSV es POST /api/directory/import-csv (multipart: file, y opcional
// organizationId como organización por defecto para filas sin "Empresa").
// Upsert por correo (índice ciego) o por nombre+organización, como el legacy.
// Una fila con error se reporta y se omite; nunca aborta el resto.
func (h *DirectoryHandler) ImportCSV(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	r.Body = http.MaxBytesReader(w, r.Body, maxCSVBytes+64<<10)
	if err := r.ParseMultipartForm(maxCSVBytes); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "adjunta el CSV en el campo 'file' (máximo 2MB)")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "falta el archivo en el campo 'file'")
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxCSVBytes+1))
	if err != nil || len(raw) > maxCSVBytes {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el archivo supera los 2MB")
		return
	}

	var defaultOrg *uuid.UUID
	if v := r.FormValue("organizationId"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-parameter", "organizationId inválido")
			return
		}
		if _, err := h.Queries.GetOrganization(ctx, id); err != nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-parameter", "la organización por defecto no existe")
			return
		}
		defaultOrg = &id
	}

	rows, parseErrors := directory.ParseCSV(string(raw))
	if len(rows) == 0 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-csv", "no se encontraron filas válidas para importar"+firstRowError(parseErrors))
		return
	}
	res := importCSVResult{Errors: append([]directory.RowError{}, parseErrors...)}

	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo abrir la transacción")
		return
	}
	defer tx.Rollback(ctx)
	orgCache := map[string]uuid.UUID{}

	for _, row := range rows {
		created, rowErr := h.importRow(ctx, tx, row, defaultOrg, orgCache)
		switch {
		case rowErr != "":
			res.Errors = append(res.Errors, directory.RowError{Line: row.Line, Reason: rowErr})
		case created:
			res.ImportedCount++
		default:
			res.UpdatedCount++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo confirmar la importación")
		return
	}
	level := audit.LevelInfo
	if len(res.Errors) > 0 {
		level = audit.LevelWarn
	}
	h.AuditLog.Log(ctx, "directory.import_csv", level, audit.Success(), map[string]any{
		"importedCount": res.ImportedCount, "updatedCount": res.UpdatedCount, "errorCount": len(res.Errors),
	})
	writeData(w, http.StatusOK, res)
}

func firstRowError(errs []directory.RowError) string {
	if len(errs) == 0 {
		return ""
	}
	return ": " + errs[0].Reason
}

// importRow procesa una fila en su propio savepoint: si falla, se deshace
// sola sin abortar la transacción del resto del archivo.
func (h *DirectoryHandler) importRow(ctx context.Context, tx pgx.Tx, row directory.Row, defaultOrg *uuid.UUID, orgCache map[string]uuid.UUID) (created bool, rowErr string) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return false, "error interno"
	}
	defer sp.Rollback(ctx)
	q := db.New(sp)

	var orgID uuid.UUID
	switch {
	case row.Organization != "":
		key := strings.ToLower(row.Organization)
		if cached, ok := orgCache[key]; ok {
			orgID = cached
		} else {
			org, err := q.FindOrganizationByNameOrCode(ctx, row.Organization)
			if err != nil {
				return false, "la organización '" + row.Organization + "' no existe (créala primero o usa su código)"
			}
			orgID, orgCache[key] = org.ID, org.ID
		}
	case defaultOrg != nil:
		orgID = *defaultOrg
	default:
		return false, "sin organización: completa la columna Empresa o elige una organización por defecto"
	}

	var existingID uuid.UUID
	var existingSource db.ContactSource
	found := false
	if row.Email != "" {
		if c, err := q.FindContactByEmailHash(ctx, pgtype.Text{String: h.Crypto.BlindIndex(row.Email), Valid: true}); err == nil {
			existingID, existingSource, found = c.ID, c.Source, true
		}
	}
	if !found {
		if c, err := q.FindContactByNameAndOrg(ctx, db.FindContactByNameAndOrgParams{OrganizationID: orgID, Name: row.Name}); err == nil {
			existingID, existingSource, found = c.ID, c.Source, true
		}
	}
	if found && existingSource == db.ContactSourceUserSync {
		return false, "contacto sincronizado desde Usuarios: no se actualiza por CSV"
	}

	scope := db.ContactScope(row.Scope)
	contactID := existingID
	if found {
		fav := row.IsFavorite
		if _, err := q.UpdateContact(ctx, db.UpdateContactParams{
			ID: existingID, OrganizationID: pgtype.UUID{Bytes: orgID, Valid: true}, Name: pgtype.Text{String: row.Name, Valid: true},
			Position: nonEmptyText(&row.Position), Specialty: nonEmptyText(&row.Specialty),
			Scope: db.NullContactScope{ContactScope: scope, Valid: true}, IsFavorite: optionalBool(&fav),
		}); err != nil {
			return false, "no se pudo actualizar: " + err.Error()
		}
	} else {
		contactID, err = q.CreateContact(ctx, db.CreateContactParams{
			OrganizationID: orgID, Name: row.Name, Position: nonEmptyText(&row.Position), Specialty: nonEmptyText(&row.Specialty),
			Scope: scope, Source: db.ContactSourceCsvImport, IsFavorite: row.IsFavorite, Kind: contactKindOf(row.List),
		})
		if err != nil {
			return false, "no se pudo crear: " + err.Error()
		}
	}
	for kind, value := range map[string]string{"email": row.Email, "phone": row.Phone} {
		if value != "" {
			if err := h.setPrimaryValue(ctx, q, contactID, kind, value); err != nil {
				return false, err.Error()
			}
		}
	}
	if err := h.syncPrimaryChannels(ctx, q, contactID); err != nil {
		return false, "error interno al indexar canales"
	}
	if err := sp.Commit(ctx); err != nil {
		return false, "error interno"
	}
	return !found, ""
}

// ===== Consolidación de duplicados =====

type mergeResult struct {
	ConsolidatedCount int `json:"consolidatedCount"`
	MergedContacts    int `json:"mergedContacts"`
}

// MergeDuplicates es POST /api/directory/merge-duplicates (admin): une
// contactos con el mismo correo, el mismo teléfono (índices ciegos) o el
// mismo nombre dentro de la misma organización (directory.GroupDuplicates).
// El principal es el más completo (a igualdad, el más antiguo; y siempre el
// sincronizado desde Usuarios si hay uno). Los demás le ceden canales y
// membresías de equipo y quedan desactivados (no se borran).
func (h *DirectoryHandler) MergeDuplicates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var res mergeResult
	err := h.inTx(ctx, func(q *db.Queries) error {
		list, err := q.ListContactsForDedupe(ctx)
		if err != nil {
			return err
		}
		byID := map[string]db.ListContactsForDedupeRow{}
		records := make([]directory.Record, 0, len(list))
		for _, c := range list {
			byID[c.ID.String()] = c
			records = append(records, directory.Record{
				ID: c.ID.String(), EmailHash: c.EmailHash.String, PhoneHash: c.PhoneHash.String,
				NormName: directory.NormalizeName(c.Name), OrganizationID: c.OrganizationID.String(),
			})
		}
		for _, group := range directory.GroupDuplicates(records) {
			primary := byID[group[0]]
			for _, id := range group[1:] {
				c := byID[id]
				better := c.Completeness > primary.Completeness
				if primary.Source != db.ContactSourceUserSync && (c.Source == db.ContactSourceUserSync || better) {
					primary = c
				}
			}
			for _, id := range group {
				dup := byID[id]
				if dup.ID == primary.ID {
					continue
				}
				if err := q.FillContactFromDuplicate(ctx, db.FillContactFromDuplicateParams{PrimaryID: primary.ID, DuplicateID: dup.ID}); err != nil {
					return err
				}
				if err := q.MoveContactChannels(ctx, db.MoveContactChannelsParams{PrimaryID: pgtype.UUID{Bytes: primary.ID, Valid: true}, DuplicateID: pgtype.UUID{Bytes: dup.ID, Valid: true}}); err != nil {
					return err
				}
				if err := q.MoveTeamMemberships(ctx, db.MoveTeamMembershipsParams{PrimaryID: pgtype.UUID{Bytes: primary.ID, Valid: true}, DuplicateID: pgtype.UUID{Bytes: dup.ID, Valid: true}}); err != nil {
					return err
				}
				if err := q.DeactivateLeftoverMemberships(ctx, pgtype.UUID{Bytes: dup.ID, Valid: true}); err != nil {
					return err
				}
				if _, err := q.SoftDeleteContact(ctx, dup.ID); err != nil {
					return err
				}
				res.MergedContacts++
			}
			if err := h.dedupeChannels(ctx, q, primary.ID); err != nil {
				return err
			}
			if err := h.syncPrimaryChannels(ctx, q, primary.ID); err != nil {
				return err
			}
			res.ConsolidatedCount++
		}
		return nil
	})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo consolidar el directorio")
		return
	}
	h.AuditLog.Log(ctx, "directory.merge_duplicates", audit.LevelWarn, audit.Success(), map[string]any{
		"consolidatedCount": res.ConsolidatedCount, "mergedContacts": res.MergedContacts,
	})
	writeData(w, http.StatusOK, res)
}

// dedupeChannels quita canales repetidos (mismo tipo y valor normalizado) que
// quedan al juntar dos contactos que tenían el mismo correo o teléfono.
func (h *DirectoryHandler) dedupeChannels(ctx context.Context, q *db.Queries, contactID uuid.UUID) error {
	chans, err := q.ListChannelsForContacts(ctx, []uuid.UUID{contactID})
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, c := range chans {
		value := h.decrypt(pgtype.Text{String: c.ValueEncrypted, Valid: true})
		key := string(c.ChannelType) + "|" + directory.NormalizeEmail(value)
		if isPhoneChannel(string(c.ChannelType)) {
			key = string(c.ChannelType) + "|" + directory.NormalizePhone(value)
		}
		if seen[key] {
			if _, err := q.DeleteContactChannel(ctx, db.DeleteContactChannelParams{ID: c.ID, ContactID: pgtype.UUID{Bytes: contactID, Valid: true}}); err != nil {
				return err
			}
			continue
		}
		seen[key] = true
	}
	return nil
}

// ImportContactChannels agrega correo y teléfono a un contacto con las
// mismas reglas del alta del Directorio: normalización, cifrado, canal
// preferido (el teléfono si hay; si no, el correo) e índices ciegos. Lo usa
// el ETL del legacy (spec/13) para que un contacto migrado sea idéntico a
// uno creado en la app. Devuelve los valores descartados (formato inválido)
// como motivos, sin el dato.
func ImportContactChannels(ctx context.Context, q *db.Queries, box *crypto.Box, contactID uuid.UUID, email, phone string) ([]string, error) {
	h := &DirectoryHandler{Crypto: box}
	var problems []string
	phoneOK := false
	if strings.TrimSpace(phone) != "" {
		clean, problem := normalizeChannel(channelInput{ChannelType: "call", Value: phone, Preferred: true})
		if problem != "" {
			problems = append(problems, "teléfono inválido")
		} else {
			if err := h.createChannel(ctx, q, contactID, clean); err != nil {
				return problems, err
			}
			phoneOK = true
		}
	}
	if strings.TrimSpace(email) != "" {
		clean, problem := normalizeChannel(channelInput{ChannelType: "email", Value: email, Preferred: !phoneOK})
		if problem != "" {
			problems = append(problems, "correo inválido")
		} else if err := h.createChannel(ctx, q, contactID, clean); err != nil {
			return problems, err
		}
	}
	return problems, h.syncPrimaryChannels(ctx, q, contactID)
}
