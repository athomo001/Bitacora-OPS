package mail

import (
	"context"
	"time"
)

// MarkSent anota que algo ya salió (correo, GLPI). Insiste y no se corta
// aunque la request o la tarea termine: sin la marca, se envía otra vez.
// shortcut: si la base no vuelve en ~3 s puede salir un duplicado; para
// evitarlo del todo hay que marcar antes de enviar y conciliar al arrancar.
func MarkSent(ctx context.Context, mark func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	err := mark(ctx)
	for wait := time.Second; err != nil && wait <= 2*time.Second; wait *= 2 {
		time.Sleep(wait)
		err = mark(ctx)
	}
	return err
}
