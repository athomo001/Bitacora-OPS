package middleware

import (
	"net/http"
	"time"
)

// longRequestTimeout es el plazo de las operaciones largas (respaldos, cargas
// y exportaciones): el del servidor (10 s de lectura, 15 s de escritura) las
// cortaba a la mitad.
const longRequestTimeout = 30 * time.Minute

// LongRunning amplía el plazo de una ruta. Va siempre DENTRO del control de
// sesión y rol, para que un anónimo no pueda retener conexiones.
func LongRunning(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		deadline := time.Now().Add(longRequestTimeout)
		// También el de lectura: al vencer, net/http cancela el contexto de la
		// solicitud aunque el cuerpo ya se haya leído.
		_ = rc.SetReadDeadline(deadline)
		_ = rc.SetWriteDeadline(deadline)
		next(w, r)
	}
}
