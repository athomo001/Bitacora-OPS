package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/glpi"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ===== Configuración =====

type glpiEntityRule struct {
	OrganizationID *uuid.UUID `json:"organizationId"`
	Skip           bool       `json:"skip"`
}

type glpiConfigDTO struct {
	URL             string                    `json:"url"`
	HasAppToken     bool                      `json:"hasAppToken"`
	HasUserToken    bool                      `json:"hasUserToken"`
	VerifyTLS       bool                      `json:"verifyTls"`
	TimeoutSeconds  int32                     `json:"timeoutSeconds"`
	ImportComputers bool                      `json:"importComputers"`
	ImportNetwork   bool                      `json:"importNetwork"`
	AreaID          *uuid.UUID                `json:"areaId"`
	ComputerTypes   map[string]string         `json:"computerTypes"`
	Entities        map[string]glpiEntityRule `json:"entities"`
	AutoMode        string                    `json:"autoMode"`
	NextAutoAt      *time.Time                `json:"nextAutoAt,omitempty"`
	LastTest        *glpiTestDTO              `json:"lastTest,omitempty"`
}

type glpiTestDTO struct {
	At          time.Time         `json:"at"`
	OK          bool              `json:"ok"`
	Version     string            `json:"version,omitempty"`
	User        string            `json:"user,omitempty"`
	Entities    int               `json:"entities"`
	Computers   int               `json:"computers"`
	Network     int               `json:"network"`
	Explanation *glpi.Explanation `json:"explanation,omitempty"`
}

