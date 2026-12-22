package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
)

// ===== Tipos y sus campos =====

type kindField struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`
	Options []string `json:"options,omitempty"`
}

type assetKindDTO struct {
	Code      string      `json:"code"`
	Name      string      `json:"name"`
	Icon      string      `json:"icon"`
	BaseType  string      `json:"baseType"`
	Fields    []kindField `json:"fields"`
	SortOrder int32       `json:"sortOrder"`
	Active    bool        `json:"active"`
}

func toKindDTO(k db.AssetKind) assetKindDTO {
	d := assetKindDTO{Code: k.Code, Name: k.Name, Icon: k.Icon, BaseType: string(k.BaseType), SortOrder: k.SortOrder, Active: k.Active, Fields: []kindField{}}
	_ = json.Unmarshal(k.Fields, &d.Fields)
	return d
}

type invAreaDTO struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
}

type inventoryMetaDTO struct {
	Kinds            []assetKindDTO `json:"kinds"`
	ResponsibleTypes []struct {
		Code   string `json:"code"`
		Name   string `json:"name"`
		Active bool   `json:"active"`
	} `json:"responsibleTypes"`
	Areas     []invAreaDTO `json:"areas"`
	MyAreas   []string     `json:"myAreas"`
	ViewAll   bool         `json:"viewAll"`
	Admin     bool         `json:"admin"`
	Pending   int          `json:"pendingRequests"`
	CanCreate bool         `json:"canCreate"`
}

// Meta es GET /api/inventory/meta: tipos, responsabilidades, áreas y lo que el usuario puede hacer.
func (h *InventoryHandler) Meta(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	acc, ok := h.access(w, r)
	if !ok {
		return
	}
	kinds, err1 := h.Queries.ListAssetKinds(ctx)
	types, err2 := h.Queries.ListResponsibilityTypes(ctx)
	areas, err3 := h.Queries.ListTicketAreas(ctx)
	pending, err4 := h.Queries.ListPendingAssetRequests(ctx, acc.decidable())
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el inventario")
		return
	}
	out := inventoryMetaDTO{Kinds: []assetKindDTO{}, Areas: []invAreaDTO{}, MyAreas: []string{}, ViewAll: acc.viewAll, Admin: acc.admin}
	for _, k := range kinds {
		out.Kinds = append(out.Kinds, toKindDTO(k))
	}
	for _, t := range types {
		out.ResponsibleTypes = append(out.ResponsibleTypes, struct {
			Code   string `json:"code"`
			Name   string `json:"name"`
			Active bool   `json:"active"`
		}{t.Code, t.Name, t.Active})
	}
	for _, a := range areas {
		out.Areas = append(out.Areas, invAreaDTO{ID: a.ID, Code: a.Code, Name: a.Name})
		if acc.areas[a.ID] {
			out.MyAreas = append(out.MyAreas, a.Code)
		}
	}
	if acc.admin || len(acc.leads) > 0 {
		out.Pending = len(pending)
	}
	out.CanCreate = acc.admin || len(acc.areas) > 0
	writeData(w, http.StatusOK, out)
}

type putKindRequest struct {
	Name      string      `json:"name"`
	Icon      string      `json:"icon"`
	BaseType  string      `json:"baseType"`
	Fields    []kindField `json:"fields"`
	SortOrder int32       `json:"sortOrder"`
	Active    *bool       `json:"active"`
}

var fieldKinds = map[string]bool{"text": true, "number": true, "list": true, "date": true}

// slugKey: "Garantía hasta" → "garantia_hasta" (las columnas del CSV usan la clave).
func slugKey(s string) string {
	repl := strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ñ", "n", "ü", "u")
	s = repl.Replace(strings.ToLower(strings.TrimSpace(s)))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "_") {
				b.WriteByte('_')
			}
		}
	}
	return strings.Trim(b.String(), "_")
}

// PutKind es PUT /api/inventory/kinds/{code} (admin): crea o cambia un tipo y sus campos.
func (h *InventoryHandler) PutKind(w http.ResponseWriter, r *http.Request) {
	code := slugKey(r.PathValue("code"))
	var req putKindRequest
	if err := decodeJSON(w, r, &req); err != nil || code == "" || strings.TrimSpace(req.Name) == "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el tipo necesita código y nombre")
		return
	}
	base := db.AssetType(req.BaseType)
	if base == "" {
		base = db.AssetTypeDevice
	}
	if base != db.AssetTypeCircuit && base != db.AssetTypeLink && base != db.AssetTypeSite && base != db.AssetTypeDevice {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "baseType debe ser circuit, link, site o device")
		return
	}
	seen := map[string]bool{}
	fields := []kindField{}
	for _, f := range req.Fields {
		f.Label = strings.TrimSpace(f.Label)
		if f.Key = slugKey(f.Key); f.Key == "" {
			f.Key = slugKey(f.Label)
		}
		if f.Label == "" || f.Key == "" || seen[f.Key] || !fieldKinds[f.Kind] || (f.Kind == "list" && len(f.Options) == 0) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-field", "cada campo necesita nombre, un tipo (texto, número, lista o fecha) y, si es lista, sus opciones; sin repetir")
			return
		}
		seen[f.Key] = true
		fields = append(fields, f)
	}
	raw, _ := json.Marshal(fields)
	icon := strings.TrimSpace(req.Icon)
	if icon == "" {
		icon = "category"
	}
	active := req.Active == nil || *req.Active
	k, err := h.Queries.UpsertAssetKind(r.Context(), db.UpsertAssetKindParams{Code: code, Name: strings.TrimSpace(req.Name), Icon: icon, BaseType: base, Fields: raw, SortOrder: req.SortOrder, Active: active})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar el tipo")
		return
	}
	h.AuditLog.Log(r.Context(), "inventory.kind.upsert", audit.LevelInfo, audit.Success(), map[string]any{"code": code, "fields": len(fields)})
	writeData(w, http.StatusOK, toKindDTO(k))
}

// PutResponsibilityType es PUT /api/inventory/responsibility-types/{code} (admin).
func (h *InventoryHandler) PutResponsibilityType(w http.ResponseWriter, r *http.Request) {
	code := slugKey(r.PathValue("code"))
	var req struct {
		Name      string `json:"name"`
		SortOrder int32  `json:"sortOrder"`
		Active    *bool  `json:"active"`
	}
	if err := decodeJSON(w, r, &req); err != nil || code == "" || strings.TrimSpace(req.Name) == "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "necesita código y nombre")
		return
	}
	t, err := h.Queries.UpsertResponsibilityType(r.Context(), db.UpsertResponsibilityTypeParams{Code: code, Name: strings.TrimSpace(req.Name), SortOrder: req.SortOrder, Active: req.Active == nil || *req.Active})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar")
		return
	}
	h.AuditLog.Log(r.Context(), "inventory.responsibility_type.upsert", audit.LevelInfo, audit.Success(), map[string]any{"code": code})
	writeData(w, http.StatusOK, map[string]any{"code": t.Code, "name": t.Name, "active": t.Active})
}
