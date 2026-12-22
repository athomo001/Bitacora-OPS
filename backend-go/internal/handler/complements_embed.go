package handler

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/complements"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ===== Usuarios =====

// visibleTo aplica la visibilidad: sin roles ni grupos marcados lo ven
// todos; si no, basta un rol o un grupo. El admin ve todos.
func visibleTo(c db.Complement, role string, groups map[uuid.UUID]bool) bool {
	if role == "admin" || (len(c.VisibleRoles) == 0 && len(c.VisiblePermissionGroupIds) == 0) {
		return true
	}
	if slices.Contains(c.VisibleRoles, role) {
		return true
	}
	for _, g := range c.VisiblePermissionGroupIds {
		if groups[g] {
			return true
		}
	}
	return false
}

func (h *ComplementsHandler) userGroups(ctx context.Context, userID uuid.UUID) map[uuid.UUID]bool {
	out := map[uuid.UUID]bool{}
	groups, err := h.Queries.ListUserPermissionGroups(ctx, userID)
	if err != nil {
		return out
	}
	for _, g := range groups {
		out[g.ID] = true
	}
	return out
}

type activeComplementDTO struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	Icon       string `json:"icon"`
	Status     string `json:"status"`
	SourceType string `json:"sourceType"`
	Circuit    string `json:"circuit"`
}

// Active alimenta el menú: los complementos que este usuario ve.
func (h *ComplementsHandler) Active(w http.ResponseWriter, r *http.Request) {
	user, _ := middleware.UserFromContext(r.Context())
	list, err := h.Queries.ListVisibleComplementCandidates(r.Context())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron listar los complementos")
		return
	}
	groups := h.userGroups(r.Context(), user.ID)
	out := []activeComplementDTO{}
	for _, c := range list {
		if !visibleTo(c, user.Role, groups) {
			continue
		}
		dto := activeComplementDTO{Slug: c.Slug, Name: c.Name, Icon: c.Icon, Status: string(c.Status), SourceType: string(c.SourceType), Circuit: complements.CircuitClosed}
		if c.SourceType == db.ComplementSourceManual {
			dto.Circuit, _ = h.Breaker.State(c.Slug)
		}
		out = append(out, dto)
	}
	writeData(w, http.StatusOK, out)
}

// visibleComplement lee el complemento de la ruta y exige que el usuario
// lo vea y que esté activo.
func (h *ComplementsHandler) visibleComplement(w http.ResponseWriter, r *http.Request) (db.Complement, middleware.AuthenticatedUser, bool) {
	user, _ := middleware.UserFromContext(r.Context())
	c, ok := h.bySlug(w, r)
	if !ok {
		return db.Complement{}, user, false
	}
	if c.Status == db.ComplementStatusDisabled || !visibleTo(c, user.Role, h.userGroups(r.Context(), user.ID)) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "complemento no encontrado")
		return db.Complement{}, user, false
	}
	if c.Status == db.ComplementStatusMaintenance {
		problemdetails.Write(w, r, http.StatusConflict, "maintenance", "el complemento está en mantenimiento")
		return db.Complement{}, user, false
	}
	return c, user, true
}

// Embed entrega la dirección del iframe: para un estático, un enlace de un
// solo uso al origen aislado; para un servicio, su propia dirección.
//
// Con cuerpo {slot, objectType, objectId} abre una ranura aprobada (10i): la
// página, la pestaña, la acción o la barra, con la ficha abierta.
func (h *ComplementsHandler) Embed(w http.ResponseWriter, r *http.Request) {
	c, user, ok := h.visibleComplement(w, r)
	if !ok {
		return
	}
	req, okBody := readEmbedRequest(r)
	if !okBody {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	m, eff := effectiveOf(c)
	slotFile, object := "", ""
	if req.Slot != "" {
		p, target, ok := slotPath(m, eff, req.Slot)
		if !ok {
			problemdetails.Write(w, r, http.StatusNotFound, "not-found", "esa parte del complemento no está aprobada")
			return
		}
		slotFile = p
		if target != "" {
			if _, err := uuid.Parse(req.ObjectID); err != nil || req.ObjectType != target {
				problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "falta la ficha abierta ("+target+")")
				return
			}
			object = target + ":" + req.ObjectID
		}
	}
	out := map[string]any{"settings": publicSettings(m, eff, settingsOf(c))}
	if object != "" {
		out["object"] = map[string]string{"type": req.ObjectType, "id": req.ObjectID}
	}
	meta := map[string]any{"slug": c.Slug}
	if req.Slot != "" {
		meta["slot"] = req.Slot
	}
	if c.SourceType == db.ComplementSourceManual {
		if state, _ := h.Breaker.State(c.Slug); state == complements.CircuitOpen {
			problemdetails.Write(w, r, http.StatusServiceUnavailable, "circuit-open", "el servicio del complemento no responde")
			return
		}
		target := c.BaseUrl.String + c.EntryPath
		if req.Slot != "" {
			target = embedTarget(c.BaseUrl.String, c.EntryPath, slotFile, object)
		}
		h.AuditLog.Log(r.Context(), "complement.opened", audit.LevelInfo, audit.Success(), meta)
		out["url"], out["origin"] = target, complements.Origin(target)
		writeData(w, http.StatusOK, out)
		return
	}
	ticket, _ := h.Signer.Issue(complements.KindEmbed, c.Slug, user.ID, user.Role, complements.EmbedTTL)
	h.AuditLog.Log(r.Context(), "complement.opened", audit.LevelInfo, audit.Success(), meta)
	// Con el archivo de entrada explícito: hay complementos del legacy que
	// sacan su slug de la dirección (/c/<slug>/index.html).
	target := embedTarget(strings.TrimRight(h.OriginURL, "/")+"/c/"+c.Slug, c.EntryPath, slotFile, object)
	sep := "?"
	if strings.Contains(target, "?") {
		sep = "&"
	}
	out["url"], out["origin"] = target+sep+"embed="+url.QueryEscape(ticket), complements.Origin(h.OriginURL)
	writeData(w, http.StatusOK, out)
}

