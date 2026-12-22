package main

// `bitacora-app sponsor status | unlock <token>`: el desbloqueo del botón de
// patrocinio, desde la consola del servidor (como en Kudawiki):
//
//	docker exec bitacora-ops-app /bitacora-app sponsor unlock BOP1.<firma>

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/sponsor"
)

var errUsageSponsor = errors.New("uso: bitacora-app sponsor status | unlock <token>")

func runSponsor(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] == "unlock") != (len(args) == 2) || (args[0] != "unlock" && args[0] != "status") {
		return errUsageSponsor
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL no configurada")
	}
	pool, err := repository.NewPool(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	q := db.New(pool)

	if args[0] == "unlock" {
		if err := sponsor.Unlock(ctx, q, args[1], time.Now()); err != nil {
			return err
		}
		auditLog := audit.NewLogger(&repository.AuditStore{Queries: q}, slog.New(slog.NewTextHandler(os.Stderr, nil)))
		auditLog.Log(ctx, "sponsor.unlock", audit.LevelInfo, audit.Success(), map[string]any{"via": "cli"})
		fmt.Println("desbloqueado: el botón de patrocinio ya no aparece. ¡Gracias!")
		return nil
	}
	st, err := q.GetSponsor(ctx)
	if err != nil {
		return err
	}
	fmt.Println("identidad:", st.InstanceID)
	switch {
	case st.UnlockedAt.Valid:
		fmt.Println("desbloqueado:", st.UnlockedAt.Time.Local().Format(time.DateTime))
	case st.LockedUntil.Valid && time.Now().Before(st.LockedUntil.Time):
		fmt.Printf("botón: visible; %d intentos fallidos, próximo intento después de %s\n", st.FailedAttempts, st.LockedUntil.Time.Local().Format(time.DateTime))
	default:
		fmt.Printf("botón: visible; %d intentos fallidos\n", st.FailedAttempts)
	}
	return nil
}
