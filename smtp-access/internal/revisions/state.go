package revisions

import (
	"log/slog"
	"maps"
	"net/http"
	"slices"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/problem"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// State is the model RevisionState of contracts/published-revisions.tsp.
type State struct {
	Current Number            `json:"current,omitempty"`
	Refused []RefusedRevision `json:"refused"`
	Removed []Number          `json:"removed"`
}

// RefusedRevision names a revision that this server does not use.
type RefusedRevision struct {
	Revision Number `json:"revision"`
	Reason   Reason `json:"reason"`
}

// State gives everything from one moment.
func (r *Revisions) State() State {
	r.mutex.RLock()
	defer r.mutex.RUnlock()
	state := State{Current: r.active, Refused: []RefusedRevision{}, Removed: []Number{}}
	for _, number := range slices.Sorted(maps.Keys(r.refused)) {
		state.Refused = append(state.Refused, RefusedRevision{number, r.refused[number]})
	}
	for number := range r.marked {
		// While one of them is in use or on the disk, a restart could bring back the values of any of them.
		if number == r.active || r.files[number] {
			state.Removed = []Number{}
			return state
		}
		state.Removed = append(state.Removed, number)
	}
	slices.Sort(state.Removed)
	return state
}

// Handler answers config-worker.
func (r *Revisions) Handler(logger *slog.Logger) (http.Handler, error) {
	if err := assert.Present("logger", logger); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /revisionState", func(w http.ResponseWriter, request *http.Request) {
		problem.WriteJSON(logger, w, request, http.StatusOK, r.State())
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, request *http.Request) {
		problem.Write(logger, w, request, problem.NotFound)
	})
	return mux, nil
}
