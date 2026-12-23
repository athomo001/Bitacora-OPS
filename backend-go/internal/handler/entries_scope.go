package handler

import (
	"context"
	"slices"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/modules"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
)

// visibleEntryScopes: los ámbitos de la Bitácora que ve quien llama (spec/16
// §3.2; los departamentos no comparten información, decisión del dueño
// 2026-12-23). SOC ve SOC y General; NOC, NOC y General; con los dos, el admin
// y el auditor, todo (nil = sin restricción).
//
// El alcance lo deja RequireOperational en las rutas de la Bitácora. Sin él
// (llamadas internas y pruebas que llaman al handler directo) no se restringe.
// Van como texto: pgx no codifica un arreglo del enum entry_scope sin registrarlo.
func visibleEntryScopes(ctx context.Context) []string {
	scope, ok := middleware.ModuleScopeFromContext(ctx)
	if !ok {
		return nil
	}
	switch scope {
	case modules.ScopeBoth:
		return nil
	case modules.ScopeSOC:
		return []string{string(db.EntryScopeSoc), string(db.EntryScopeGeneral)}
	case modules.ScopeNOC:
		return []string{string(db.EntryScopeNoc), string(db.EntryScopeGeneral)}
	}
	return []string{} // ScopeNone: nada (RequireOperational ya lo corta con 403)
}

func canSeeEntryScope(ctx context.Context, scope db.EntryScope) bool {
	visible := visibleEntryScopes(ctx)
	return visible == nil || slices.Contains(visible, string(scope))
}

// entryVisible: la entrada existe y quien llama ve su ámbito. Para las acciones
// que escriben directo con el id; fuera de su ámbito responde como si no existiera.
func entryVisible(ctx context.Context, q db.Querier, id uuid.UUID) bool {
	entry, err := q.GetEntry(ctx, id)
	return err == nil && canSeeEntryScope(ctx, entry.Scope)
}
