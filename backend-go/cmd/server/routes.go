package main

import (
	"net/http"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/complements"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/web"
)

// handler registra todas las rutas, agrupadas por tema en los routes_*.go.
func (a *app) handler() (http.Handler, error) {
	mux := http.NewServeMux()
	a.usersRoutes(mux)
	a.systemRoutes(mux)
	a.clientsRoutes(mux)
	a.operationRoutes(mux)
	a.ticketsRoutes(mux)
	a.integrationsRoutes(mux)

	// SPA de Angular embebida (Fase 3): recibe todo lo que no es de la API.
	spaHandler, err := web.Handler()
	if err != nil {
		return nil, err
	}
	mux.Handle("/", spaHandler)

	// Metadata (request ID/IP/UA) envuelve absolutamente todo — incluso
	// rutas públicas, para que hasta un login fallido quede auditado con
	// contexto completo.
	return middleware.SecurityHeaders(a.publicBaseURL, complements.Origin(a.complementsPublicURL))(middleware.Metadata(mux)), nil
}
