package daemon

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/leobsst/frankenmanager/internal/core/workers"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// --- Workers -----------------------------------------------------------------

// listWorkers lists the workers with their state, and the PHP domains.
func (s *Server) listWorkers(w http.ResponseWriter, r *http.Request) {
	s.read(w, func(ws *Workspace) (any, error) {
		svc, err := ws.Workers()
		if err != nil {
			return nil, err
		}
		return svc.List(r.Context())
	})
}

// submitWorkers queues an operation on the workers service.
func (s *Server) submitWorkers(w http.ResponseWriter, r *http.Request, kind string,
	fn func(ctx context.Context, svc *workers.Service) (any, error)) {
	s.submit(w, r, kind, func(ctx context.Context, ws *Workspace) (any, error) {
		svc, err := ws.Workers()
		if err != nil {
			return nil, err
		}
		return fn(ctx, svc)
	})
}

// pathID reads an id of the path, {name}, answering 400 when invalid.
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, i18n.Tf("Invalid value '%s' for %s.", r.PathValue(name), name))
		return 0, false
	}
	return id, true
}

func (s *Server) createWorker(w http.ResponseWriter, r *http.Request) {
	var req workers.Input
	if !readJSON(w, r, &req) {
		return
	}
	s.submitWorkers(w, r, "workers.create", func(ctx context.Context, svc *workers.Service) (any, error) {
		return svc.Add(ctx, req)
	})
}

func (s *Server) updateWorker(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req workers.Input
	if !readJSON(w, r, &req) {
		return
	}
	s.submitWorkers(w, r, "workers.update", func(ctx context.Context, svc *workers.Service) (any, error) {
		return svc.Update(ctx, id, req)
	})
}

// deleteWorkers stops and deletes workers, with their logs.
func (s *Server) deleteWorkers(w http.ResponseWriter, r *http.Request) {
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
	s.submitWorkers(w, r, "workers.delete", func(ctx context.Context, svc *workers.Service) (any, error) {
		n, err := svc.Remove(ctx, req.IDs)
		return map[string]int{"deleted": n}, err
	})
}

// workerAction starts, stops or restarts the processes of a worker.
func (s *Server) workerAction(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	action := r.PathValue("action")
	if !slices.Contains(workers.Actions, action) {
		writeError(w, http.StatusNotFound, i18n.Tf("Unknown action '%s'. Use %s.", action, strings.Join(workers.Actions, ", ")))
		return
	}
	s.submitWorkers(w, r, "workers."+action, func(ctx context.Context, svc *workers.Service) (any, error) {
		return nil, svc.Action(ctx, id, action)
	})
}
