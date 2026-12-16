package forward

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// argsDB solo anota lo que se iba a guardar.
type argsDB struct{ args []any }

func (d *argsDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("sin base")
}
func (d *argsDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("sin base")
}
func (d *argsDB) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	d.args = args
	return noRow{}
}

type noRow struct{}

func (noRow) Scan(...any) error { return errors.New("sin base") }

// PostgreSQL rechaza un texto cortado a mitad de una letra: la falla no se
// guardaba y el destino nunca se daba por caído.
func TestFailGuardaTextoValido(t *testing.T) {
	store := &argsDB{}
	w := &Worker{Queries: db.New(store)}
	w.fail(context.Background(), db.ForwardDestination{}, errors.New("x"+strings.Repeat("ó", maxErrorLen)))
	found := false
	for _, a := range store.args {
		if s, ok := a.(pgtype.Text); ok {
			found = true
			if !utf8.ValidString(s.String) || len(s.String) < maxErrorLen-2 {
				t.Errorf("texto inválido o corto: %d bytes", len(s.String))
			}
		}
	}
	if !found {
		t.Fatal("no se intentó guardar el error")
	}
}
