package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/google/uuid"
)

type sessionUsers struct {
	role      string
	validFrom time.Time
}

func (s sessionUsers) GetActiveUser(_ context.Context, id uuid.UUID) (middleware.LookedUpUser, error) {
	return middleware.LookedUpUser{ID: id, Username: "ana", Role: s.role, Active: true, SessionsValidFrom: s.validFrom}, nil
}

type sessionDenylist struct{ err error }

func (d sessionDenylist) IsDenylisted(context.Context, uuid.UUID) (bool, error) { return false, d.err }

func TestRequireAuth_SesionesCerradasYRolesDeLectura(t *testing.T) {
	jwt := auth.NewJWTIssuer([]byte("clave-de-prueba"))
	token, err := jwt.Issue(auth.Claims{UserID: uuid.New(), Username: "ana"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	for _, c := range []struct {
		name, method string
		users        sessionUsers
		denylist     error
		want         int
	}{
		{"sesión normal", "POST", sessionUsers{role: "user"}, nil, 200},
		{"contraseña cambiada después", "GET", sessionUsers{role: "user", validFrom: time.Now().Add(5 * time.Second)}, nil, 401},
		{"token del mismo segundo del cambio", "GET", sessionUsers{role: "user", validFrom: time.Now()}, nil, 200},
		{"no se pudo revisar si se cerró", "GET", sessionUsers{role: "user"}, errors.New("db caída"), 503},
		{"auditor lee", "GET", sessionUsers{role: "auditor"}, nil, 200},
		{"auditor no escribe", "POST", sessionUsers{role: "auditor"}, nil, 403},
		{"invitado no borra", "DELETE", sessionUsers{role: "guest"}, nil, 403},
	} {
		mw := middleware.NewAuth(jwt, c.users, sessionDenylist{c.denylist}, nil)
		r := httptest.NewRequest(c.method, "/api/entries", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		mw.RequireAuth(middleware.ReadOnlyRoles(ok)).ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s: %d, se esperaba %d", c.name, w.Code, c.want)
		}
	}
}
