package ratelimit_test

import (
	"context"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ratelimit"
)

type fakeWindow struct {
	attemptCount    int
	windowStartedAt time.Time
}

type fakeStore struct {
	windows map[string]fakeWindow
	now     time.Time
}

func newFakeStore() *fakeStore { return &fakeStore{windows: map[string]fakeWindow{}} }

func (s *fakeStore) Get(ctx context.Context, ip string) (ratelimit.Window, bool, error) {
	w, ok := s.windows[ip]
	if !ok {
		return ratelimit.Window{}, false, nil
	}
	return ratelimit.Window{AttemptCount: w.attemptCount, WindowStartedAt: w.windowStartedAt}, true, nil
}

func (s *fakeStore) Reset(ctx context.Context, ip string) error {
	delete(s.windows, ip)
	return nil
}

func (s *fakeStore) Increment(ctx context.Context, ip string, now time.Time) (int, error) {
	w, ok := s.windows[ip]
	if !ok {
		w = fakeWindow{attemptCount: 0, windowStartedAt: now}
	}
	w.attemptCount++
	s.windows[ip] = w
	return w.attemptCount, nil
}

func (s *fakeStore) Decrement(ctx context.Context, ip string) error {
	if w, ok := s.windows[ip]; ok && w.attemptCount > 0 {
		w.attemptCount--
		s.windows[ip] = w
	}
	return nil
}

func (s *fakeStore) Fail(_ context.Context, key string) error {
	s.windows[key] = fakeWindow{s.windows[key].attemptCount + 1, s.now}
	return nil
}

func TestLoginLimiter_LaPausaCreceYNoAlcanzaAOtraRed(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	l := newLimiter(store, time.Now())
	store.now = l.Now()
	for fails, want := range []time.Duration{0, 0, 0, 0, 0, 30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute} {
		if got := l.Pause(ctx, "ana|casa"); got != want {
			t.Errorf("con %d fallos: %v, se esperaba %v", fails, got, want)
		}
		_ = l.Fail(ctx, "ana|casa")
	}
	if got := l.Pause(ctx, "ana|oficina"); got != 0 {
		t.Errorf("los fallos desde otra red no la frenan: %v", got)
	}
	store.now = l.Now().Add(-16 * time.Minute)
	_ = l.Fail(ctx, "ana|casa")
	if got := l.Pause(ctx, "ana|casa"); got != 0 {
		t.Errorf("pasada la pausa puede volver a probar: %v", got)
	}
	_ = l.Forget(ctx, "ana|casa")
	_ = l.Fail(ctx, "ana|casa")
	if got := l.Pause(ctx, "ana|casa"); got != 0 {
		t.Errorf("al entrar bien empieza de cero: %v", got)
	}
}

func TestLoginLimiter_LosIngresosCorrectosNoGastanCupo(t *testing.T) {
	l := newLimiter(newFakeStore(), time.Now())
	ctx := context.Background()
	for i := 0; i < 20; i++ { // un turno completo detrás de la misma IP
		if blocked, _, err := l.RegisterAttempt(ctx, "10.0.0.1"); err != nil || blocked {
			t.Fatalf("ingreso correcto %d: blocked=%v err=%v", i+1, blocked, err)
		}
		_ = l.Refund(ctx, "10.0.0.1")
	}
	// Un ingreso correcto en medio no borra los fallos anteriores.
	for i := 0; i < 5; i++ {
		_, _, _ = l.RegisterAttempt(ctx, "10.0.0.1")
	}
	_ = l.Refund(ctx, "10.0.0.1")
	_, _, _ = l.RegisterAttempt(ctx, "10.0.0.1")
	if blocked, _, _ := l.RegisterAttempt(ctx, "10.0.0.1"); !blocked {
		t.Fatal("los fallos acumulados deben seguir bloqueando")
	}
}

func newLimiter(store ratelimit.Store, now time.Time) *ratelimit.LoginLimiter {
	return &ratelimit.LoginLimiter{
		Store:          store,
		MaxAttempts:    5,
		WindowDuration: 15 * time.Minute,
		Now:            func() time.Time { return now },
	}
}

func TestLoginLimiter_PermiteHastaElLimite(t *testing.T) {
	store := newFakeStore()
	now := time.Now()
	limiter := newLimiter(store, now)

	for i := 1; i <= 5; i++ {
		blocked, _, err := limiter.RegisterAttempt(context.Background(), "10.0.0.1")
		if err != nil {
			t.Fatalf("intento %d: error inesperado: %v", i, err)
		}
		if blocked {
			t.Fatalf("intento %d no debería estar bloqueado (límite es 5)", i)
		}
	}
}

func TestLoginLimiter_BloqueaAlSextoIntento(t *testing.T) {
	store := newFakeStore()
	now := time.Now()
	limiter := newLimiter(store, now)

	for i := 1; i <= 5; i++ {
		if _, _, err := limiter.RegisterAttempt(context.Background(), "10.0.0.1"); err != nil {
			t.Fatalf("intento %d: error inesperado: %v", i, err)
		}
	}
	blocked, retryAfter, err := limiter.RegisterAttempt(context.Background(), "10.0.0.1")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if !blocked {
		t.Fatal("el 6to intento en 15min debería estar bloqueado")
	}
	if retryAfter <= 0 {
		t.Fatalf("retryAfter debería ser positivo, fue %v", retryAfter)
	}
}

func TestLoginLimiter_IPsDistintasNoComparteCupo(t *testing.T) {
	store := newFakeStore()
	now := time.Now()
	limiter := newLimiter(store, now)

	for i := 1; i <= 5; i++ {
		if _, _, err := limiter.RegisterAttempt(context.Background(), "10.0.0.1"); err != nil {
			t.Fatalf("intento %d (IP 1): error inesperado: %v", i, err)
		}
	}
	// IP distinta: no debería estar afectada por los 5 intentos de la otra.
	blocked, _, err := limiter.RegisterAttempt(context.Background(), "10.0.0.2")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if blocked {
		t.Fatal("una IP distinta no debería compartir el cupo de otra")
	}
}

func TestLoginLimiter_VentanaVencidaResetea(t *testing.T) {
	store := newFakeStore()
	start := time.Now()
	limiter := newLimiter(store, start)

	for i := 1; i <= 5; i++ {
		if _, _, err := limiter.RegisterAttempt(context.Background(), "10.0.0.1"); err != nil {
			t.Fatalf("intento %d: error inesperado: %v", i, err)
		}
	}

	// Avanza el reloj más allá de la ventana de 15 minutos.
	limiter.Now = func() time.Time { return start.Add(16 * time.Minute) }

	blocked, _, err := limiter.RegisterAttempt(context.Background(), "10.0.0.1")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if blocked {
		t.Fatal("una ventana vencida debería resetear el cupo, no seguir bloqueando")
	}
}
