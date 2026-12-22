package scheduler

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunTicksImmediatelyAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls atomic.Int32
	done := make(chan struct{})
	var once sync.Once
	go func() {
		Run(ctx, slog.New(slog.DiscardHandler), "prueba", time.Millisecond, func(context.Context) error {
			if calls.Add(1) >= 2 {
				once.Do(func() { cancel(); close(done) })
			}
			return nil
		})
		once.Do(func() { close(done) })
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("scheduler did not tick")
	}
	if calls.Load() < 2 {
		t.Fatalf("calls = %d, want immediate and scheduled tick", calls.Load())
	}
}

func TestRunLogsErrorsOnceAndSurvivesPanic(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var buf bytes.Buffer
	calls := 0
	Run(ctx, slog.New(slog.NewTextHandler(&buf, nil)), "correos", time.Millisecond, func(context.Context) error {
		calls++
		switch calls {
		case 1, 2:
			return errors.New("smtp caído")
		case 3:
			panic("nil map")
		case 4:
			return nil
		}
		cancel()
		return nil
	})
	out := buf.String()
	if n := strings.Count(out, "smtp caído"); n != 1 {
		t.Fatalf("el error repetido debe anotarse una vez, salió %d:\n%s", n, out)
	}
	for _, want := range []string{"task=correos", "nil map", "recuperada"} {
		if !strings.Contains(out, want) {
			t.Fatalf("falta %q en el log:\n%s", want, out)
		}
	}
}

func TestStatus_GuardaElUltimoResultadoYAvisaSoloErroresNuevos(t *testing.T) {
	var avisos []string
	OnFailure(func(name, msg string) { avisos = append(avisos, name+": "+msg) })
	defer OnFailure(nil)

	name := "prueba.estado"
	register(name, time.Minute)
	ahora := time.Now()
	record(name, ahora, 5*time.Millisecond, nil, false)
	record(name, ahora, 5*time.Millisecond, errors.New("se cayó"), true)
	record(name, ahora, 5*time.Millisecond, errors.New("se cayó"), false) // el mismo error: sin aviso nuevo

	var got Status
	for _, s := range Snapshot() {
		if s.Name == name {
			got = s
		}
	}
	if got.Runs != 3 || got.Failures != 2 || got.LastError != "se cayó" || got.LastOKAt == nil || got.IntervalSeconds != 60 {
		t.Fatalf("estado inesperado: %+v", got)
	}
	if len(avisos) != 1 || avisos[0] != "prueba.estado: se cayó" {
		t.Fatalf("debía avisar una sola vez: %v", avisos)
	}
	record(name, ahora, time.Millisecond, nil, false)
	for _, s := range Snapshot() {
		if s.Name == name && s.LastError != "" {
			t.Fatalf("al salir bien debe quedar sin error: %+v", s)
		}
	}
}
