// Package web sirve el build de Angular embebido en el binario Go
// (spec/07-backend-arquitectura-go.md sección 1, Fase 3 del roadmap:
// "//go:embed sirviendo el build de Angular desde el binario Go").
//
// dist/browser/ se puebla con el output real de `ng build` (frontend-v2/dist/
// frontend-v2/browser/*) — ver scripts/sync-frontend.sh (desarrollo local) y
// Dockerfile (build de imagen). El placeholder mínimo que trae el repo por
// defecto existe solo para que `go build` nunca falle en un clon fresco antes
// de correr uno de esos dos mecanismos (Go exige que el path de //go:embed
// exista de verdad, con al menos un archivo, al compilar).
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"regexp"
	"strings"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
)

//go:embed all:dist/browser
var distFS embed.FS

// hashedFile: lo que Angular publica con el hash de su contenido en el nombre
// (main-ABCD1234.js); si cambia, cambia el nombre.
var hashedFile = regexp.MustCompile(`-[A-Z0-9]{8}\.\w+$`)

// Handler sirve el SPA de Angular: archivos estáticos reales tal cual, y
// fallback a index.html para cualquier ruta que no matchee un archivo (rutas
// del router de Angular, ej. /entries, /shifts) — el router de Angular las
// resuelve en el cliente, no el servidor.
func Handler() (http.Handler, error) {
	browserFS, err := fs.Sub(distFS, "dist/browser")
	if err != nil {
		return nil, err
	}
	fileServer := http.FileServer(http.FS(browserFS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			// Ruta de API que no existe: la página con un 200 la hacía pasar por buena.
			problemdetails.Write(w, r, http.StatusNotFound, "not-found", "esta ruta de la API no existe")
			return
		}
		cache := "no-cache" // index.html: siempre la versión nueva
		if _, err := fs.Stat(browserFS, trimLeadingSlash(r.URL.Path)); err != nil {
			// No es un archivo real del bundle (JS/CSS/fuente/favicon) — es
			// una ruta de Angular Router, se sirve index.html y el router
			// del lado del cliente decide qué mostrar.
			r.URL.Path = "/"
		} else if hashedFile.MatchString(r.URL.Path) {
			cache = "public, max-age=31536000, immutable"
		} else if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			cache = "public, max-age=3600"
		}
		w.Header().Set("Cache-Control", cache)
		fileServer.ServeHTTP(w, r)
	}), nil
}

func trimLeadingSlash(path string) string {
	if len(path) > 0 && path[0] == '/' {
		return path[1:]
	}
	return path
}
