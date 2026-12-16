package handler

import (
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ldapauth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestMatchLdapRule(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	rules := []db.ListLdapRulesRow{{GroupID: "1", DepartmentID: a}, {GroupID: "2", DepartmentID: b}}
	both := []ldapauth.Group{{ID: "2"}, {ID: "1"}, {ID: "sin regla"}}
	if matchLdapRule(rules, []ldapauth.Group{{ID: "sin regla"}}, pgtype.UUID{}) != nil {
		t.Error("sin grupo con regla no hay departamento")
	}
	if r := matchLdapRule(rules, both, pgtype.UUID{}); r == nil || r.DepartmentID != a {
		t.Error("en dos grupos vale la primera regla")
	}
	if r := matchLdapRule(rules, both, pgUUIDOf(b)); r == nil || r.DepartmentID != b {
		t.Error("en dos grupos se queda en el departamento que ya tiene")
	}
	if r := matchLdapRule(rules, both[1:2], pgUUIDOf(b)); r == nil || r.DepartmentID != a {
		t.Error("si salió de su grupo, cambia")
	}
}

func TestTooManyOut(t *testing.T) {
	for _, c := range []struct {
		out, accounts int
		want          bool
	}{{0, 0, false}, {1, 2, false}, {2, 3, true}, {10, 100, false}, {11, 100, true}} {
		if got := tooManyOut(c.out, c.accounts); got != c.want {
			t.Errorf("%d de %d: %v", c.out, c.accounts, got)
		}
	}
}