func decodeComputerTypes(raw []byte) map[string]string {
	out := map[string]string{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func decodeEntityRules(raw []byte) map[string]glpiEntityRule {
	out := map[string]glpiEntityRule{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func (h *GlpiHandler) location(ctx context.Context) *time.Location {
	if s, err := h.Queries.GetAgendaSettings(ctx); err == nil {
		if loc, err := time.LoadLocation(s.Timezone); err == nil {
			return loc
		}
	}
	return time.Local
}

// nextAuto: cuándo toca la próxima importación automática (nil si está apagada).
func (h *GlpiHandler) nextAuto(ctx context.Context, cfg db.GlpiConfig) *time.Time {
	now := h.now()
	switch cfg.AutoMode {
	case "night":
		local := now.In(h.location(ctx))
		at := time.Date(local.Year(), local.Month(), local.Day(), 2, 0, 0, 0, local.Location())
		if !local.Before(at) && cfg.LastAutoAt.Valid && !cfg.LastAutoAt.Time.Before(at) {
			at = at.AddDate(0, 0, 1)
		}
		return &at
	case "6h":
		at := now
		if cfg.LastAutoAt.Valid && cfg.LastAutoAt.Time.Add(6*time.Hour).After(now) {
			at = cfg.LastAutoAt.Time.Add(6 * time.Hour)
		}
		return &at
	}
	return nil
}

func (h *GlpiHandler) configDTO(ctx context.Context, cfg db.GlpiConfig) glpiConfigDTO {
	d := glpiConfigDTO{URL: cfg.ApiUrl, HasAppToken: cfg.AppTokenEncrypted.Valid && cfg.AppTokenEncrypted.String != "",
		HasUserToken: cfg.UserTokenEncrypted.Valid && cfg.UserTokenEncrypted.String != "", VerifyTLS: cfg.VerifyTls,
		TimeoutSeconds: cfg.TimeoutSeconds, ImportComputers: cfg.ImportComputers, ImportNetwork: cfg.ImportNetwork,
		AreaID: uuidPtr(cfg.AreaID), ComputerTypes: decodeComputerTypes(cfg.ComputerTypes), Entities: decodeEntityRules(cfg.Entities),
		AutoMode: cfg.AutoMode, NextAutoAt: h.nextAuto(ctx, cfg)}
	if cfg.LastTestAt.Valid {
		t := glpiTestDTO{}
		_ = json.Unmarshal(cfg.LastTest, &t)
		t.At, t.OK = cfg.LastTestAt.Time, cfg.LastTestOk.Bool
		d.LastTest = &t
	}
	return d
}

// GetConfig es GET /api/glpi/config. Los tokens nunca se devuelven.
func (h *GlpiHandler) GetConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := h.Queries.GetGlpiConfig(r.Context())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la configuración de GLPI")
		return
	}
	writeData(w, http.StatusOK, h.configDTO(r.Context(), cfg))
}

type putGlpiConfigRequest struct {
	URL             string                    `json:"url"`
	AppToken        *string                   `json:"appToken"`
	UserToken       *string                   `json:"userToken"`
	VerifyTLS       bool                      `json:"verifyTls"`
	TimeoutSeconds  int32                     `json:"timeoutSeconds"`
	ImportComputers bool                      `json:"importComputers"`
	ImportNetwork   bool                      `json:"importNetwork"`
	AreaID          *uuid.UUID                `json:"areaId"`
	ComputerTypes   map[string]string         `json:"computerTypes"`
	Entities        map[string]glpiEntityRule `json:"entities"`
	AutoMode        string                    `json:"autoMode"`
}

// PutConfig es PUT /api/glpi/config. Un token sin enviar (o vacío) se
// conserva: no se puede borrar sin querer.
func (h *GlpiHandler) PutConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req putGlpiConfigRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	cur, err := h.Queries.GetGlpiConfig(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la configuración de GLPI")
		return
	}
	apiURL := ""
	if strings.TrimSpace(req.URL) != "" {
		if apiURL, err = glpi.NormalizeURL(req.URL); err != nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-url", err.Error())
			return
		}
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 8
	}
	if req.TimeoutSeconds < 2 || req.TimeoutSeconds > 60 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el tiempo de espera va de 2 a 60 segundos")
		return
	}
	if req.AutoMode == "" {
		req.AutoMode = "off"
	}
	if req.AutoMode != "off" && req.AutoMode != "night" && req.AutoMode != "6h" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "importación automática: off, night o 6h")
		return
	}
	if req.AreaID != nil {
		ok := false
		if areas, err := h.Queries.ListTicketAreas(ctx); err == nil {
			for _, a := range areas {
				ok = ok || a.ID == *req.AreaID
			}
		}
		if !ok {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-area", "el área dueña de lo importado no existe o está inactiva")
			return
		}
	}
	types := map[string]string{}
	for name, kind := range req.ComputerTypes {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, err := h.Queries.GetAssetKind(ctx, kind); err != nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-kind", "tipo de equipo desconocido: "+kind)
			return
		}
		types[name] = kind
	}
	entities := map[string]glpiEntityRule{}
	for id, rule := range req.Entities {
		if _, err := strconv.Atoi(id); err != nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "entidad de GLPI inválida: "+id)
			return
		}
		if rule.OrganizationID != nil || rule.Skip {
			entities[id] = rule
		}
	}
	token := func(in *string, current pgtype.Text) (pgtype.Text, bool, error) {
		if in == nil || strings.TrimSpace(*in) == "" {
			return current, false, nil
		}
		enc, err := h.Crypto.Encrypt(strings.TrimSpace(*in))
		return pgtype.Text{String: enc, Valid: true}, true, err
	}
	appTok, appChanged, err1 := token(req.AppToken, cur.AppTokenEncrypted)
	userTok, userChanged, err2 := token(req.UserToken, cur.UserTokenEncrypted)
	if err1 != nil || err2 != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron cifrar los tokens")
		return
	}
	typesRaw, _ := json.Marshal(types)
	entitiesRaw, _ := json.Marshal(entities)
	if err := h.Queries.UpdateGlpiConfig(ctx, db.UpdateGlpiConfigParams{ApiUrl: apiURL, AppTokenEncrypted: appTok, UserTokenEncrypted: userTok,
		VerifyTls: req.VerifyTLS, TimeoutSeconds: req.TimeoutSeconds, ImportComputers: req.ImportComputers, ImportNetwork: req.ImportNetwork,
		AreaID: optionalUUID(req.AreaID), ComputerTypes: typesRaw, Entities: entitiesRaw, AutoMode: req.AutoMode}); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar la configuración de GLPI")
		return
	}
	h.AuditLog.Log(ctx, "config.glpi.update", audit.LevelWarn, audit.Success(), map[string]any{
		"url": apiURL, "appTokenChanged": appChanged, "userTokenChanged": userChanged, "verifyTls": req.VerifyTLS, "autoMode": req.AutoMode,
		"importComputers": req.ImportComputers, "importNetwork": req.ImportNetwork,
	})
	h.GetConfig(w, r)
}

