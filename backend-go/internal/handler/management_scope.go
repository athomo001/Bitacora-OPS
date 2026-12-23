package handler

import (
	"context"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// Qué ve cada CSM en Gestión (spec/16 §3.5.1 y §3.7.3): su alcance es
// explícito (Administración → Departamentos y áreas): «todo», o
// departamentos y áreas, con los tickets, metas e indicadores de esas áreas
// y los clientes que atienden, más los suyos. Sin alcance no ve nada
// (decisión del dueño 2026-12-23; antes, sin alcance veía todo).

// loadManagementScope: las áreas del alcance de una persona con perfil
// Gestión (nil = ve todo; vacío = nada).
func loadManagementScope(ctx context.Context, q *db.Queries, id uuid.UUID) (map[uuid.UUID]bool, error) {
	all, err := q.HasManagementScopeAll(ctx, id)
	if err != nil || all {
		return nil, err
	}
	rows, err := q.ListManagementScopeAreas(ctx, id)
	if err != nil {
		return map[uuid.UUID]bool{}, err
	}
	out := make(map[uuid.UUID]bool, len(rows))
	for _, a := range rows {
		out[a] = true
	}
	return out, nil
}

// limited: una CSM con alcance ve solo lo suyo en Gestión.
func (u agendaUser) limited() bool { return !u.admin && u.scope != nil }

// seesArea: el área entra en lo que ve en Gestión (sus jefaturas, su alcance
// o todo).
func (u agendaUser) seesArea(id uuid.UUID) bool {
	return u.admin || u.leads[id] || (u.gestion && (u.scope == nil || u.scope[id]))
}

// clientScope: los clientes que ve una CSM con alcance (nil = todos).
func (h *ManagementHandler) clientScope(ctx context.Context, u agendaUser) (map[uuid.UUID]bool, error) {
	if !u.limited() {
		return nil, nil
	}
	areas := make([]uuid.UUID, 0, len(u.scope)+len(u.leads))
	for a := range u.scope {
		areas = append(areas, a)
	}
	for a := range u.leads {
		areas = append(areas, a)
	}
	ids, err := h.Queries.ListClientsWithTicketsInAreas(ctx, areas)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// clientAllowed: el cliente entra en lo que ve (todos, los que atienden sus
// áreas o los que tiene a cargo).
func clientAllowed(scope map[uuid.UUID]bool, client uuid.UUID, csm pgtype.UUID, me uuid.UUID) bool {
	return scope == nil || scope[client] || (csm.Valid && uuid.UUID(csm.Bytes) == me)
}

// clientVisible: lo mismo para un cliente por su id (la ficha, el resumen,
// las notas).
func (h *ManagementHandler) clientVisible(ctx context.Context, u agendaUser, client uuid.UUID) (bool, error) {
	scope, err := h.clientScope(ctx, u)
	if err != nil || scope == nil {
		return err == nil, err
	}
	if scope[client] {
		return true, nil
	}
	org, err := h.Queries.GetOrganization(ctx, client)
	if err != nil {
		return false, nil
	}
	return clientAllowed(scope, client, org.CsmUserID, u.id), nil
}

// csmCover: una CSM marcada y los clientes que cubre por su alcance (nil =
// todos: alcance «todo», o con todas las áreas activas en él).
type csmCover struct {
	id      uuid.UUID
	name    string
	clients map[uuid.UUID]bool
}

// csmCoverage: quién atiende a un cliente que no tiene CSM a cargo. Así, la
// CSM asignada en Departamentos y áreas (o la que ve todo) aparece en la
// ficha y en «Mis cuentas» sin tener que ponerla cliente por cliente.
type csmCoverage []csmCover

func (h *ManagementHandler) loadCSMCoverage(ctx context.Context) (csmCoverage, error) {
	people, err := h.Queries.ListMarkedCSMs(ctx)
	if err != nil || len(people) == 0 {
		return nil, err
	}
	areas, err := h.Queries.ListAreas(ctx)
	if err != nil {
		return nil, err
	}
	out := make(csmCoverage, 0, len(people))
	for _, p := range people {
		scope, err := loadManagementScope(ctx, h.Queries, p.ID)
		if err != nil {
			return nil, err
		}
		cover := csmCover{id: p.ID, name: p.Name}
		if scope != nil && !coversAllAreas(scope, areas) {
			ids := make([]uuid.UUID, 0, len(scope))
			for a := range scope {
				ids = append(ids, a)
			}
			clients, err := h.Queries.ListClientsWithTicketsInAreas(ctx, ids)
			if err != nil {
				return nil, err
			}
			cover.clients = make(map[uuid.UUID]bool, len(clients))
			for _, c := range clients {
				cover.clients[c] = true
			}
		}
		out = append(out, cover)
	}
	return out, nil
}

func coversAllAreas(scope map[uuid.UUID]bool, areas []db.Area) bool {
	for _, a := range areas {
		if a.Active && !scope[a.ID] {
			return false
		}
	}
	return true
}

// of: las CSM que cubren al cliente.
func (c csmCoverage) of(client uuid.UUID) []csmCover {
	var out []csmCover
	for _, p := range c {
		if p.clients == nil || p.clients[client] {
			out = append(out, p)
		}
	}
	return out
}
