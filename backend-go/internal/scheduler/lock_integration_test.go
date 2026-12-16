//go:build integration

package scheduler

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Dos servidores: mientras uno hace la tarea el otro no, y si el primero se
// cae el candado queda libre.
func TestLock_UnServidorALaVez(t *testing.T) {
	dsn := os.Getenv("BITACORA_TEST_DSN")
	if dsn == "" {
		t.Skip("BITACORA_TEST_DSN no definido")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a, b := &Lock{Config: cfg}, &Lock{Config: cfg}
	runs := 0
	tick := func(context.Context) error { runs++; return nil }
	err = a.Only("correos", func(ctx context.Context) error {
		if err := b.Only("correos", tick)(ctx); !errors.Is(err, ErrBusy) {
			t.Errorf("el otro servidor no debe correrla: %v", err)
		}
		if err := b.Only("otra", tick)(ctx); err != nil {
			t.Errorf("otra tarea sí corre: %v", err)
		}
		return a.conn.Close(ctx) // se cae en mitad de la tarea
	})(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []*Lock{b, a} { // a vuelve a conectarse
		err := ErrBusy
		for i := 0; i < 50 && errors.Is(err, ErrBusy); i++ { // la base tarda un instante en notar la caída
			time.Sleep(20 * time.Millisecond)
			err = l.Only("correos", tick)(ctx)
		}
		if err != nil {
			t.Error(err)
		}
		defer l.conn.Close(ctx)
	}
	if runs != 3 {
		t.Errorf("corrió %d veces, quería 3", runs)
	}
}
