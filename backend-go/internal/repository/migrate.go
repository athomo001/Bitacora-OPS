package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	sqlfiles "github.com/athomo001/Bitacora-OPS/backend-go/sql"
	"github.com/golang-migrate/migrate/v4"
	pgxmigrate "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

// Migrate aplica las migraciones que falten, las mismas que `migrate up` y
// con su misma tabla (schema_migrations). El driver toma un candado de
// Postgres: dos instancias arrancando a la vez no migran dos veces.
func Migrate(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) error {
	src, err := iofs.New(sqlfiles.Migrations, "migrations")
	if err != nil {
		return err
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	driver, err := pgxmigrate.WithInstance(sqlDB, &pgxmigrate.Config{})
	if err != nil {
		_ = sqlDB.Close()
		return fmt.Errorf("migraciones: %w", err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "pgx5", driver)
	if err != nil {
		_ = driver.Close()
		return fmt.Errorf("migraciones: %w", err)
	}
	// Devuelve la conexión que tomó (sin esto queda ocupada para siempre); el
	// pool de la app sigue abierto.
	defer m.Close() //nolint:errcheck // ya migró o ya falló
	before, dirty, err := m.Version()
	if dirty {
		return fmt.Errorf("la migración %d quedó a medias (base \"dirty\"): revisa qué falló, corrígelo y marca la versión con `migrate force`", before)
	}
	if errors.Is(err, migrate.ErrNilVersion) {
		// Sin registro pero con tablas: partir de la 1 la dejaría "dirty".
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass('public.users') IS NOT NULL`).Scan(&exists); err != nil {
			return fmt.Errorf("migraciones: %w", err)
		}
		if exists {
			return errors.New("la base ya tiene tablas pero no dice en qué migración está (falta schema_migrations): márcala con `migrate force <versión>` antes de arrancar")
		}
	} else if err != nil {
		return fmt.Errorf("migraciones: %w", err)
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("no se pudo aplicar las migraciones (después de la %d): %w", before, err)
	}
	after, _, _ := m.Version()
	if after != before {
		logger.Info("migraciones aplicadas", "desde", before, "hasta", after)
	}
	return nil
}
