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
