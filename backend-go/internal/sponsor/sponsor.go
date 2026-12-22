// Package sponsor es el botón de patrocinio (el mismo de Kudawiki): se muestra
// hasta que el autor desbloquea esta instalación con un token que firma con su
// llave privada Ed25519 (la herramienta sponsor-unlocker, fuera del
// repositorio). Aquí solo está la llave pública: con ella nadie puede fabricar
// un token. La app nunca se limita: un token equivocado solo hace esperar al
// próximo intento y agranda el botón.
package sponsor

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// Lo que se firma es "bitacora-ops:<instanceId>": un token de otro proyecto del autor no sirve acá.
	projectID   = "bitacora-ops"
	tokenPrefix = "BOP1"
	// URL es la página de patrocinio del autor.
	URL = "https://github.com/sponsors/athomo001"
	// Esperas del próximo intento después de un token equivocado: 1 minuto los
	// tres primeros, y 2 días desde el cuarto seguido.
	shortWait    = time.Minute
	longWait     = 48 * time.Hour
	longAfter    = 4
	maxGrowLevel = 4
)

const publicKeyPEM = `-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEA+VPIqxu6viS7CNexXWsugDLbD0Yk6FBELpgJ1kLbXgA=
-----END PUBLIC KEY-----`

// publicKey es variable para que las pruebas firmen con una llave propia.
var publicKey = mustPublicKey(publicKeyPEM)

func mustPublicKey(s string) ed25519.PublicKey {
	b, _ := pem.Decode([]byte(s))
	if b == nil {
		panic("sponsor: llave pública inválida")
	}
	k, err := x509.ParsePKIXPublicKey(b.Bytes)
	if err != nil {
		panic(err)
	}
	return k.(ed25519.PublicKey)
}

var ErrInvalidToken = errors.New("token inválido")

// WaitError: hay que esperar hasta Until para volver a intentar.
type WaitError struct{ Until time.Time }

func (e WaitError) Error() string {
	return "demasiados intentos fallidos: vuelve a intentar después de " + e.Until.Local().Format(time.DateTime)
}

type store interface {
	GetSponsor(ctx context.Context) (db.Sponsor, error)
	SaveSponsorAttempt(ctx context.Context, arg db.SaveSponsorAttemptParams) error
}

// Status es lo que ve la barra lateral y el login: si va el botón y cuánto
// creció (0 a 4, uno por fallo).
type Status struct {
	Visible bool   `json:"visible"`
	Level   int    `json:"level"`
	URL     string `json:"url"`
}

func GetStatus(ctx context.Context, s store) (Status, error) {
	st, err := s.GetSponsor(ctx)
	if err != nil {
		return Status{}, err
	}
	return Status{Visible: !st.UnlockedAt.Valid, Level: min(int(st.FailedAttempts), maxGrowLevel), URL: URL}, nil
}

// Unlock prueba un token. Durante la espera de un fallo anterior ni lo
// verifica: WaitError. Uno equivocado suma un fallo y fija la próxima espera.
// Ya desbloqueada, no hace nada.
func Unlock(ctx context.Context, s store, token string, now time.Time) error {
	st, err := s.GetSponsor(ctx)
	if err != nil {
		return err
	}
	if st.UnlockedAt.Valid {
		return nil
	}
	if st.LockedUntil.Valid && now.Before(st.LockedUntil.Time) {
		return WaitError{st.LockedUntil.Time}
	}
	if Verify(st.InstanceID, token) {
		return s.SaveSponsorAttempt(ctx, db.SaveSponsorAttemptParams{UnlockedAt: pgtype.Timestamptz{Time: now, Valid: true}})
	}
	failed := st.FailedAttempts + 1
	wait := shortWait
	if failed >= longAfter {
		wait = longWait
	}
	until := now.Add(wait)
	if err := s.SaveSponsorAttempt(ctx, db.SaveSponsorAttemptParams{FailedAttempts: failed, LockedUntil: pgtype.Timestamptz{Time: until, Valid: true}}); err != nil {
		return err
	}
	return fmt.Errorf("%w (intento %d): vuelve a intentar después de %s", ErrInvalidToken, failed, until.Local().Format(time.DateTime))
}

// Verify comprueba "BOP1.<firma>": la firma Ed25519 de "bitacora-ops:<instanceId>"
// en base64url sin relleno, escrita de una sola forma (la que da sponsor-unlocker).
func Verify(instanceID, token string) bool {
	prefix, enc, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok || prefix != tokenPrefix || strings.Contains(enc, ".") {
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || len(sig) != ed25519.SignatureSize || base64.RawURLEncoding.EncodeToString(sig) != enc {
		return false
	}
	return ed25519.Verify(publicKey, []byte(projectID+":"+instanceID), sig)
}
