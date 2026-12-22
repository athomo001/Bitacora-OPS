package sponsor

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
)

// memStore es la fila de sponsor en memoria.
type memStore struct{ row db.Sponsor }

func (m *memStore) GetSponsor(context.Context) (db.Sponsor, error) { return m.row, nil }
func (m *memStore) SaveSponsorAttempt(_ context.Context, a db.SaveSponsorAttemptParams) error {
	m.row.UnlockedAt, m.row.FailedAttempts, m.row.LockedUntil = a.UnlockedAt, a.FailedAttempts, a.LockedUntil
	return nil
}

// sign arma el token como sponsor-unlocker: "BOP1." + firma de "bitacora-ops:<id>" en base64url.
func sign(priv ed25519.PrivateKey, project, id string) string {
	return "BOP1." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte(project+":"+id)))
}

func TestUnlock(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	real := publicKey
	publicKey = pub
	t.Cleanup(func() { publicKey = real })

	ctx := context.Background()
	id := strings.Repeat("ab12", 16)
	store := &memStore{row: db.Sponsor{ID: true, InstanceID: id}}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	if st, _ := GetStatus(ctx, store); !st.Visible || st.Level != 0 || st.URL != URL {
		t.Errorf("estado inicial = %+v", st)
	}

	good := sign(priv, "bitacora-ops", id)
	for _, bad := range []string{
		sign(priv, "kudawiki", id),         // de otro proyecto
		sign(priv, "bitacora-ops", id+"x"), // de otra instalación
		"KDW1." + good[len("BOP1."):],      // otro prefijo
		good + "=",                         // otra forma de escribir la firma
		good + ".x", "BOP1.", "", "basura", // malformados
	} {
		if Verify(id, bad) {
			t.Errorf("verificó %q", bad)
		}
	}
	if !Verify(id, " "+good+"\n") {
		t.Fatal("el token correcto no verificó")
	}

	// Tres fallos: un minuto de espera cada uno; durante la espera ni se verifica.
	for i := 1; i <= 3; i++ {
		if err := Unlock(ctx, store, "BOP1.malo", now); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("intento %d = %v", i, err)
		}
		if err := Unlock(ctx, store, good, now); !errors.As(err, new(WaitError)) {
			t.Fatalf("dentro de la espera = %v", err)
		}
		now = now.Add(time.Minute)
	}
	if st, _ := GetStatus(ctx, store); st.Level != 3 || !st.Visible {
		t.Errorf("tras 3 fallos = %+v", st)
	}
	// El cuarto: dos días.
	_ = Unlock(ctx, store, "BOP1.malo", now)
	if r := store.row; r.FailedAttempts != 4 || !r.LockedUntil.Time.Equal(now.Add(48*time.Hour)) {
		t.Errorf("4.º fallo = %+v", r)
	}
	now = now.Add(47 * time.Hour)
	if err := Unlock(ctx, store, good, now); !errors.As(err, new(WaitError)) {
		t.Fatalf("antes de 2 días = %v", err)
	}
	now = now.Add(time.Hour)
	if err := Unlock(ctx, store, good, now); err != nil {
		t.Fatal(err)
	}
	if st, _ := GetStatus(ctx, store); st.Visible || st.Level != 0 {
		t.Errorf("desbloqueado = %+v", st)
	}
	if r := store.row; r.FailedAttempts != 0 || r.LockedUntil.Valid {
		t.Errorf("fila desbloqueada = %+v", r)
	}
	// Ya desbloqueada, nada la vuelve a mostrar.
	if err := Unlock(ctx, store, "BOP1.malo", now); err != nil || !store.row.UnlockedAt.Valid {
		t.Errorf("tras desbloquear = %v", err)
	}
}

// La llave pública incrustada es la de sponsor-unlocker.
func TestPublicKey(t *testing.T) {
	if len(publicKey) != ed25519.PublicKeySize {
		t.Fatal("llave incrustada inválida")
	}
}
