package daemon

import (
	"context"
	"net/http"
	"strconv"

	"github.com/leobsst/frankenmanager/internal/core/cron"
	"github.com/leobsst/frankenmanager/internal/core/events"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// --- Scheduled tasks ---------------------------------------------------------

// listCron lists the tasks with their next occurrence and latest run.
func (s *Server) listCron(w http.ResponseWriter, _ *http.Request) {
	s.read(w, func(ws *Workspace) (any, error) { return ws.Cron.List() })
}

// previewCron returns the next occurrences of ?schedule=, 400 when invalid.
func (s *Server) previewCron(w http.ResponseWriter, r *http.Request) {
	p, err := cron.Next(r.URL.Query().Get("schedule"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// submitCron queues an operation on the tasks. The dashboards learn of it
// with the "cron" event.
func (s *Server) submitCron(w http.ResponseWriter, r *http.Request, kind string, fn func(svc *cron.Service) (any, error)) {
	s.submit(w, r, kind, func(_ context.Context, ws *Workspace) (any, error) {
		res, err := fn(ws.Cron)
		if err == nil {
			s.Bus.Publish("cron", map[string]string{"kind": kind})
		}
		return res, err
	})
}

func (s *Server) createCronTask(w http.ResponseWriter, r *http.Request) {
	var req cron.Input
	if !readJSON(w, r, &req) {
		return
	}
	s.submitCron(w, r, "cron.create", func(svc *cron.Service) (any, error) { return svc.Add(req) })
}

func (s *Server) updateCronTask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req cron.Input
	if !readJSON(w, r, &req) {
		return
	}
	s.submitCron(w, r, "cron.update", func(svc *cron.Service) (any, error) { return svc.Update(id, req) })
}

// enableCronTask turns a task on or off.
func (s *Server) enableCronTask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.submitCron(w, r, "cron.enabled", func(svc *cron.Service) (any, error) {
		return map[string]bool{"enabled": req.Enabled}, svc.SetEnabled(id, req.Enabled)
	})
}

// deleteCronTasks stops and deletes tasks, with their history and logs.
func (s *Server) deleteCronTasks(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, i18n.Tf("Missing field '%s'.", "ids"))
		return
	}
	s.submitCron(w, r, "cron.delete", func(svc *cron.Service) (any, error) {
		n, err := svc.Remove(req.IDs)
		return map[string]int{"deleted": n}, err
	})
}

// runCronTask starts a task now: the operation ends once it started, the
// "cron" event tells when the run does.
func (s *Server) runCronTask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s.submitCron(w, r, "cron.run", func(svc *cron.Service) (any, error) { return svc.Run(id) })
}

// stopCronTask stops the run in progress of a task.
func (s *Server) stopCronTask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s.submitCron(w, r, "cron.stop", func(svc *cron.Service) (any, error) { return nil, svc.Stop(id) })
}

// listCronRuns lists the last runs of a task, without their output.
func (s *Server) listCronRuns(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	s.read(w, func(ws *Workspace) (any, error) { return ws.Cron.Runs(id) })
}

// cronRun returns a run with its output.
func (s *Server) cronRun(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	runID, ok := pathID(w, r, "run")
	if !ok {
		return
	}
	ws, err := s.Backend(events.NewLog(nil))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = ws.Close() }()
	run, found, err := ws.Store.CronRun(id, runID)
	switch {
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
	case !found:
		writeError(w, http.StatusNotFound, i18n.Tf("Run %s does not exist.", strconv.FormatInt(runID, 10)))
	default:
		writeJSON(w, http.StatusOK, run)
	}
}
