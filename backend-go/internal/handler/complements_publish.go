package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/complements"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Upload recibe el ZIP, lo analiza y lo guarda 24 h para revisarlo y
// previsualizarlo antes de publicar. Nada toca el disco.
func (h *ComplementsHandler) Upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, complements.MaxZipBytes+1<<20)
	file, header, err := r.FormFile("file")
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "falta el archivo .zip (o pesa más de 25 MB)")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, complements.MaxZipBytes+1))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "no se pudo leer el archivo")
		return
	}
	analysis, _, err := complements.Analyze(header.Filename, data)
	if err != nil {
		if complements.IsInvalid(err) {
			h.AuditLog.Log(r.Context(), "complement.upload", audit.LevelWarn, audit.Failure(err.Error()), map[string]any{"filename": header.Filename})
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-zip", err.Error())
			return
		}
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo analizar el ZIP")
		return
	}
	raw, _ := json.Marshal(analysis)
	user, _ := middleware.UserFromContext(r.Context())
	up, err := h.Queries.CreateComplementUpload(r.Context(), db.CreateComplementUploadParams{
		Filename: header.Filename, Analysis: raw, Content: data, UploadedBy: pgtype.UUID{Bytes: user.ID, Valid: true},
	})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar el ZIP")
		return
	}
	h.AuditLog.Log(r.Context(), "complement.upload", audit.LevelInfo, audit.Success(), map[string]any{
		"uploadId": up.ID.String(), "filename": header.Filename, "stack": analysis.Stack, "publishable": analysis.Publishable,
		"files": analysis.Files, "bytes": analysis.Bytes, "sha256": analysis.SHA256,
	})
	status := http.StatusCreated
	if !analysis.Publishable {
		status = http.StatusUnprocessableEntity
	}
	writeData(w, status, map[string]any{"uploadId": up.ID, "analysis": analysis, "expiresAt": up.ExpiresAt.Time})
}

// Preview entrega un enlace de un solo uso a la vista previa del ZIP.
func (h *ComplementsHandler) Preview(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-path", "id inválido")
		return
	}
	if _, err := h.Queries.GetComplementUpload(r.Context(), id); err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "la subida no existe o ya venció")
		return
	}
	user, _ := middleware.UserFromContext(r.Context())
	ticket, _ := h.Signer.Issue(complements.KindPreview, "preview:"+id.String(), user.ID, user.Role, complements.EmbedTTL)
	writeData(w, http.StatusOK, map[string]string{
		"previewUrl": strings.TrimRight(h.OriginURL, "/") + "/p/" + id.String() + "/index.html?embed=" + url.QueryEscape(ticket),
		"origin":     complements.Origin(h.OriginURL),
	})
}

type publishRequest struct {
	Slug                      string      `json:"slug"`
	Name                      string      `json:"name"`
	Description               string      `json:"description"`
	Icon                      string      `json:"icon"`
	ConnectHosts              []string    `json:"connectHosts"`
	VisibleRoles              []string    `json:"visibleRoles"`
	VisiblePermissionGroupIDs []uuid.UUID `json:"visiblePermissionGroupIds"`
}