type complementEntryRequest struct {
	Content   string   `json:"content"`
	EntryType string   `json:"entryType"`
	Tags      []string `json:"tags"`
}

// CreateEntry atiende el mensaje CREATE_ENTRY del iframe: la app crea la
// entrada con la sesión del usuario y la marca como del complemento.
func (h *ComplementsHandler) CreateEntry(w http.ResponseWriter, r *http.Request) {
	c, user, ok := h.visibleComplement(w, r)
	if !ok {
		return
	}
	var req complementEntryRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	entry, reason, err := createComplementEntry(r.Context(), h.Queries, c, user.ID, req)
	if reason != "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", reason)
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear la entrada")
		return
	}
	h.AuditLog.Log(r.Context(), "complement.entry.created", audit.LevelInfo, audit.Success(), map[string]any{"slug": c.Slug, "entryId": entry.ID.String(), "via": "iframe"})
	writeData(w, http.StatusCreated, map[string]any{"id": entry.ID, "createdAt": entry.CreatedAt.Time})
}

// createComplementEntry valida y crea una entrada marcada con el complemento.
func createComplementEntry(ctx context.Context, q *db.Queries, c db.Complement, userID uuid.UUID, req complementEntryRequest) (db.Entry, string, error) {
	content := strings.TrimSpace(req.Content)
	if content == "" || len([]rune(content)) > 20000 {
		return db.Entry{}, "el contenido es obligatorio (máximo 20000 caracteres)", nil
	}
	entryType := db.EntryTypeOperativa
	switch strings.TrimSpace(req.EntryType) {
	case "", "operativa":
	case "incidente":
		entryType = db.EntryTypeIncidente
	default:
		return db.Entry{}, "entryType debe ser operativa o incidente", nil
	}
	tags := make([]string, 0, len(req.Tags))
	for _, t := range req.Tags {
		if t = strings.TrimSpace(t); t != "" && len(tags) < 20 && len(t) <= 60 {
			tags = append(tags, t)
		}
	}
	entry, err := q.CreateComplementEntry(ctx, db.CreateComplementEntryParams{
		UserID: userID, EntryType: entryType, Scope: db.EntryScopeGeneral, Content: content, Tags: tags,
		OwnerComplementID: pgtype.UUID{Bytes: c.ID, Valid: true}, OwnerComplementName: pgtype.Text{String: c.Name, Valid: true},
	})
	return entry, "", err
}

// ===== Validaciones =====

func cleanHosts(in []string) ([]string, string) {
	out := []string{}
	for _, raw := range in {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		o, ok := complements.NormalizeHost(raw)
		if !ok {
			return nil, "sitio externo inválido: " + raw + " (usa https://dominio, sin comodines)"
		}
		if !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	if len(out) > 20 {
		return nil, "máximo 20 sitios externos"
	}
	return out, ""
}

func cleanRoles(in []string) ([]string, string) {
	out := []string{}
	for _, r := range in {
		switch db.UserRole(r) {
		case db.UserRoleAdmin, db.UserRoleUser, db.UserRoleAuditor, db.UserRoleGuest:
			if !slices.Contains(out, r) {
				out = append(out, r)
			}
		default:
			return nil, "rol inválido: " + r
		}
	}
	return out, ""
}

func cleanList(in, allowed []string, what string) ([]string, string) {
	out := []string{}
	for _, v := range in {
		if v == "auditlogs" {
			v = "audit_log" // nombre del legacy
		}
		if !slices.Contains(allowed, v) {
			return nil, what + " inválido: " + v
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out, ""
}

func validServiceURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func optText(s string) pgtype.Text {
	s = strings.TrimSpace(s)
	return pgtype.Text{String: s, Valid: s != ""}
}

func iconOr(icon, fallback string) string {
	icon = strings.TrimSpace(icon)
	if icon == "" || len(icon) > 40 || strings.ContainsAny(icon, " <>\"'") {
		return fallback
	}
	return icon
}

func nonNilUUIDs(in []uuid.UUID) []uuid.UUID {
	if in == nil {
		return []uuid.UUID{}
	}
	return in
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