// connection arma la conexión con los tokens descifrados.
func (h *GlpiHandler) connection(cfg db.GlpiConfig) (glpi.Config, error) {
	if cfg.ApiUrl == "" || !cfg.UserTokenEncrypted.Valid || cfg.UserTokenEncrypted.String == "" {
		return glpi.Config{}, errors.New("falta configurar la URL y el User-Token de GLPI")
	}
	user, err := h.Crypto.Decrypt(cfg.UserTokenEncrypted.String)
	if err != nil {
		return glpi.Config{}, errors.New("no se pudo descifrar el User-Token: vuelve a escribirlo")
	}
	app := ""
	if cfg.AppTokenEncrypted.Valid && cfg.AppTokenEncrypted.String != "" {
		if app, err = h.Crypto.Decrypt(cfg.AppTokenEncrypted.String); err != nil {
			return glpi.Config{}, errors.New("no se pudo descifrar el App-Token: vuelve a escribirlo")
		}
	}
	return glpi.Config{URL: cfg.ApiUrl, AppToken: app, UserToken: user, VerifyTLS: cfg.VerifyTls, Timeout: time.Duration(cfg.TimeoutSeconds) * time.Second}, nil
}

func (h *GlpiHandler) open(ctx context.Context, cfg db.GlpiConfig) (*glpi.Session, error) {
	conn, err := h.connection(cfg)
	if err != nil {
		return nil, err
	}
	if h.Open != nil {
		return h.Open(ctx, conn)
	}
	return glpi.Open(ctx, conn)
}

func explain(err error) *glpi.Explanation {
	if strings.HasPrefix(err.Error(), "falta configurar") || strings.HasPrefix(err.Error(), "no se pudo descifrar") {
		return &glpi.Explanation{Error: err.Error(), Cause: "La conexión no está completa.", Next: "Completa la URL y los tokens y guarda.", Raw: err.Error()}
	}
	ex := glpi.Explain(err)
	return &ex
}

// Test es POST /api/glpi/test: prueba la conexión guardada.
func (h *GlpiHandler) Test(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg, err := h.Queries.GetGlpiConfig(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la configuración de GLPI")
		return
	}
	res := glpiTestDTO{At: h.now()}
	s, err := h.open(ctx, cfg)
	if err == nil {
		res, err = h.probe(ctx, s, res)
		s.Close()
	}
	if err != nil {
		res.OK, res.Explanation = false, explain(err)
	} else {
		res.OK = true
	}
	raw, _ := json.Marshal(res)
	logged("RecordGlpiTest", h.Queries.RecordGlpiTest(ctx, db.RecordGlpiTestParams{Ok: pgtype.Bool{Bool: res.OK, Valid: true}, Result: raw}))
	outcome := audit.Success()
	if !res.OK {
		outcome = audit.Failure(res.Explanation.Raw)
	}
	h.AuditLog.Log(ctx, "config.glpi.test", audit.LevelInfo, outcome, nil)
	writeData(w, http.StatusOK, res)
}

// probe lee quién es el usuario, cuántas entidades ve y cuántos equipos hay.
func (h *GlpiHandler) probe(ctx context.Context, s *glpi.Session, res glpiTestDTO) (glpiTestDTO, error) {
	var full struct {
		Session map[string]any `json:"session"`
	}
	if err := s.Get(ctx, "getFullSession", nil, &full); err != nil {
		return res, err
	}
	res.User = glpi.Str(full.Session["glpiname"])
	var my struct {
		MyEntities []any `json:"myentities"`
	}
	if err := s.Get(ctx, "getMyEntities", nil, &my); err == nil {
		res.Entities = len(my.MyEntities)
	}
	var cfg struct {
		CfgGlpi map[string]any `json:"cfg_glpi"`
	}
	if err := s.Get(ctx, "getGlpiConfig", nil, &cfg); err == nil {
		res.Version = glpi.Str(cfg.CfgGlpi["version"])
	}
	var err error
	if res.Computers, err = s.Count(ctx, glpi.Computer); err != nil {
		return res, err
	}
	if res.Network, err = s.Count(ctx, glpi.NetworkEquipment); err != nil {
		return res, err
	}
	return res, nil
}

// Catalog es GET /api/glpi/catalog: entidades y tipos de computador de GLPI,
// para armar las reglas de importación.
func (h *GlpiHandler) Catalog(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg, err := h.Queries.GetGlpiConfig(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la configuración de GLPI")
		return
	}
	s, err := h.open(ctx, cfg)
	if err != nil {
		writeGlpiError(w, r, err)
		return
	}
	defer s.Close()
	entities, err := glpi.Entities(ctx, s)
	if err != nil {
		writeGlpiError(w, r, err)
		return
	}
	types, err := glpi.ComputerTypes(ctx, s)
	if err != nil {
		writeGlpiError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"entities": entities, "computerTypes": types})
}

func writeGlpiError(w http.ResponseWriter, r *http.Request, err error) {
	ex := explain(err)
	problemdetails.Write(w, r, http.StatusBadGateway, "glpi-unreachable", ex.Error+" "+ex.Next)
}
