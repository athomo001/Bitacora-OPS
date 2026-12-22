package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/complements"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/forward"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ratelimit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Scopes de la Runtime API (spec/11 §5.4, mismos nombres que el legacy).
var complementScopes = []string{"READ_CONTEXT", "READ_LOGS", "WRITE_ENTRIES", "READ_STORAGE", "WRITE_STORAGE", "WRITE_LOGS"}

// Colecciones que un complemento puede leer o escribir por la Runtime API.
var complementCollections = []string{"entries", "audit_log", "shared_storage"}

// applicationTokenTTL: el token de un servicio dura un año; se revoca
// regenerándolo (se guarda su hash). El legacy lo limitaba a 24 h y había
// que reemitirlo a diario.
const applicationTokenTTL = 365 * 24 * time.Hour

// ComplementsHandler es la administración y el uso de complementos
// (spec/11-complementos.md, Fase 13b), en el origen de la app. Lo que se
// sirve en el origen aislado vive en complements_origin.go y la Runtime API
// en complements_runtime.go.
type ComplementsHandler struct {
	// Pool abre las transacciones (en las pruebas, una transacción externa).
	Pool     txBeginner
	Queries  *db.Queries
	AuditLog *audit.Logger
	JWT      *auth.JWTIssuer
	Signer   *complements.Signer
	Breaker  *complements.Breaker
	// AppOrigin es el origen de la app (PUBLIC_BASE_URL): el único que puede
	// embeber un complemento (CSP frame-ancestors).
	AppOrigin string
	// OriginURL es la dirección pública del origen aislado
	// (COMPLEMENTS_PUBLIC_URL, por defecto un segundo puerto).
	OriginURL string
	// HTTP sondea la salud de los servicios y llama su hook de limpieza.
	HTTP *http.Client
	// DeleteLimiter: 3 eliminaciones por hora por admin (regla del legacy).
	DeleteLimiter *ratelimit.APILimiter

	// Lo que usan los complementos que agregan funciones (10i,
	// complements_features.go): la caja de los secretos, la cola de eventos
	// de la 10b, la API de integraciones (API_REQUEST), la Ticketera
	// (ADD_NOTE), el nodo para el préstamo de las tareas programadas, la zona
	// horaria y la dirección de /api/v1 que se le da a un servicio.
	Crypto         *crypto.Box
	Forward        *forward.Emitter
	API            *IntegrationsAPI
	Tickets        *TicketsHandler
	Owner          string
	Location       *time.Location
	InternalAPIURL string

	previews *previewCache
}

// Enabled dice si la funcionalidad "complements" está encendida.
func (h *ComplementsHandler) Enabled(ctx context.Context) (bool, error) {
	f, err := h.Queries.GetSystemFeature(ctx, "complements")
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return f.IsEnabled, nil
}

// RequireEnabled responde 403 module-disabled con la funcionalidad apagada
// (se evalúa por request: apagarla corta todo al instante).
func (h *ComplementsHandler) RequireEnabled(w http.ResponseWriter, r *http.Request, next http.HandlerFunc) {
	on, err := h.Enabled(r.Context())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el estado de los complementos")
		return
	}
	if !on {
		problemdetails.Write(w, r, http.StatusForbidden, "module-disabled", "los complementos están desactivados")
		return
	}
	next(w, r)
}

