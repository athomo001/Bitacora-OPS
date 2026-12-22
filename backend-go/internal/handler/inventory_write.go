package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// ===== Alta y edición =====

type inventoryInput struct {
	Kind              string     `json:"kind"`
	Name              string     `json:"name"`
	Code              string     `json:"code"`
	Area              string     `json:"area"`
	TerritorialUnitID *uuid.UUID `json:"territorialUnitId"`
	ClientID          *uuid.UUID `json:"clientId"`
	Model             string     `json:"model"`
	Serial            string     `json:"serial"`
	Rack              string     `json:"rack"`
	RackPosition      string     `json:"rackPosition"`
	Address           string     `json:"address"`
	Latitude          *float64   `json:"latitude"`
	Longitude         *float64   `json:"longitude"`
	// GroupID: el equipo toma del grupo localidad, dirección, coordenadas y rack.
	GroupID      *uuid.UUID            `json:"groupId"`
	Attributes   map[string]string     `json:"attributes"`
	Extra        map[string]string     `json:"extra"`
	IPs          []assetIPDTO          `json:"ips"`
	Responsibles []assetResponsibleDTO `json:"responsibles"`
}

var ipKinds = map[string]string{"network": "Red", "vip": "Balanceo (VIP)", "management": "Administración (iLO / iDRAC)", "other": "Otra"}

// resolvedInput: lo que se guarda, ya validado.
type resolvedInput struct {
	in       inventoryInput
	kind     db.AssetKind
	fields   []kindField
	areaID   uuid.UUID
	resp     []db.AddAssetResponsibleParams
	respArea []uuid.UUID
}

// resolve valida el equipo contra su tipo, sus áreas y sus responsables.
func (h *InventoryHandler) resolve(ctx context.Context, in inventoryInput) (resolvedInput, string) {
	out := resolvedInput{in: in}
	in.Name, in.Code = strings.TrimSpace(in.Name), strings.TrimSpace(in.Code)
	if in.Code == "" {
		in.Code = slugKey(in.Name)
	}
	if in.Name == "" || in.Code == "" {
		return out, "el equipo necesita nombre y código"
	}
	kind, err := h.Queries.GetAssetKind(ctx, in.Kind)
	if err != nil {
		return out, "tipo de equipo desconocido: " + in.Kind
	}
	out.kind = kind
	_ = json.Unmarshal(kind.Fields, &out.fields)
	areas, err := h.Queries.ListTicketAreas(ctx)
	if err != nil {
		return out, "no se pudieron leer las áreas"
	}
	byCode := map[string]uuid.UUID{}
	for _, a := range areas {
		byCode[a.Code] = a.ID
	}
	id, ok := byCode[in.Area]
	if !ok {
		return out, "área desconocida o inactiva: " + in.Area
	}
	out.areaID = id
	clean := map[string]string{}
	for _, f := range out.fields {
		v := strings.TrimSpace(in.Attributes[f.Key])
		if v == "" {
			continue
		}
		switch f.Kind {
		case "number":
			if _, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64); err != nil {
				return out, fmt.Sprintf("«%s» debe ser un número", f.Label)
			}
		case "date":
			if _, err := time.Parse("2006-01-02", v); err != nil {
				return out, fmt.Sprintf("«%s» debe ser una fecha AAAA-MM-DD", f.Label)
			}
		case "list":
			found := false
			for _, o := range f.Options {
				if strings.EqualFold(o, v) {
					v, found = o, true
				}
			}
			if !found {
				return out, fmt.Sprintf("«%s»: «%s» no está en la lista (%s)", f.Label, v, strings.Join(f.Options, ", "))
			}
		}
		clean[f.Key] = v
	}
	in.Attributes = clean
	extra := map[string]string{}
	for k, v := range in.Extra {
		if k, v = strings.TrimSpace(k), strings.TrimSpace(v); k != "" && v != "" {
			extra[k] = v
		}
	}
	in.Extra = extra
	if msg := h.resolveLocation(ctx, &in); msg != "" {
		return out, msg
	}
	for i, ip := range in.IPs {
		ip.Address, ip.Note = strings.TrimSpace(ip.Address), strings.TrimSpace(ip.Note)
		if _, ok := ipKinds[ip.Kind]; !ok {
			return out, "tipo de IP desconocido: " + ip.Kind
		}
		if net.ParseIP(ip.Address) == nil {
			return out, fmt.Sprintf("IP «%s» no es válida", ip.Address)
		}
		in.IPs[i] = ip
	}
	types, err := h.Queries.ListResponsibilityTypes(ctx)
	if err != nil {
		return out, "no se pudieron leer los tipos de responsabilidad"
	}
	typeOK := map[string]bool{}
	for _, t := range types {
		typeOK[t.Code] = t.Active
	}
	for i, rs := range in.Responsibles {
		if !typeOK[rs.Type] {
			return out, "tipo de responsabilidad desconocido: " + rs.Type
		}
		p := db.AddAssetResponsibleParams{TypeCode: rs.Type, SortOrder: int32(i)}
		switch {
		case rs.Area != "":
			aid, ok := byCode[rs.Area]
			if !ok {
				return out, "área responsable desconocida: " + rs.Area
			}
			p.AreaID = pgtype.UUID{Bytes: aid, Valid: true}
			out.respArea = append(out.respArea, aid)
		case rs.UserID != nil:
			p.UserID = pgtype.UUID{Bytes: *rs.UserID, Valid: true}
		case rs.OrganizationID != nil:
			p.OrganizationID = pgtype.UUID{Bytes: *rs.OrganizationID, Valid: true}
		default:
			return out, "cada responsable es un área, una persona o una organización"
		}
		out.resp = append(out.resp, p)
	}
	out.in = in
	return out, ""
}

