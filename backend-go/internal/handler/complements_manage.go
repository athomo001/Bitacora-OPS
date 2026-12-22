package handler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/complements"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/netguard"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type patchComplementRequest struct {
	Name                      *string      `json:"name"`
	Description               *string      `json:"description"`
	Icon                      *string      `json:"icon"`
	Status                    *string      `json:"status"`
	BaseURL                   *string      `json:"baseUrl"`
	InternalBaseURL           *string      `json:"internalBaseUrl"`
	HealthPath                *string      `json:"healthPath"`
	EntryPath                 *string      `json:"entryPath"`
	Scopes                    *[]string    `json:"scopes"`
	AllowedCollections        *[]string    `json:"allowedCollections"`
	ConnectHosts              *[]string    `json:"connectHosts"`
	VisibleRoles              *[]string    `json:"visibleRoles"`
	VisiblePermissionGroupIDs *[]uuid.UUID `json:"visiblePermissionGroupIds"`
}

// Patch cambia la ficha: estado, permisos, hosts, visibilidad, direcciones.
// Lo que no se manda queda como estaba.
func (h *ComplementsHandler) Patch(w http.ResponseWriter, r *http.Request) {
	c, ok := h.bySlug(w, r)
	if !ok {
		return
	}
	var req patchComplementRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	p := db.UpdateComplementParams{
		Slug: c.Slug, Name: c.Name, Description: c.Description, Icon: c.Icon, Status: c.Status, EntryPath: c.EntryPath,
		BaseUrl: c.BaseUrl, InternalBaseUrl: c.InternalBaseUrl, HealthPath: c.HealthPath, Scopes: nonNilStrings(c.Scopes),
		AllowedCollections: nonNilStrings(c.AllowedCollections), ConnectHosts: nonNilStrings(c.ConnectHosts),
		VisibleRoles: nonNilStrings(c.VisibleRoles), VisiblePermissionGroupIds: nonNilUUIDs(c.VisiblePermissionGroupIds),
	}
	var reason string
	manual := c.SourceType == db.ComplementSourceManual
	if req.Name != nil {
		if n := strings.TrimSpace(*req.Name); n == "" || len([]rune(n)) > 80 {
			reason = "el nombre es obligatorio (máximo 80 caracteres)"
		} else {
			p.Name = n
		}
	}
	if req.Description != nil {
		p.Description = optText(*req.Description)
	}
	if req.Icon != nil {
		p.Icon = iconOr(*req.Icon, c.Icon)
	}
	if req.Status != nil {
		switch db.ComplementStatus(*req.Status) {
		case db.ComplementStatusActive, db.ComplementStatusMaintenance, db.ComplementStatusDisabled:
			p.Status = db.ComplementStatus(*req.Status)
		default:
			reason = "el estado debe ser active, maintenance o disabled"
		}
	}
	if req.ConnectHosts != nil {
		hosts, hostReason := cleanHosts(*req.ConnectHosts)
		p.ConnectHosts, reason = hosts, firstNonEmpty(reason, hostReason)
	}
	if req.VisibleRoles != nil {
		roles, roleReason := cleanRoles(*req.VisibleRoles)
		p.VisibleRoles, reason = roles, firstNonEmpty(reason, roleReason)
	}
	if req.VisiblePermissionGroupIDs != nil {
		p.VisiblePermissionGroupIds = nonNilUUIDs(*req.VisiblePermissionGroupIDs)
	}
	if manual {
		if req.BaseURL != nil {
			if !validServiceURL(*req.BaseURL) {
				reason = "la dirección del servicio debe ser http:// o https://"
			}
			p.BaseUrl = optText(strings.TrimRight(*req.BaseURL, "/"))
		}
		if req.InternalBaseURL != nil {
			if *req.InternalBaseURL != "" && !validServiceURL(*req.InternalBaseURL) {
				reason = "la dirección interna debe ser http:// o https://"
			}
			p.InternalBaseUrl = optText(strings.TrimRight(*req.InternalBaseURL, "/"))
		}
		if req.HealthPath != nil {
			if !strings.HasPrefix(*req.HealthPath, "/") {
				reason = "la ruta de salud empieza con /"
			}
			p.HealthPath = optText(*req.HealthPath)
		}
		if req.EntryPath != nil {
			if !strings.HasPrefix(*req.EntryPath, "/") {
				reason = "la ruta de entrada empieza con /"
			}
			p.EntryPath = *req.EntryPath
		}
		if req.Scopes != nil {
			scopes, scopeReason := cleanList(*req.Scopes, complementScopes, "permiso")
			p.Scopes, reason = scopes, firstNonEmpty(reason, scopeReason)
		}
		if req.AllowedCollections != nil {
			cols, colReason := cleanList(*req.AllowedCollections, complementCollections, "colección")
			p.AllowedCollections, reason = cols, firstNonEmpty(reason, colReason)
		}
	}
	if reason != "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", reason)
		return
	}
	saved, err := h.Queries.UpdateComplement(r.Context(), p)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar el complemento")
		return
	}
	meta := map[string]any{"slug": c.Slug}
	if saved.Status != c.Status {
		meta["status"] = string(saved.Status)
	}
	h.AuditLog.Log(r.Context(), "complement.updated", audit.LevelInfo, audit.Success(), meta)
	writeData(w, http.StatusOK, h.toDTO(saved))
}

