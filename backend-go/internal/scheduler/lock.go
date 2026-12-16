package scheduler

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrBusy: otro servidor está haciendo esta misma tarea.
var ErrBusy = errors.New("otro servidor está haciendo esta tarea")

// Lock deja que cada tarea corra en un solo servidor a la vez, con candados de
// PostgreSQL: si el servidor se cae, la base los suelta sola. Usa una conexión
// propia porque con las del pool las tareas podrían agotarlo esperándose.
// shortcut: si esa conexión se corta en mitad de un envío, el otro servidor
// puede repetirlo; para evitarlo hay que reservar cada correo en la base.
type Lock struct {
	Config *pgx.ConnConfig
	mu     sync.Mutex
	conn   *pgx.Conn
}

// Only envuelve una tarea; devuelve ErrBusy si la tiene otro servidor.
func (l *Lock) Only(name string, tick func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		conn, err := l.acquire(ctx, name)
		if err != nil {
			return err
		}
		defer l.release(ctx, conn, name)
		return tick(ctx)
	}
}

// Sin la cancelación de quien llama: cortar una consulta cierra la conexión y
// soltaría los candados de las demás tareas.
func detached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
}

func (l *Lock) acquire(ctx context.Context, name string) (*pgx.Conn, error) {
	ctx, cancel := detached(ctx)
	defer cancel()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn == nil || l.conn.IsClosed() {
		conn, err := pgx.ConnectConfig(ctx, l.Config)
		if err != nil {
			return nil, err
		}
		l.conn = conn
	}
	var ok bool
	if err := l.conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended('bitacora.task.' || $1::text, 0))`, name).Scan(&ok); err != nil {
		_ = l.conn.Close(ctx) // la próxima corrida abre otra
		return nil, err
	}
	if !ok {
		return nil, ErrBusy
	}
	return l.conn, nil
}

func (l *Lock) release(ctx context.Context, conn *pgx.Conn, name string) {
	ctx, cancel := detached(ctx)
	defer cancel()
	l.mu.Lock()
	defer l.mu.Unlock()
	if conn.IsClosed() {
		return
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended('bitacora.task.' || $1::text, 0))`, name); err != nil {
		_ = conn.Close(ctx) // cerrarla también suelta el candado
	}
}
