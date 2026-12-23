//go:build integration

package repository

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Instalación nueva: la app crea todo sola. Arrancar de nuevo no hace nada.
// Una base con tablas pero sin registro no se toca (quedaría "dirty").
func TestMigrate_BaseNuevaYRepetida(t *testing.T) {
	dsn := os.Getenv("BITACORA_TEST_DSN")
	if dsn == "" {
		t.Skip("BITACORA_TEST_DSN no definido")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := fmt.Sprintf("bitacora_migrate_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Skipf("no se puede crear una base de prueba: %v", err)
	}
	defer admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)") //nolint:errcheck // limpieza

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	for i := range 2 {
		if err := Migrate(ctx, pool, logger); err != nil {
			t.Fatalf("vuelta %d: %v", i+1, err)
		}
	}
	entries, err := os.ReadDir("../../sql/migrations")
	if err != nil {
		t.Fatal(err)
	}
	last := entries[len(entries)-1].Name()
	var version int64
	var dirty bool
	if err := pool.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty); err != nil {
		t.Fatal(err)
	}
	if dirty || !strings.HasPrefix(last, fmt.Sprintf("%06d_", version)) {
		t.Fatalf("quedó en %d (dirty=%v), la última es %s", version, dirty, last)
	}

	if _, err := pool.Exec(ctx, `DROP TABLE schema_migrations`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, pool, logger); err == nil || !strings.Contains(err.Error(), "migrate force") {
		t.Fatalf("sin registro y con tablas debe negarse: %v", err)
	}
}