// Test comprueba ahora mismo el complemento: los archivos de un estático o
// la salud de un servicio (y anota el resultado en el circuit breaker).
func (h *ComplementsHandler) Test(w http.ResponseWriter, r *http.Request) {
	c, ok := h.bySlug(w, r)
	if !ok {
		return
	}
	if c.SourceType == db.ComplementSourceZipStatic {
		n, _ := h.Queries.CountComplementFiles(r.Context(), c.ID)
		_, entryErr := h.Queries.GetComplementFile(r.Context(), db.GetComplementFileParams{Slug: c.Slug, Path: c.EntryPath})
		ok := n > 0 && entryErr == nil
		circuit := complements.CircuitClosed
		if !ok {
			circuit = complements.CircuitOpen
		}
		h.AuditLog.Log(r.Context(), "complement.tested", audit.LevelInfo, audit.Success(), map[string]any{"slug": c.Slug, "files": n, "ok": ok})
		writeData(w, http.StatusOK, map[string]any{"circuit": circuit, "files": n, "ok": ok})
		return
	}
	latency, probeErr := h.probe(r.Context(), c)
	h.Breaker.Record(c.Slug, probeErr == nil, errText(probeErr))
	state, detail := h.Breaker.State(c.Slug)
	h.AuditLog.Log(r.Context(), "complement.tested", audit.LevelInfo, audit.Success(), map[string]any{"slug": c.Slug, "ok": probeErr == nil, "latencyMs": latency.Milliseconds()})
	writeData(w, http.StatusOK, map[string]any{"circuit": state, "ok": probeErr == nil, "latencyMs": latency.Milliseconds(), "detail": detail})
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// serviceBase es la dirección que usa el backend: la interna si hay.
func serviceBase(c db.Complement) string {
	if c.InternalBaseUrl.Valid && c.InternalBaseUrl.String != "" {
		return c.InternalBaseUrl.String
	}
	return c.BaseUrl.String
}

// probe llama la ruta de salud de un servicio (5 s máximo).
func (h *ComplementsHandler) probe(ctx context.Context, c db.Complement) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, serviceBase(c)+c.HealthPath.String, nil)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	resp, err := h.httpClient().Do(req)
	latency := time.Since(start)
	if err != nil {
		return latency, errors.New("no responde")
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return latency, errors.New("responde " + resp.Status)
	}
	return latency, nil
}

// serviceTransport es uno solo para no abrir conexiones nuevas en cada sondeo.
var serviceTransport = netguard.Transport()

func (h *ComplementsHandler) httpClient() *http.Client {
	if h.HTTP != nil {
		return h.HTTP
	}
	return &http.Client{Timeout: 5 * time.Second, Transport: serviceTransport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// ProbeAll sondea cada 30 s la salud de los servicios activos y limpia las
// subidas vencidas (planificador).
func (h *ComplementsHandler) ProbeAll(ctx context.Context) error {
	if _, err := h.Queries.DeleteExpiredComplementUploads(ctx); err != nil {
		return err
	}
	if on, err := h.Enabled(ctx); err != nil || !on {
		return err
	}
	list, err := h.Queries.ListVisibleComplementCandidates(ctx)
	if err != nil {
		return err
	}
	for _, c := range list {
		if c.SourceType != db.ComplementSourceManual || c.Status != db.ComplementStatusActive {
			continue
		}
		_, probeErr := h.probe(ctx, c)
		h.Breaker.Record(c.Slug, probeErr == nil, errText(probeErr))
	}
	return nil
}

type deleteComplementRequest struct {
	Confirmation string `json:"confirmation"`
}

// Delete elimina un complemento: archivos y datos guardados se borran; sus
// entradas de bitácora se conservan desvinculadas (decisión del dueño
// 2026-09-30). A un servicio se le avisa por su hook de limpieza.
func (h *ComplementsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	c, ok := h.bySlug(w, r)
	if !ok {
		return
	}
	var req deleteComplementRequest
	if err := decodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Confirmation) != c.Slug {
		problemdetails.Write(w, r, http.StatusBadRequest, "confirmation-mismatch", "escribe el identificador del complemento para confirmar")
		return
	}
	user, _ := middleware.UserFromContext(r.Context())
	if h.DeleteLimiter != nil && !h.DeleteLimiter.Allow("complement-delete:"+user.ID.String()) {
		problemdetails.WriteRateLimited(w, r, 3600, "máximo 3 eliminaciones de complementos por hora")
		return
	}
	entries, _ := h.Queries.CountComplementEntries(r.Context(), pgtype.UUID{Bytes: c.ID, Valid: true})
	files, _ := h.Queries.CountComplementFiles(r.Context(), c.ID)
	cleanup := ""
	if c.SourceType == db.ComplementSourceManual {
		cleanup = h.callCleanup(r.Context(), c)
	}
	if _, err := h.Queries.DeleteComplement(r.Context(), c.ID); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo eliminar el complemento")
		return
	}
	h.Breaker.Forget(c.Slug)
	h.AuditLog.Log(r.Context(), "complement.deleted", audit.LevelWarn, audit.Success(), map[string]any{
		"slug": c.Slug, "name": c.Name, "unlinkedEntries": entries, "deletedFiles": files, "cleanupHook": cleanup,
	})
	writeData(w, http.StatusOK, map[string]any{"unlinkedEntries": entries, "deletedFiles": files, "cleanupHook": cleanup})
}

// callCleanup avisa al servicio que se va (POST /hook/cleanup del legacy).
// No bloquea la eliminación: devuelve cómo le fue, para la auditoría.
func (h *ComplementsHandler) callCleanup(ctx context.Context, c db.Complement) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, serviceBase(c)+"/hook/cleanup", nil)
	if err != nil {
		return "error"
	}
	resp, err := h.httpClient().Do(req)
	if err != nil {
		return "sin respuesta"
	}
	_ = resp.Body.Close()
	return resp.Status
}