// Publish publica (o actualiza) un complemento estático a partir de una
// subida: reemplaza sus archivos en la base, en una transacción.
func (h *ComplementsHandler) Publish(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-path", "id inválido")
		return
	}
	var req publishRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	req.Slug, req.Name = strings.TrimSpace(req.Slug), strings.TrimSpace(req.Name)
	hosts, reason := cleanHosts(req.ConnectHosts)
	roles, roleReason := cleanRoles(req.VisibleRoles)
	switch {
	case !complements.ValidSlug(req.Slug):
		reason = "el identificador usa minúsculas, números y guiones (2 a 41 caracteres)"
	case req.Name == "" || len([]rune(req.Name)) > 80:
		reason = "el nombre es obligatorio (máximo 80 caracteres)"
	case roleReason != "":
		reason = roleReason
	}
	if reason != "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", reason)
		return
	}
	up, err := h.Queries.GetComplementUpload(r.Context(), id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "la subida no existe o ya venció")
		return
	}
	analysis, files, err := complements.Analyze(up.Filename, up.Content)
	if err != nil || !analysis.Publishable {
		problemdetails.Write(w, r, http.StatusUnprocessableEntity, "not-publishable", "este ZIP no se puede publicar como complemento estático")
		return
	}
	user, _ := middleware.UserFromContext(r.Context())
	ctx := r.Context()
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo publicar")
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := h.Queries.WithTx(tx)

	status := http.StatusCreated
	existing, err := q.GetComplementBySlug(ctx, req.Slug)
	var saved db.Complement
	switch {
	case err == nil && existing.SourceType == db.ComplementSourceManual:
		problemdetails.Write(w, r, http.StatusConflict, "slug-in-use", "ese identificador ya lo usa un complemento servicio")
		return
	case err == nil:
		status = http.StatusOK
		saved, err = q.UpdateComplement(ctx, db.UpdateComplementParams{
			Slug: existing.Slug, Name: req.Name, Description: optText(req.Description), Icon: iconOr(req.Icon, existing.Icon),
			Status: existing.Status, EntryPath: "index.html", BaseUrl: existing.BaseUrl, InternalBaseUrl: existing.InternalBaseUrl,
			HealthPath: existing.HealthPath, Scopes: existing.Scopes, AllowedCollections: existing.AllowedCollections,
			ConnectHosts: hosts, VisibleRoles: roles, VisiblePermissionGroupIds: nonNilUUIDs(req.VisiblePermissionGroupIDs),
		})
	case errors.Is(err, pgx.ErrNoRows):
		saved, err = q.CreateComplement(ctx, db.CreateComplementParams{
			Slug: req.Slug, Name: req.Name, Description: optText(req.Description), Icon: iconOr(req.Icon, "extension"),
			SourceType: db.ComplementSourceZipStatic, Status: db.ComplementStatusActive, EntryPath: "index.html",
			Scopes: []string{}, AllowedCollections: []string{}, ConnectHosts: hosts, VisibleRoles: roles,
			VisiblePermissionGroupIds: nonNilUUIDs(req.VisiblePermissionGroupIDs), CreatedBy: pgtype.UUID{Bytes: user.ID, Valid: true},
		})
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo publicar")
		return
	}
	if err := q.DeleteComplementFiles(ctx, saved.ID); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo publicar")
		return
	}
	for _, f := range files {
		if err := q.InsertComplementFile(ctx, db.InsertComplementFileParams{
			ComplementID: saved.ID, Path: f.Path, ContentType: f.ContentType, Sha256: f.SHA256, Content: f.Content,
		}); err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar "+f.Path)
			return
		}
	}
	if err := q.SetComplementArtifact(ctx, db.SetComplementArtifactParams{
		ID: saved.ID, ArtifactSha256: pgtype.Text{String: analysis.SHA256, Valid: true},
		ArtifactBytes: pgtype.Int8{Int64: analysis.Bytes, Valid: true}, ArtifactFiles: pgtype.Int4{Int32: int32(analysis.Files), Valid: true},
	}); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo publicar")
		return
	}
	logged("DeleteComplementUpload", q.DeleteComplementUpload(ctx, id))
	if err := tx.Commit(ctx); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo publicar")
		return
	}
	h.previews.forget(id.String())
	meta := map[string]any{
		"slug": saved.Slug, "files": analysis.Files, "bytes": analysis.Bytes, "sha256": analysis.SHA256, "update": status == http.StatusOK,
	}
	if analysis.Manifest != nil {
		meta["manifestVersion"] = analysis.Manifest.Version
	}
	h.AuditLog.Log(ctx, "complement.published", audit.LevelWarn, audit.Success(), meta)
	fresh, err := h.Queries.GetComplementBySlug(ctx, saved.Slug)
	if err != nil {
		fresh = saved
	}
	// Lo que declara su complement.json: lo nuevo queda por revisar (10i).
	if withManifest, err := h.applyManifest(ctx, fresh, analysis.Manifest, user.ID); err == nil {
		fresh = withManifest
	}
	writeData(w, status, h.detailDTO(ctx, fresh))
}

type manualRequest struct {
	Slug                      string      `json:"slug"`
	Name                      string      `json:"name"`
	Description               string      `json:"description"`
	Icon                      string      `json:"icon"`
	BaseURL                   string      `json:"baseUrl"`
	InternalBaseURL           string      `json:"internalBaseUrl"`
	HealthPath                string      `json:"healthPath"`
	EntryPath                 string      `json:"entryPath"`
	Scopes                    []string    `json:"scopes"`
	AllowedCollections        []string    `json:"allowedCollections"`
	VisibleRoles              []string    `json:"visibleRoles"`
	VisiblePermissionGroupIDs []uuid.UUID `json:"visiblePermissionGroupIds"`
}

