package handler

import (
	"net/http"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/sponsor"
)

// SponsorHandler es el botón de patrocinio (internal/sponsor). Nadie lo
// desbloquea desde la web: solo por consola, con el token del autor.
type SponsorHandler struct {
	Queries *db.Queries
}

// Status es GET /api/sponsor: público, porque también lo muestra el login.
func (h *SponsorHandler) Status(w http.ResponseWriter, r *http.Request) {
	st, err := sponsor.GetStatus(r.Context(), h.Queries)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el estado del patrocinio")
		return
	}
	writeData(w, http.StatusOK, st)
}

// Instance es GET /api/sponsor/instance: la identidad de esta instalación, la
// que el autor firma. Solo para el super admin, como el LDAP.
func (h *SponsorHandler) Instance(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me, _ := middleware.UserFromContext(ctx)
	if u, err := h.Queries.GetUserByID(ctx, me.ID); err != nil || !CanManageLDAP(ctx, h.Queries, u) {
		problemdetails.Write(w, r, http.StatusForbidden, "super-admin-required", "la identidad de la instalación solo la ve un super admin")
		return
	}
	s, err := h.Queries.GetSponsor(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la identidad de la instalación")
		return
	}
	writeData(w, http.StatusOK, map[string]any{"instanceId": s.InstanceID, "unlocked": s.UnlockedAt.Valid})
}
