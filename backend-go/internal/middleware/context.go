// Package middleware trae el contexto de request/actor a cada handler
// (spec/07-backend-arquitectura-go.md sección 6: request ID, IP, user
// autenticado) para que audit.Log() nunca tenga que recibirlo a mano.
package middleware

import (
	"context"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/modules"
	"github.com/google/uuid"
)

type userContextKey struct{}

// AuthenticatedUser es el usuario ya verificado por RequireAuth — más
// completo que audit.Actor (incluye MustChangePassword, que los handlers
// necesitan para el gate de FORCE_SETUP_REQUIRED).
type AuthenticatedUser struct {
	ID                 uuid.UUID
	Username           string
	Role               string
	MustChangePassword bool
	IsSuperAdmin       bool
	JTI                uuid.UUID
}

func WithUser(ctx context.Context, user AuthenticatedUser) context.Context {
	return context.WithValue(ctx, userContextKey{}, user)
}

func UserFromContext(ctx context.Context) (AuthenticatedUser, bool) {
	user, ok := ctx.Value(userContextKey{}).(AuthenticatedUser)
	return user, ok
}

type moduleScopeKey struct{}

// WithModuleScope guarda qué abre de SOC/NOC quien llama (lo pone RequireOperational).
func WithModuleScope(ctx context.Context, scope modules.Scope) context.Context {
	return context.WithValue(ctx, moduleScopeKey{}, scope)
}

// ModuleScopeFromContext: false si la request no pasó por RequireOperational.
func ModuleScopeFromContext(ctx context.Context) (modules.Scope, bool) {
	scope, ok := ctx.Value(moduleScopeKey{}).(modules.Scope)
	return scope, ok
}