// CreateManual registra un complemento servicio (corre aparte, en cualquier
// lenguaje) y devuelve su token de aplicación una sola vez.
func (h *ComplementsHandler) CreateManual(w http.ResponseWriter, r *http.Request) {
	var req manualRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	req.Slug, req.Name = strings.TrimSpace(req.Slug), strings.TrimSpace(req.Name)
	roles, reason := cleanRoles(req.VisibleRoles)
	scopes, scopeReason := cleanList(req.Scopes, complementScopes, "permiso")
	collections, colReason := cleanList(req.AllowedCollections, complementCollections, "colección")
	entry := strings.TrimSpace(req.EntryPath)
	if entry == "" {
		entry = "/"
	}
	health := strings.TrimSpace(req.HealthPath)
	if health == "" {
		health = "/health"
	}
	switch {
	case !complements.ValidSlug(req.Slug):
		reason = "el identificador usa minúsculas, números y guiones (2 a 41 caracteres)"
	case req.Name == "" || len([]rune(req.Name)) > 80:
		reason = "el nombre es obligatorio (máximo 80 caracteres)"
	case !validServiceURL(req.BaseURL):
		reason = "la dirección del servicio debe ser http:// o https://"
	case req.InternalBaseURL != "" && !validServiceURL(req.InternalBaseURL):
		reason = "la dirección interna debe ser http:// o https://"
	case !strings.HasPrefix(health, "/") || !strings.HasPrefix(entry, "/"):
		reason = "la ruta de salud y la de entrada empiezan con /"
	case scopeReason != "":
		reason = scopeReason
	case colReason != "":
		reason = colReason
	}
	if reason != "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", reason)
		return
	}
	user, _ := middleware.UserFromContext(r.Context())
	c, err := h.Queries.CreateComplement(r.Context(), db.CreateComplementParams{
		Slug: req.Slug, Name: req.Name, Description: optText(req.Description), Icon: iconOr(req.Icon, "extension"),
		SourceType: db.ComplementSourceManual, Status: db.ComplementStatusActive, EntryPath: entry,
		BaseUrl: optText(strings.TrimRight(req.BaseURL, "/")), InternalBaseUrl: optText(strings.TrimRight(req.InternalBaseURL, "/")),
		HealthPath: optText(health), Scopes: scopes, AllowedCollections: collections, ConnectHosts: []string{},
		VisibleRoles: roles, VisiblePermissionGroupIds: nonNilUUIDs(req.VisiblePermissionGroupIDs),
		CreatedBy: pgtype.UUID{Bytes: user.ID, Valid: true},
	})
	if err != nil {
		if isUniqueViolation(err) {
			problemdetails.Write(w, r, http.StatusConflict, "slug-in-use", "ese identificador ya está en uso")
			return
		}
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo registrar el complemento")
		return
	}
	token, err := h.issueToken(r.Context(), c.Slug)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "se registró pero no se pudo emitir su token: regenéralo desde su ficha")
		return
	}
	h.AuditLog.Log(r.Context(), "complement.registered", audit.LevelWarn, audit.Success(), map[string]any{"slug": c.Slug, "baseUrl": req.BaseURL, "scopes": scopes})
	c, _ = h.Queries.GetComplementBySlug(r.Context(), c.Slug)
	out := map[string]any{"applicationToken": token}
	// Lo que declara su complement.json (10i). Si todavía no responde, se
	// lee después con «Leer de nuevo».
	if m, err := h.fetchManifest(r.Context(), c); err != nil {
		out["manifestError"] = err.Error()
	} else if m != nil {
		if saved, err := h.applyManifest(r.Context(), c, m, user.ID); err == nil {
			c = saved
		}
	}
	out["complement"] = h.detailDTO(r.Context(), c)
	writeData(w, http.StatusCreated, out)
}

func (h *ComplementsHandler) issueToken(ctx context.Context, slug string) (string, error) {
	token, err := h.JWT.IssueComplement(slug, applicationTokenTTL)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(token))
	if err := h.Queries.SetComplementToken(ctx, db.SetComplementTokenParams{Slug: slug, TokenHash: pgtype.Text{String: hex.EncodeToString(sum[:]), Valid: true}}); err != nil {
		return "", err
	}
	return token, nil
}

// RegenerateToken emite un token nuevo; el anterior deja de servir.
func (h *ComplementsHandler) RegenerateToken(w http.ResponseWriter, r *http.Request) {
	c, ok := h.bySlug(w, r)
	if !ok {
		return
	}
	if c.SourceType != db.ComplementSourceManual {
		problemdetails.Write(w, r, http.StatusBadRequest, "not-a-service", "solo los complementos servicio tienen token")
		return
	}
	token, err := h.issueToken(r.Context(), c.Slug)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo emitir el token")
		return
	}
	h.AuditLog.Log(r.Context(), "complement.token.regenerated", audit.LevelWarn, audit.Success(), map[string]any{"slug": c.Slug})
	writeData(w, http.StatusOK, map[string]string{"applicationToken": token})
}
