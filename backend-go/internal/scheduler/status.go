package scheduler

import (
	"sort"
	"sync"
	"time"
)

// Status es lo último que se sabe de una tarea programada (pantalla «Tareas
// automáticas», E-05). Vive en memoria: cada tarea corre apenas arranca la
// app, así que tras un reinicio se rellena sola en unos minutos.
type Status struct {
	Name            string     `json:"name"`
	IntervalSeconds int64      `json:"intervalSeconds"`
	Runs            int64      `json:"runs"`
	Failures        int64      `json:"failures"`
	LastRunAt       *time.Time `json:"lastRunAt"`
	LastOKAt        *time.Time `json:"lastOkAt"`
	LastDurationMs  int64      `json:"lastDurationMs"`
	// LastError va vacío si la última corrida salió bien.
	LastError string `json:"lastError,omitempty"`
}

var registry = struct {
	sync.Mutex
	tasks map[string]*Status
	// onFailure avisa de un error nuevo (el mismo error repetido no vuelve a avisar).
	onFailure func(name, message string)
}{tasks: map[string]*Status{}}

// OnFailure fija quién se entera cuando una tarea empieza a fallar.
func OnFailure(f func(name, message string)) {
	registry.Lock()
	registry.onFailure = f
	registry.Unlock()
}

// Snapshot devuelve el estado de todas las tareas, ordenadas por nombre.
func Snapshot() []Status {
	registry.Lock()
	defer registry.Unlock()
	out := make([]Status, 0, len(registry.tasks))
	for _, s := range registry.tasks {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func register(name string, interval time.Duration) {
	registry.Lock()
	defer registry.Unlock()
	if _, ok := registry.tasks[name]; !ok {
		registry.tasks[name] = &Status{Name: name}
	}
	registry.tasks[name].IntervalSeconds = int64(interval / time.Second)
}

// record anota una corrida; si el error es nuevo, avisa a quien se suscribió con OnFailure.
func record(name string, started time.Time, took time.Duration, err error, isNew bool) {
	registry.Lock()
	s := registry.tasks[name]
	if s == nil {
		registry.Unlock()
		return
	}
	s.Runs++
	s.LastRunAt = &started
	s.LastDurationMs = took.Milliseconds()
	hook := registry.onFailure
	var msg string
	if err == nil {
		s.LastOKAt = &started
		s.LastError = ""
	} else {
		s.Failures++
		msg = err.Error()
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		s.LastError = msg
	}
	registry.Unlock()
	if err != nil && isNew && hook != nil {
		hook(name, msg)
	}
}
