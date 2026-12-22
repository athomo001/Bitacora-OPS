package handler

import (
	"net/http"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/scheduler"
)

// TasksStatus es GET /api/config/tasks: lo último que se sabe de cada tarea
// automática (pantalla «Tareas automáticas», E-05). Solo admin.
func TasksStatus(w http.ResponseWriter, _ *http.Request) {
	writeData(w, http.StatusOK, scheduler.Snapshot())
}