// checkCoords: latitud y longitud van juntas y dentro de rango (o ninguna).
func checkCoords(lat, lng *float64) string {
	if (lat == nil) != (lng == nil) {
		return "las coordenadas necesitan latitud y longitud"
	}
	if lat != nil && (*lat < -90 || *lat > 90 || *lng < -180 || *lng > 180) {
		return "coordenadas fuera de rango (latitud entre -90 y 90, longitud entre -180 y 180)"
	}
	return ""
}

// resolveLocation valida dirección y coordenadas; con grupo, la ubicación es
// la del grupo (lo que venga en el formulario o el CSV no cuenta).
func (h *InventoryHandler) resolveLocation(ctx context.Context, in *inventoryInput) string {
	in.Address = strings.TrimSpace(in.Address)
	if in.GroupID == nil {
		return checkCoords(in.Latitude, in.Longitude)
	}
	g, err := h.Queries.GetAssetGroup(ctx, *in.GroupID)
	if err != nil {
		return "el grupo no existe"
	}
	in.TerritorialUnitID, in.Address, in.Latitude, in.Longitude, in.Rack = uuidPtr(g.TerritorialUnitID), g.Address.String, g.Latitude, g.Longitude, g.Rack.String
	if in.ClientID == nil {
		in.ClientID = uuidPtr(g.ClientID) // el equipo sin cliente toma el del grupo
	}
	return ""
}

func optString(s string) pgtype.Text {
	s = strings.TrimSpace(s)
	return pgtype.Text{String: s, Valid: s != ""}
}

// save escribe la ficha, sus IP y sus responsables dentro de la transacción.
func save(ctx context.Context, q *db.Queries, id uuid.UUID, ri resolvedInput) (uuid.UUID, error) {
	in := ri.in
	attrsRaw, _ := json.Marshal(in.Attributes)
	extraRaw, _ := json.Marshal(in.Extra)
	unit, client, group := optionalUUID(in.TerritorialUnitID), optionalUUID(in.ClientID), optionalUUID(in.GroupID)
	var err error
	if id == uuid.Nil {
		id, err = q.CreateInventoryAsset(ctx, db.CreateInventoryAssetParams{Type: ri.kind.BaseType, KindCode: pgtype.Text{String: ri.kind.Code, Valid: true},
			Name: in.Name, Code: in.Code, AreaID: ri.areaID, TerritorialUnitID: unit, ClientID: client, Model: optString(in.Model), Serial: optString(in.Serial),
			Rack: optString(in.Rack), RackPosition: optString(in.RackPosition), Attributes: attrsRaw, Metadata: extraRaw,
			Address: optString(in.Address), Latitude: in.Latitude, Longitude: in.Longitude, GroupID: group})
	} else {
		err = q.UpdateInventoryAsset(ctx, db.UpdateInventoryAssetParams{ID: id, Type: ri.kind.BaseType, KindCode: pgtype.Text{String: ri.kind.Code, Valid: true},
			Name: in.Name, AreaID: ri.areaID, TerritorialUnitID: unit, ClientID: client, Model: optString(in.Model), Serial: optString(in.Serial),
			Rack: optString(in.Rack), RackPosition: optString(in.RackPosition), Attributes: attrsRaw, Metadata: extraRaw,
			Address: optString(in.Address), Latitude: in.Latitude, Longitude: in.Longitude, GroupID: group})
	}
	if err != nil {
		return id, err
	}
	if err = q.ClearAssetIPs(ctx, id); err != nil {
		return id, err
	}
	for i, ip := range in.IPs {
		if err = q.AddAssetIP(ctx, db.AddAssetIPParams{AssetID: id, Kind: ip.Kind, Address: ip.Address, Note: optString(ip.Note), SortOrder: int32(i)}); err != nil {
			return id, err
		}
	}
	if err = q.ClearAssetResponsibles(ctx, id); err != nil {
		return id, err
	}
	for _, p := range ri.resp {
		p.AssetID = id
		if err = q.AddAssetResponsible(ctx, p); err != nil {
			return id, err
		}
	}
	return id, nil
}

