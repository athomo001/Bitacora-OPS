package handler

import (
	"context"
	"errors"
	"log/slog"
)

// logged deja en el log un guardado secundario que falló (una nota, una marca,
// un contador): lo principal ya quedó hecho y no se deshace por eso.
func logged(what string, err error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("no se pudo guardar un dato secundario", "operation", what, "error", err)
	}
}
