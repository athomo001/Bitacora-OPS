package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"
)

// Run executes one scheduler tick immediately and then at the configured interval.
// Un error o un panic de la tarea queda en el log con su nombre y no detiene
// las siguientes corridas ni el proceso.
func Run(ctx context.Context, logger *slog.Logger, name string, interval time.Duration, tick func(context.Context) error) {
	if interval <= 0 {
		interval = time.Minute
	}
	last := "" // el mismo error repetido se anota una vez, no en cada corrida
	run := func() {
		err := safely(ctx, logger, name, tick)
		switch {
		case ctx.Err() != nil, errors.Is(err, ErrBusy):
		case err == nil:
			if last != "" {
				logger.Info("tarea programada recuperada", "task", name)
			}
			last = ""
		case err.Error() != last:
			last = err.Error()
			logger.Error("falló una tarea programada", "task", name, "error", err)
		}
	}
	run()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

func safely(ctx context.Context, logger *slog.Logger, name string, tick func(context.Context) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			logger.Error("panic en una tarea programada", "task", name, "panic", p, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return tick(ctx)
}