// changes describe lo que cambió entre dos fichas, para el historial («SO: 20.04 → 24.04»).
func changes(before inventoryDetailDTO, after inventoryInput, fields []kindField, names map[string]string) []string {
	out := []string{}
	diff := func(label, a, b string) {
		a, b = strings.TrimSpace(a), strings.TrimSpace(b)
		if a == b {
			return
		}
		switch {
		case a == "":
			out = append(out, fmt.Sprintf("%s: %s", label, b))
		case b == "":
			out = append(out, fmt.Sprintf("%s: se quitó «%s»", label, a))
		default:
			out = append(out, fmt.Sprintf("%s: %s → %s", label, a, b))
		}
	}
	deref := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	diff("Nombre", before.Name, after.Name)
	if before.Kind != after.Kind {
		diff("Tipo", names["kind:"+before.Kind], names["kind:"+after.Kind])
	}
	if before.Area != after.Area {
		diff("Área dueña", names["area:"+before.Area], names["area:"+after.Area])
	}
	diff("Marca y modelo", deref(before.Model), after.Model)
	diff("N.º de serie", deref(before.Serial), after.Serial)
	if (before.GroupID == nil) != (after.GroupID == nil) || (before.GroupID != nil && *before.GroupID != *after.GroupID) {
		var was, now string
		if before.GroupID != nil {
			was = names["group:"+before.GroupID.String()]
		}
		if after.GroupID != nil {
			now = names["group:"+after.GroupID.String()]
		}
		diff("Grupo", was, now)
	}
	diff("Rack", deref(before.Rack), after.Rack)
	diff("Posición", deref(before.RackPosition), after.RackPosition)
	diff("Dirección", deref(before.Address), after.Address)
	diff("Coordenadas", coordsText(before.Latitude, before.Longitude), coordsText(after.Latitude, after.Longitude))
	if (before.TerritorialUnitID == nil) != (after.TerritorialUnitID == nil) || (before.TerritorialUnitID != nil && *before.TerritorialUnitID != *after.TerritorialUnitID) {
		out = append(out, "Localidad cambiada")
	}
	if (before.ClientID == nil) != (after.ClientID == nil) || (before.ClientID != nil && *before.ClientID != *after.ClientID) {
		out = append(out, "Cliente cambiado")
	}
	for _, f := range fields {
		diff(f.Label, before.Attributes[f.Key], after.Attributes[f.Key])
	}
	keys := map[string]bool{}
	for k := range before.Extra {
		keys[k] = true
	}
	for k := range after.Extra {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		diff(k, before.Extra[k], after.Extra[k])
	}
	ipSet := func(ips []assetIPDTO) map[string]string {
		m := map[string]string{}
		for _, ip := range ips {
			m[ip.Address] = ipKinds[ip.Kind]
		}
		return m
	}
	oldIPs, newIPs := ipSet(before.IPs), ipSet(after.IPs)
	for addr, k := range newIPs {
		if _, ok := oldIPs[addr]; !ok {
			out = append(out, fmt.Sprintf("IP agregada: %s (%s)", addr, k))
		}
	}
	for addr, k := range oldIPs {
		if _, ok := newIPs[addr]; !ok {
			out = append(out, fmt.Sprintf("IP quitada: %s (%s)", addr, k))
		}
	}
	respKey := func(r assetResponsibleDTO) string {
		id := r.Area
		if r.UserID != nil {
			id = r.UserID.String()
		}
		if r.OrganizationID != nil {
			id = r.OrganizationID.String()
		}
		return r.Type + "|" + id
	}
	oldResp := map[string]bool{}
	for _, r := range before.Responsibles {
		oldResp[respKey(r)] = true
	}
	newResp := map[string]bool{}
	for _, r := range after.Responsibles {
		newResp[respKey(r)] = true
	}
	if len(oldResp) != len(newResp) {
		out = append(out, "Responsables cambiados")
	} else {
		for k := range newResp {
			if !oldResp[k] {
				out = append(out, "Responsables cambiados")
				break
			}
		}
	}
	return out
}

// coordsText: «-33.4489, -70.6693» para el historial (vacío sin coordenadas).
func coordsText(lat, lng *float64) string {
	if lat == nil || lng == nil {
		return ""
	}
	return strconv.FormatFloat(*lat, 'f', -1, 64) + ", " + strconv.FormatFloat(*lng, 'f', -1, 64)
}

