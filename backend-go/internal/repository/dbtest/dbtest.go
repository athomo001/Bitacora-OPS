// Package dbtest: una base recién migrada y desechable, para las pruebas que
// no caben en una transacción que se deshace (restaurar, purgar, dos personas
// a la vez). Las demás siguen usando la base de BITACORA_TEST_DSN.
package dbtest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// New crea la base junto a la de BITACORA_TEST_DSN y la borra al terminar.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("BITACORA_TEST_DSN")
	if dsn == "" {
		t.Skip("BITACORA_TEST_DSN no definido")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })
	name := fmt.Sprintf("bitacora_prueba_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, `DROP DATABASE `+name+` WITH (FORCE)`); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	// Fijo y bajo: pedir otra conexión dentro de una transacción se traba acá igual en cualquier equipo.
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	_, here, _, _ := runtime.Caller(0)
	sql := filepath.Join(filepath.Dir(here), "..", "..", "..", "sql")
	files, _ := filepath.Glob(filepath.Join(sql, "migrations", "*.up.sql"))
	if len(files) == 0 {
		t.Fatal("no se encontraron las migraciones")
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	for _, f := range append(files, filepath.Join(sql, "ci_fixture.sql")) {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Conn().PgConn().Exec(ctx, string(raw)).ReadAll(); err != nil {
			t.Fatalf("%s: %v", filepath.Base(f), err)
		}
	}
	return pool
}
