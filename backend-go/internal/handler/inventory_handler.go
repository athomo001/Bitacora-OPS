package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/glpi"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// InventoryHandler cubre el Inventario (spec/16 §4.2, 9.2, 000040, diseño
// aprobado 2026-10-14): equipos con área dueña, campos según su tipo, varias
// IP, responsables (áreas, personas u organizaciones), historial de cada
// trabajo y solicitudes de baja.
//
// Quién (spec/16 §3.7.4): todos los que tienen un área ven todo el
// inventario (sin áreas, nada; el auditor, todo); lo crea, edita e importa el
// departamento de su área dueña, o el admin; anotan trabajos además las áreas
// responsables; lo desactiva o lo borra el admin o la jefatura del área
// dueña, y los demás lo piden.
type InventoryHandler struct {
	Pool     txBeginner
	Queries  *db.Queries
	AuditLog *audit.Logger
	Hub      eventPublisher
	// Notify avisa a quien decide una solicitud de baja (9.5).
	Notify *Notifier
}

type invAccess struct {
	admin   bool
	viewAll bool
	areas   map[uuid.UUID]bool
	leads   map[uuid.UUID]bool
	// dept: las áreas de sus departamentos (y las propias): las que edita.
	dept map[uuid.UUID]bool
}

func loadInvAccess(ctx context.Context, q *db.Queries) (invAccess, error) {
	user, _ := middleware.UserFromContext(ctx)
	acc := invAccess{areas: map[uuid.UUID]bool{}, leads: map[uuid.UUID]bool{}, dept: map[uuid.UUID]bool{}}
	if user.Role == "admin" {
		acc.admin, acc.viewAll = true, true
		return acc, nil
	}
	rows, err := q.ListUserTicketGroups(ctx, user.ID)
	if err != nil {
		return acc, err
	}
	for _, r := range rows {
		if r.AreaID.Valid {
			acc.areas[uuid.UUID(r.AreaID.Bytes)] = true
		}
	}
	// Todos ven todo el inventario y cada uno edita lo suyo; sin áreas no se
	// ve nada; el auditor, todo (spec/16 §3.7.4, decisión del dueño 2026-12-23).
	acc.viewAll = len(acc.areas) > 0 || user.Role == "auditor"
	deptAreas, err := q.ListUserDepartmentAreas(ctx, user.ID)
	if err != nil {
		return acc, err
	}
	for _, a := range deptAreas {
		acc.dept[a.ID] = true
	}
	leads, err := q.ListLeadAreas(ctx, user.ID)
	if err != nil {
		return acc, err
	}
	for _, l := range leads {
		acc.leads[l.ID] = true
	}
	return acc, nil
}

func (a invAccess) member(areas []uuid.UUID) bool {
	for _, id := range areas {
		if a.areas[id] {
			return true
		}
	}
	return false
}

func (a invAccess) canView(areas []uuid.UUID) bool { return a.viewAll || a.member(areas) }

// canEdit: el equipo (o grupo) de esa área dueña lo edita su departamento
// (spec/16 §3.7.4: cada departamento modifica solo lo suyo) o el admin.
func (a invAccess) canEdit(owner uuid.UUID) bool { return a.admin || a.dept[owner] }

// canWork: anotar un trabajo en el historial; además del departamento dueño,
// las áreas responsables del equipo (areas trae la dueña y las responsables).
func (a invAccess) canWork(owner uuid.UUID, areas []uuid.UUID) bool {
	return a.canEdit(owner) || a.member(areas)
}

func (a invAccess) canDecide(owner uuid.UUID) bool { return a.admin || a.leads[owner] }

func (a invAccess) list() []uuid.UUID {
	out := make([]uuid.UUID, 0, len(a.areas))
	for id := range a.areas {
		out = append(out, id)
	}
	return out
}

// decidable: las áreas cuyas solicitudes decide el usuario (nil = todas).
func (a invAccess) decidable() []uuid.UUID {
	if a.admin {
		return nil
	}
	out := make([]uuid.UUID, 0, len(a.leads))
	for id := range a.leads {
		out = append(out, id)
	}
	return out
}

func (h *InventoryHandler) access(w http.ResponseWriter, r *http.Request) (invAccess, bool) {
	acc, err := loadInvAccess(r.Context(), h.Queries)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer tus áreas")
		return acc, false
	}
	return acc, true
}

// ===== Lista y ficha =====

