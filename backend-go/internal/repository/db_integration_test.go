//go:build integration

package repository

import (
	"context"
	"os"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/backup"
	"github.com/jackc/pgx/v5"
)

// Las consultas tienen un tiempo máximo, salvo las de copias y restauraciones.
func TestNewPool_TiempoMaximoPorConsulta(t *testing.T) {
	dsn := os.Getenv("BITACORA_TEST_DSN")
	if dsn == "" {
		t.Skip("BITACORA_TEST_DSN no definido")
	}
	ctx := context.Background()
	pool, err := NewPool(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	show := func(q interface {
		QueryRow(context.Context, string, ...any) pgx.Row
	}) (v string) {
		if err := q.QueryRow(ctx, `SHOW statement_timeout`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := show(pool); got != "1min" {
		t.Fatalf("statement_timeout = %s, quiero 1min", got)
	}
	tx, err := backup.BeginLong(ctx, pool, pgx.TxOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := show(tx); got != "0" {
		t.Fatalf("en una copia statement_timeout = %s, quiero 0", got)
	}
	_ = tx.Rollback(ctx)
	if got := show(pool); got != "1min" {
		t.Fatalf("después de la copia quedó en %s", got)
	}
}