type complementDTO struct {
	Slug                      string      `json:"slug"`
	Name                      string      `json:"name"`
	Description               string      `json:"description,omitempty"`
	Icon                      string      `json:"icon"`
	SourceType                string      `json:"sourceType"`
	Status                    string      `json:"status"`
	EntryPath                 string      `json:"entryPath"`
	BaseURL                   string      `json:"baseUrl,omitempty"`
	InternalBaseURL           string      `json:"internalBaseUrl,omitempty"`
	HealthPath                string      `json:"healthPath,omitempty"`
	Scopes                    []string    `json:"scopes"`
	AllowedCollections        []string    `json:"allowedCollections"`
	ConnectHosts              []string    `json:"connectHosts"`
	VisibleRoles              []string    `json:"visibleRoles"`
	VisiblePermissionGroupIDs []uuid.UUID `json:"visiblePermissionGroupIds"`
	HasToken                  bool        `json:"hasToken"`
	TokenIssuedAt             *time.Time  `json:"tokenIssuedAt,omitempty"`
	ArtifactSHA256            string      `json:"artifactSha256,omitempty"`
	ArtifactBytes             int64       `json:"artifactBytes,omitempty"`
	ArtifactFiles             int32       `json:"artifactFiles,omitempty"`
	PublishedAt               *time.Time  `json:"publishedAt,omitempty"`
	Circuit                   string      `json:"circuit"`
	CircuitDetail             string      `json:"circuitDetail,omitempty"`
	EntriesCount              *int32      `json:"entriesCount,omitempty"`
	// 10i: lo que declara complement.json, lo aprobado y si es «de la casa».
	Manifest *complements.Manifest `json:"manifest,omitempty"`
	Items    []complements.Item    `json:"items"`
	Approved []string              `json:"approved"`
	IsHouse  bool                  `json:"isHouse"`
	Features *featuresDTO          `json:"features,omitempty"`
}

func (h *ComplementsHandler) toDTO(c db.Complement) complementDTO {
	dto := complementDTO{
		Slug: c.Slug, Name: c.Name, Description: c.Description.String, Icon: c.Icon, SourceType: string(c.SourceType),
		Status: string(c.Status), EntryPath: c.EntryPath, BaseURL: c.BaseUrl.String, InternalBaseURL: c.InternalBaseUrl.String,
		HealthPath: c.HealthPath.String, Scopes: nonNilStrings(c.Scopes), AllowedCollections: nonNilStrings(c.AllowedCollections),
		ConnectHosts: nonNilStrings(c.ConnectHosts), VisibleRoles: nonNilStrings(c.VisibleRoles), VisiblePermissionGroupIDs: c.VisiblePermissionGroupIds,
		HasToken: c.TokenHash.Valid, ArtifactSHA256: c.ArtifactSha256.String, ArtifactBytes: c.ArtifactBytes.Int64,
		ArtifactFiles: c.ArtifactFiles.Int32, Circuit: complements.CircuitClosed,
	}
	if dto.VisiblePermissionGroupIDs == nil {
		dto.VisiblePermissionGroupIDs = []uuid.UUID{}
	}
	if c.TokenIssuedAt.Valid {
		dto.TokenIssuedAt = &c.TokenIssuedAt.Time
	}
	if c.PublishedAt.Valid {
		dto.PublishedAt = &c.PublishedAt.Time
	}
	if c.SourceType == db.ComplementSourceManual && h.Breaker != nil {
		dto.Circuit, dto.CircuitDetail = h.Breaker.State(c.Slug)
	}
	m := manifestOf(c)
	dto.Items, dto.Approved, dto.IsHouse = m.Items(), nonNilStrings(c.Approved), c.IsHouse
	if dto.Items == nil {
		dto.Items = []complements.Item{}
	}
	if len(dto.Items) > 0 || m.Version != "" {
		dto.Manifest = &m
	}
	return dto
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// ===== Administración =====

func (h *ComplementsHandler) List(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Queries.ListComplements(r.Context())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron listar los complementos")
		return
	}
	out := make([]complementDTO, 0, len(rows))
	for _, c := range rows {
		out = append(out, h.toDTO(c))
	}
	writeData(w, http.StatusOK, out)
}

func (h *ComplementsHandler) Get(w http.ResponseWriter, r *http.Request) {
	c, ok := h.bySlug(w, r)
	if !ok {
		return
	}
	writeData(w, http.StatusOK, h.detailDTO(r.Context(), c))
}

func (h *ComplementsHandler) bySlug(w http.ResponseWriter, r *http.Request) (db.Complement, bool) {
	c, err := h.Queries.GetComplementBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			problemdetails.Write(w, r, http.StatusNotFound, "not-found", "complemento no encontrado")
		} else {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el complemento")
		}
		return db.Complement{}, false
	}
	return c, true
}