type inventoryRowDTO struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Code     string    `json:"code"`
	Kind     string    `json:"kind"`
	AreaID   uuid.UUID `json:"areaId"`
	AreaName string    `json:"areaName"`
	// DepartmentName: el departamento dueño, «Servidor X (I+D)» (spec/16 §3.7.4).
	DepartmentName *string           `json:"departmentName,omitempty"`
	Serial         *string           `json:"serial,omitempty"`
	Model          *string           `json:"model,omitempty"`
	Attributes     map[string]string `json:"attributes"`
	Active         bool              `json:"active"`
	PlaceName      *string           `json:"placeName,omitempty"`
	FirstIP        string            `json:"firstIp"`
	IPCount        int32             `json:"ipCount"`
	// GlpiID: el equipo viene de GLPI (9.6).
	GlpiID *int32 `json:"glpiId,omitempty"`
	// GroupName: el grupo del que toma la ubicación (000061).
	GroupName *string `json:"groupName,omitempty"`
	// ClientID/ClientName: el cliente dueño del equipo (sin él, es interno).
	ClientID   *uuid.UUID `json:"clientId,omitempty"`
	ClientName *string    `json:"clientName,omitempty"`
}

func attrs(raw []byte) map[string]string {
	out := map[string]string{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func kindOf(k pgtype.Text, t db.AssetType) string {
	if k.Valid {
		return k.String
	}
	return string(t)
}

// List es GET /api/inventory?scope=mine|all&kind=&q=&inactive=true.
func (h *InventoryHandler) List(w http.ResponseWriter, r *http.Request) {
	acc, ok := h.access(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	var areas []uuid.UUID
	if q.Get("scope") != "all" || !acc.viewAll {
		areas = acc.list()
		if acc.viewAll && len(areas) == 0 {
			areas = nil // sin áreas propias (admin): «mi área» es todo
		}
	}
	params := db.ListInventoryParams{Areas: areas, Kind: queryText(q.Get("kind")), Q: queryText(strings.TrimSpace(q.Get("q"))), IncludeInactive: q.Get("inactive") == "true",
		OnlyGlpi: q.Get("source") == "glpi"}
	if g, err := uuid.Parse(q.Get("group")); err == nil {
		params.GroupID = pgtype.UUID{Bytes: g, Valid: true}
	}
	if !acc.viewAll && len(areas) == 0 {
		writeData(w, http.StatusOK, []inventoryRowDTO{})
		return
	}
	rows, err := h.Queries.ListInventory(r.Context(), params)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el inventario")
		return
	}
	out := make([]inventoryRowDTO, 0, len(rows))
	for _, a := range rows {
		out = append(out, inventoryRowDTO{ID: a.ID, Name: a.Name, Code: a.Code, Kind: kindOf(a.KindCode, a.Type), AreaID: a.AreaID, AreaName: a.AreaName,
			Serial: textPtr(a.Serial), Model: textPtr(a.Model), Attributes: attrs(a.Attributes), Active: a.Active, PlaceName: textPtr(a.PlaceName), FirstIP: a.FirstIp, IPCount: a.IpCount, GlpiID: int4Ptr(a.GlpiID),
			GroupName: textPtr(a.GroupName), ClientID: uuidPtr(a.ClientID), ClientName: textPtr(a.ClientName), DepartmentName: textPtr(a.DepartmentName)})
	}
	writeData(w, http.StatusOK, out)
}

type assetIPDTO struct {
	Kind    string `json:"kind"`
	Address string `json:"address"`
	Note    string `json:"note,omitempty"`
}

type assetResponsibleDTO struct {
	Type             string     `json:"type"`
	TypeName         string     `json:"typeName,omitempty"`
	Area             string     `json:"area,omitempty"`
	AreaName         string     `json:"areaName,omitempty"`
	UserID           *uuid.UUID `json:"userId,omitempty"`
	UserName         string     `json:"userName,omitempty"`
	OrganizationID   *uuid.UUID `json:"organizationId,omitempty"`
	OrganizationName string     `json:"organizationName,omitempty"`
}

type assetEventDTO struct {
	ID           uuid.UUID  `json:"id"`
	Kind         string     `json:"kind"`
	Description  string     `json:"description"`
	HappenedAt   time.Time  `json:"happenedAt"`
	UserName     string     `json:"userName,omitempty"`
	TicketID     *uuid.UUID `json:"ticketId,omitempty"`
	TicketNumber *string    `json:"ticketNumber,omitempty"`
}

type assetTicketDTO struct {
	ID           uuid.UUID `json:"id"`
	TicketNumber string    `json:"ticketNumber"`
	Title        string    `json:"title"`
	Status       string    `json:"status"`
	Priority     string    `json:"priority"`
	CreatedAt    time.Time `json:"createdAt"`
}

type assetRequestDTO struct {
	ID              uuid.UUID `json:"id"`
	AssetID         uuid.UUID `json:"assetId"`
	AssetName       string    `json:"assetName"`
	AssetCode       string    `json:"assetCode"`
	Action          string    `json:"action"`
	Reason          string    `json:"reason"`
	RequestedByName string    `json:"requestedByName"`
	AreaName        string    `json:"areaName"`
	CreatedAt       time.Time `json:"createdAt"`
}

type inventoryDetailDTO struct {
	ID                uuid.UUID             `json:"id"`
	Name              string                `json:"name"`
	Code              string                `json:"code"`
	Kind              string                `json:"kind"`
	Area              string                `json:"area"`
	AreaName          string                `json:"areaName"`
	DepartmentName    *string               `json:"departmentName,omitempty"`
	TerritorialUnitID *uuid.UUID            `json:"territorialUnitId,omitempty"`
	PlaceName         *string               `json:"placeName,omitempty"`
	ClientID          *uuid.UUID            `json:"clientId,omitempty"`
	ClientName        *string               `json:"clientName,omitempty"`
	Model             *string               `json:"model,omitempty"`
	Serial            *string               `json:"serial,omitempty"`
	Rack              *string               `json:"rack,omitempty"`
	RackPosition      *string               `json:"rackPosition,omitempty"`
	Address           *string               `json:"address,omitempty"`
	Latitude          *float64              `json:"latitude,omitempty"`
	Longitude         *float64              `json:"longitude,omitempty"`
	GroupID           *uuid.UUID            `json:"groupId,omitempty"`
	GroupName         *string               `json:"groupName,omitempty"`
	Attributes        map[string]string     `json:"attributes"`
	Extra             map[string]string     `json:"extra"`
	Active            bool                  `json:"active"`
	IPs               []assetIPDTO          `json:"ips"`
	Responsibles      []assetResponsibleDTO `json:"responsibles"`
	Events            []assetEventDTO       `json:"events"`
	Tickets           []assetTicketDTO      `json:"tickets"`
	PendingRequest    *assetRequestDTO      `json:"pendingRequest,omitempty"`
	CanEdit           bool                  `json:"canEdit"`
	// CanWork: anota trabajos (también las áreas responsables de otro departamento).
	CanWork   bool `json:"canWork"`
	CanDecide bool `json:"canDecide"`
	// Glpi: de qué ítem de GLPI viene (9.6); sus campos los actualiza GLPI.
	Glpi *assetGlpiDTO `json:"glpi,omitempty"`
}

type assetGlpiDTO struct {
	Itemtype string `json:"itemtype"`
	ID       int32  `json:"id"`
	URL      string `json:"url,omitempty"`
}

// loadAssetFor lee el equipo y corta con 404 si el usuario no lo ve.
func (h *InventoryHandler) loadAssetFor(w http.ResponseWriter, r *http.Request, acc invAccess) (db.GetInventoryAssetRow, []uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "equipo no encontrado")
		return db.GetInventoryAssetRow{}, nil, false
	}
	a, err := h.Queries.GetInventoryAsset(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "equipo no encontrado")
		return a, nil, false
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el equipo")
		return a, nil, false
	}
	areas, err := h.Queries.ListAssetResponsibleAreas(r.Context(), id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el equipo")
		return a, nil, false
	}
	if !acc.canView(areas) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "equipo no encontrado")
		return a, nil, false
	}
	return a, areas, true
}

