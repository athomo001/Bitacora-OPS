// Punto de entrada del backend de BitacoraSOC (Go 1.27).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "sponsor" {
		if err := runSponsor(context.Background(), os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if err := run(context.Background(), logger); err != nil {
		logger.Error("bitacora-app terminó con error", "error", err)
		os.Exit(1)
	}
}

// run arranca el servidor hasta la señal de apagado o hasta que se cancele ctx.
func run(ctx context.Context, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := newApp(ctx, logger)
	if err != nil {
		return err
	}
	defer a.pool.Close()
	rootHandler, err := a.handler()
	if err != nil {
		return err
	}
	a.startTasks(ctx)

	srv := &http.Server{
		Addr:         a.addr,
		Handler:      rootHandler,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Origen aislado de complementos: otro puerto, otro servidor, sin nada
	// del API de la app (solo archivos publicados y browser-state).
	complementsSrv := &http.Server{
		Addr:         a.complementsAddr,
		Handler:      middleware.Metadata(a.complementsHandler.OriginHandler()),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	serveErr := make(chan error, 2)
	go func() {
		logger.Info("origen de complementos escuchando", "addr", a.complementsAddr, "public", a.complementsPublicURL)
		if err := complementsSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()
	go func() {
		logger.Info("bitacora-app escuchando", "addr", a.addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()

	select {
	case <-ctx.Done():
		logger.Info("señal de apagado recibida, iniciando graceful shutdown")
	case err := <-serveErr:
		if err != nil {
			return err
		}
	}

	// Graceful shutdown: deja terminar requests en curso (incluidas conexiones
	// SSE de larga duración) antes de cerrar el proceso — protocolo de
	// despliegue sin pérdida de sesión, spec/09-alta-disponibilidad-2-nodos.md
	// sección 9.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = complementsSrv.Shutdown(shutdownCtx)
	return srv.Shutdown(shutdownCtx)
}