func (h *InventoryHandler) names(ctx context.Context) map[string]string {
	m := map[string]string{}
	if kinds, err := h.Queries.ListAssetKinds(ctx); err == nil {
		for _, k := range kinds {
			m["kind:"+k.Code] = k.Name
		}
	}
	if areas, err := h.Queries.ListTicketAreas(ctx); err == nil {
		for _, a := range areas {
			m["area:"+a.Code] = a.Name
		}
	}
	if groups, err := h.Queries.ListAssetGroups(ctx); err == nil {
		for _, g := range groups {
			m["group:"+g.ID.String()] = g.Name
		}
	}
	return m
}

func isFKViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23503"
}

func userUUID(ctx context.Context) pgtype.UUID {
	u, _ := middleware.UserFromContext(ctx)
	return pgtype.UUID{Bytes: u.ID, Valid: u.ID != uuid.Nil}
}

// Create es POST /api/inventory.
func (h *InventoryHandler) Create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	acc, ok := h.access(w, r)
	if !ok {
		return
	}
	var in inventoryInput
	if err := decodeJSON(w, r, &in); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	ri, msg := h.resolve(ctx, in)
	if msg != "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-asset", msg)
		return
	}
	if !acc.canEdit(append([]uuid.UUID{ri.areaID}, ri.respArea...)) {
		problemdetails.Write(w, r, http.StatusForbidden, "area-not-member", "solo creas equipos de tus áreas")
		return
	}
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear el equipo")
		return
	}
	defer tx.Rollback(ctx)
	q := h.Queries.WithTx(tx)
	id, err := save(ctx, q, uuid.Nil, ri)
	if err == nil {
		err = q.AddAssetEvent(ctx, db.AddAssetEventParams{AssetID: id, Kind: "created", Description: "Equipo creado.", HappenedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}, UserID: userUUID(ctx)})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if isUniqueViolation(err) {
		problemdetails.Write(w, r, http.StatusConflict, "duplicate-code", "ya existe un equipo con ese código")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear el equipo")
		return
	}
	h.AuditLog.Log(ctx, "inventory.asset.create", audit.LevelInfo, audit.Success(), map[string]any{"assetId": id.String(), "code": ri.in.Code})
	h.reload(w, r, id, acc)
}

// Update es PUT /api/inventory/{id}: la ficha completa; lo que cambió queda en el historial.
func (h *InventoryHandler) Update(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	acc, ok := h.access(w, r)
	if !ok {
		return
	}
	a, areas, ok := h.loadAssetFor(w, r, acc)
	if !ok {
		return
	}
	if !acc.canEdit(areas) {
		problemdetails.Write(w, r, http.StatusForbidden, "area-not-member", "solo editan este equipo sus áreas o un administrador")
		return
	}
	var in inventoryInput
	if err := decodeJSON(w, r, &in); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	in.Code = a.Code // el código identifica al equipo (CSV): no se cambia aquí
	ri, msg := h.resolve(ctx, in)
	if msg != "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-asset", msg)
		return
	}
	if !acc.admin && !acc.canEdit(append([]uuid.UUID{ri.areaID}, ri.respArea...)) {
		problemdetails.Write(w, r, http.StatusForbidden, "area-not-member", "el equipo tiene que quedar en una de tus áreas")
		return
	}
	before, err := h.detail(ctx, a, areas, acc)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el equipo")
		return
	}
	diff := changes(before, ri.in, ri.fields, h.names(ctx))
	if err := h.apply(ctx, a.ID, ri, diff, "edited", "inventory.asset.update"); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar el equipo")
		return
	}
	h.reload(w, r, a.ID, acc)
}

// apply guarda la ficha y anota cada cambio en el historial (ninguno si nada cambió).
func (h *InventoryHandler) apply(ctx context.Context, id uuid.UUID, ri resolvedInput, diff []string, kind, auditEvent string) error {
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := h.Queries.WithTx(tx)
	if _, err = save(ctx, q, id, ri); err != nil {
		return err
	}
	now := pgtype.Timestamptz{Time: time.Now(), Valid: true}
	for _, d := range diff {
		if err = q.AddAssetEvent(ctx, db.AddAssetEventParams{AssetID: id, Kind: kind, Description: d, HappenedAt: now, UserID: userUUID(ctx)}); err != nil {
			return err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	if len(diff) > 0 {
		h.AuditLog.Log(ctx, auditEvent, audit.LevelInfo, audit.Success(), map[string]any{"assetId": id.String(), "changes": diff})
	}
	return nil
}