func (h *InventoryHandler) detail(ctx context.Context, a db.GetInventoryAssetRow, areas []uuid.UUID, acc invAccess) (inventoryDetailDTO, error) {
	d := inventoryDetailDTO{ID: a.ID, Name: a.Name, Code: a.Code, Kind: kindOf(a.KindCode, a.Type), Area: a.AreaCode, AreaName: a.AreaName, DepartmentName: textPtr(a.DepartmentName),
		TerritorialUnitID: uuidPtr(a.TerritorialUnitID), PlaceName: textPtr(a.PlaceName), ClientID: uuidPtr(a.ClientID), ClientName: textPtr(a.ClientName),
		Model: textPtr(a.Model), Serial: textPtr(a.Serial), Rack: textPtr(a.Rack), RackPosition: textPtr(a.RackPosition),
		Address: textPtr(a.Address), Latitude: a.Latitude, Longitude: a.Longitude, GroupID: uuidPtr(a.GroupID), GroupName: textPtr(a.GroupName),
		Attributes: attrs(a.Attributes), Extra: attrs(a.Metadata), Active: a.Active,
		IPs: []assetIPDTO{}, Responsibles: []assetResponsibleDTO{}, Events: []assetEventDTO{}, Tickets: []assetTicketDTO{},
		CanEdit: acc.canEdit(a.AreaID), CanWork: acc.canWork(a.AreaID, areas), CanDecide: acc.canDecide(a.AreaID)}
	if a.GlpiID.Valid {
		d.Glpi = &assetGlpiDTO{Itemtype: a.GlpiItemtype.String, ID: a.GlpiID.Int32}
		if cfg, err := h.Queries.GetGlpiConfig(ctx); err == nil {
			d.Glpi.URL = glpi.WebURL(cfg.ApiUrl, a.GlpiItemtype.String, int(a.GlpiID.Int32))
		}
	}
	ips, err := h.Queries.ListAssetIPs(ctx, a.ID)
	if err != nil {
		return d, err
	}
	for _, ip := range ips {
		d.IPs = append(d.IPs, assetIPDTO{Kind: ip.Kind, Address: ip.Address, Note: ip.Note.String})
	}
	resp, err := h.Queries.ListAssetResponsibles(ctx, a.ID)
	if err != nil {
		return d, err
	}
	codeOf := map[uuid.UUID]string{}
	if all, err := h.Queries.ListTicketAreas(ctx); err == nil {
		for _, x := range all {
			codeOf[x.ID] = x.Code
		}
	}
	for _, rs := range resp {
		dto := assetResponsibleDTO{Type: rs.TypeCode, TypeName: rs.TypeName, UserID: uuidPtr(rs.UserID), UserName: rs.UserName, OrganizationID: uuidPtr(rs.OrganizationID), OrganizationName: rs.OrganizationName.String, AreaName: rs.AreaName.String}
		if rs.AreaID.Valid {
			dto.Area = codeOf[uuid.UUID(rs.AreaID.Bytes)]
		}
		d.Responsibles = append(d.Responsibles, dto)
	}
	events, err := h.Queries.ListAssetEvents(ctx, a.ID)
	if err != nil {
		return d, err
	}
	for _, e := range events {
		d.Events = append(d.Events, assetEventDTO{ID: e.ID, Kind: e.Kind, Description: e.Description, HappenedAt: e.HappenedAt.Time, UserName: e.UserName, TicketID: uuidPtr(e.TicketID), TicketNumber: textPtr(e.TicketNumber)})
	}
	tickets, err := h.Queries.ListAssetTickets(ctx, a.ID)
	if err != nil {
		return d, err
	}
	scope, _ := loadTicketScope(ctx, h.Queries)
	for _, t := range tickets {
		if scope.canView(ticketRef{area: t.AreaID, requested: t.RequestedAreaID, client: t.ClientID, createdBy: t.CreatedBy}) {
			d.Tickets = append(d.Tickets, assetTicketDTO{ID: t.ID, TicketNumber: t.TicketNumber, Title: t.Title, Status: string(t.Status), Priority: string(t.Priority), CreatedAt: t.CreatedAt.Time})
		}
	}
	if pending, err := h.Queries.ListPendingAssetRequests(ctx, nil); err == nil {
		for _, p := range pending {
			if p.AssetID == a.ID {
				d.PendingRequest = &assetRequestDTO{ID: p.ID, AssetID: p.AssetID, AssetName: p.AssetName, AssetCode: p.AssetCode, Action: p.Action, Reason: p.Reason, RequestedByName: p.RequestedByName, AreaName: p.AreaName, CreatedAt: p.CreatedAt.Time}
			}
		}
	}
	return d, nil
}

// Get es GET /api/inventory/{id}.
func (h *InventoryHandler) Get(w http.ResponseWriter, r *http.Request) {
	acc, ok := h.access(w, r)
	if !ok {
		return
	}
	a, areas, ok := h.loadAssetFor(w, r, acc)
	if !ok {
		return
	}
	h.writeDetail(w, r, a, areas, acc)
}

func (h *InventoryHandler) writeDetail(w http.ResponseWriter, r *http.Request, a db.GetInventoryAssetRow, areas []uuid.UUID, acc invAccess) {
	d, err := h.detail(r.Context(), a, areas, acc)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el equipo")
		return
	}
	writeData(w, http.StatusOK, d)
}

// reload vuelve a leer el equipo después de un cambio.
func (h *InventoryHandler) reload(w http.ResponseWriter, r *http.Request, id uuid.UUID, acc invAccess) {
	a, err := h.Queries.GetInventoryAsset(r.Context(), id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el equipo")
		return
	}
	areas, _ := h.Queries.ListAssetResponsibleAreas(r.Context(), id)
	h.writeDetail(w, r, a, areas, acc)
}
