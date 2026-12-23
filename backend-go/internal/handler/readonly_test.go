package handler

import (
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// El auditor ve lo mismo, pero las banderas «puedes…» que usan las pantallas
// salen apagadas aunque su grupo trabaje el área o la tarea sea suya.
func TestSoloLectura_SinBanderasDeAccion(t *testing.T) {
	area, me := uuid.New(), uuid.New()
	mine := pgtype.UUID{Bytes: me, Valid: true}
	for _, readOnly := range []bool{false, true} {
		scope := ticketScope{areas: map[uuid.UUID]bool{area: true}, work: map[uuid.UUID]bool{area: true}, readOnly: readOnly}
		if !scope.canView(ticketRef{area: area}) || scope.canWork(area) == readOnly {
			t.Errorf("ticket, solo lectura = %v: ver %v, trabajar %v", readOnly, scope.canView(ticketRef{area: area}), scope.canWork(area))
		}
		u := agendaUser{id: me, readOnly: readOnly}
		if u.canEditTask(db.ListAgendaTasksRow{CreatedBy: mine}) == readOnly {
			t.Errorf("editar tarea con solo lectura = %v", readOnly)
		}
		d := agendaView{u: u, ac: agendaCal{loc: time.UTC}}.occDTO(db.ListAgendaOccurrencesRow{UserID: mine, Status: "pending"}, db.ListAgendaTasksRow{CreatedBy: mine})
		if d.CanAct == readOnly || d.CanSkip == readOnly {
			t.Errorf("tarea con solo lectura = %v: %+v", readOnly, d)
		}
	}
}
