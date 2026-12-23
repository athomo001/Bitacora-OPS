package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/modules"
	"github.com/google/uuid"
)

type fakeModuleAccess struct {
	flags  modules.Flags
	scopes []string
}

func (f fakeModuleAccess) InstanceFlags(context.Context) (modules.Flags, error) { return f.flags, nil }
func (f fakeModuleAccess) UserModuleAreaCodes(context.Context, uuid.UUID) ([]string, error) {
	return f.scopes, nil
}

func runRequireModule(t *testing.T, access fakeModuleAccess, user AuthenticatedUser) *httptest.ResponseRecorder {
	t.Helper()
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := RequireModule(access, modules.NOC)(ok)
	req := httptest.NewRequest(http.MethodGet, "/api/territorial-units", nil)
	req = req.WithContext(WithUser(req.Context(), user))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRequireModule_InstanceDisabledBlocksEvenAdmin(t *testing.T) {
	rec := runRequireModule(t, fakeModuleAccess{flags: modules.Flags{SOC: true}}, AuthenticatedUser{ID: uuid.New(), Role: "admin"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "module-disabled") {
		t.Fatalf("body sin type module-disabled: %s", rec.Body.String())
	}
}

func TestRequireModule_AdminPassesWhenEnabled(t *testing.T) {
	rec := runRequireModule(t, fakeModuleAccess{flags: modules.Flags{NOC: true}}, AuthenticatedUser{ID: uuid.New(), Role: "admin"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestRequireModule_UserOutsideScopeBlocked(t *testing.T) {
	rec := runRequireModule(t, fakeModuleAccess{flags: modules.Flags{SOC: true, NOC: true}, scopes: []string{"soc"}}, AuthenticatedUser{ID: uuid.New(), Role: "user"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "module-not-in-scope") {
		t.Fatalf("body sin type module-not-in-scope: %s", rec.Body.String())
	}
}

func TestRequireModule_UserInScopePasses(t *testing.T) {
	rec := runRequireModule(t, fakeModuleAccess{flags: modules.Flags{NOC: true}, scopes: []string{"soc", "noc"}}, AuthenticatedUser{ID: uuid.New(), Role: "user"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

// RequireOperational deja pasar al Operativo de SOC/NOC, al admin y al auditor,
// y deja en el contexto qué ámbito ve cada uno.
func TestRequireOperational_DejaElAlcance(t *testing.T) {
	both := modules.Flags{SOC: true, NOC: true}
	cases := []struct {
		name   string
		role   string
		scopes []string
		want   int
		scope  modules.Scope
	}{
		{"operativo SOC", "user", []string{"soc"}, http.StatusOK, modules.ScopeSOC},
		{"operativo NOC", "user", []string{"noc"}, http.StatusOK, modules.ScopeNOC},
		{"admin ve todo", "admin", nil, http.StatusOK, modules.ScopeBoth},
		{"auditor ve todo", "auditor", nil, http.StatusOK, modules.ScopeBoth},
		{"otra área (TI) no entra", "user", []string{"ti"}, http.StatusForbidden, modules.ScopeNone},
		{"sin áreas no entra", "user", nil, http.StatusForbidden, modules.ScopeNone},
	}
	for _, c := range cases {
		var got modules.Scope
		h := RequireOperational(fakeModuleAccess{flags: both, scopes: c.scopes})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got, _ = ModuleScopeFromContext(r.Context())
			w.WriteHeader(http.StatusOK)
		}))
		req := httptest.NewRequest(http.MethodGet, "/api/entries", nil)
		req = req.WithContext(WithUser(req.Context(), AuthenticatedUser{ID: uuid.New(), Role: c.role}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want || (c.want == http.StatusOK && got != c.scope) {
			t.Errorf("%s: status %d alcance %v, want %d %v", c.name, rec.Code, got, c.want, c.scope)
		}
	}
}

type fakeAreas []string

func (f fakeAreas) UserAreaCodes(context.Context, uuid.UUID) ([]string, error) { return f, nil }

func TestRequireModuleOrOwnArea(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	user := AuthenticatedUser{ID: uuid.New(), Role: "user"}
	cases := []struct {
		name  string
		flags modules.Flags
		areas fakeAreas
		want  int
	}{
		{"gente de Infra pasa", modules.Flags{NOC: true}, fakeAreas{"infraestructura"}, http.StatusOK},
		{"solo SOC sin alcance NOC no pasa", modules.Flags{NOC: true}, fakeAreas{"soc"}, http.StatusForbidden},
		{"módulo apagado no pasa ni con área propia", modules.Flags{SOC: true}, fakeAreas{"infraestructura"}, http.StatusForbidden},
	}
	for _, c := range cases {
		h := RequireModuleOrOwnArea(fakeModuleAccess{flags: c.flags}, c.areas, modules.NOC)(ok)
		req := httptest.NewRequest(http.MethodGet, "/api/assets", nil)
		req = req.WithContext(WithUser(req.Context(), user))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: status %d, want %d", c.name, rec.Code, c.want)
		}
	}
}
