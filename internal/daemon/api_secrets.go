package daemon

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/events"
	"github.com/leobsst/frankenmanager/internal/core/secrets"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// --- Secrets of the projects -------------------------------------------------

// SecretInfo is a secret without its value.
type SecretInfo struct {
	Project string `json:"project"`
	Name    string `json:"name"`
	// Clone is the host of the clone it is only for, "" when it is for the
	// project and its clones
	Clone   string    `json:"clone,omitempty"`
	Updated time.Time `json:"updated"`
}

// SecretClone is a clone a secret can be kept for.
type SecretClone struct {
	Host   string `json:"host"`
	Source string `json:"source"`
	Branch string `json:"branch"`
}

// SecretList is what the dashboard shows of the secrets.
type SecretList struct {
	Secrets []SecretInfo `json:"secrets"`
	// Projects are those that have secrets, and the shared one
	Projects []string      `json:"projects"`
	Clones   []SecretClone `json:"clones"`
}

// listSecrets lists the secrets of every project, without their values.
func (s *Server) listSecrets(w http.ResponseWriter, _ *http.Request) {
	s.read(w, func(ws *Workspace) (any, error) {
		list, err := ws.Store.Secrets()
		if err != nil {
			return nil, err
		}
		clones, err := ws.Store.Clones()
		if err != nil {
			return nil, err
		}
		out := SecretList{Secrets: []SecretInfo{}, Projects: []string{secrets.Shared}, Clones: []SecretClone{}}
		for _, v := range list {
			project, clone := secrets.Owner(v)
			out.Secrets = append(out.Secrets, SecretInfo{Project: project, Name: v.Name, Clone: clone, Updated: v.Updated})
			if !slices.Contains(out.Projects, project) {
				out.Projects = append(out.Projects, project)
			}
		}
		for _, c := range clones {
			out.Clones = append(out.Clones, SecretClone{Host: c.Host, Source: c.Source, Branch: c.Branch})
		}
		return out, nil
	})
}

// secretTarget names a secret, or several of one project, kept for all or
// for a clone only.
type secretTarget struct {
	Project string `json:"project"`
	Clone   string `json:"clone"`
}

// service returns the secrets of st as seen from the clone of t, answering
// 400 when it is not one.
func (t secretTarget) service(w http.ResponseWriter, st *store.Store) (*secrets.Service, bool) {
	svc := secrets.Of(st)
	if t.Clone == "" {
		return svc, true
	}
	clones, err := st.Clones()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	if !slices.ContainsFunc(clones, func(c store.Clone) bool { return c.Host == t.Clone }) {
		writeError(w, http.StatusBadRequest, i18n.Tf("'%s' is not a clone: see 'frankenmanager clone list'.", t.Clone))
		return nil, false
	}
	svc.Clone = t.Clone
	return svc, true
}

// submitSecrets checks the clone of t, then queues fn as the operation kind. The dashboards learn of it with the "secrets" event.
func (s *Server) submitSecrets(w http.ResponseWriter, r *http.Request, kind string, t secretTarget,
	fn func(svc *secrets.Service) (any, error)) {
	ws, err := s.Backend(events.NewLog(nil))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, ok := t.service(w, ws.Store)
	_ = ws.Close()
	if !ok {
		return
	}
	s.submit(w, r, kind, func(_ context.Context, ws *Workspace) (any, error) {
		svc := secrets.Of(ws.Store)
		svc.Clone = t.Clone
		res, err := fn(svc)
		if err == nil {
			s.Bus.Publish("secrets", map[string]string{"kind": kind, "project": t.Project})
		}
		return res, err
	})
}

// setSecret stores a secret, replacing its value.
func (s *Server) setSecret(w http.ResponseWriter, r *http.Request) {
	var req struct {
		secretTarget
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	ref := secrets.Ref{Project: req.Project, Name: req.Name}
	if err := ref.Check(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Value == "" {
		writeError(w, http.StatusBadRequest, i18n.T("The value is empty: nothing is stored."))
		return
	}
	s.submitSecrets(w, r, "secrets.set", req.secretTarget, func(svc *secrets.Service) (any, error) {
		return SecretInfo{Project: ref.Project, Name: ref.Name, Clone: req.Clone, Updated: time.Now()},
			svc.Set(map[secrets.Ref]string{ref: req.Value}, req.Clone != "")
	})
}

// revealSecret answers the value of a secret: a POST, so that the remote
// access asks for the password again.
func (s *Server) revealSecret(w http.ResponseWriter, r *http.Request) {
	var req struct {
		secretTarget
		Name string `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	ref := secrets.Ref{Project: req.Project, Name: req.Name}
	if err := ref.Check(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ws, err := s.Backend(events.NewLog(nil))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = ws.Close() }()
	svc, ok := req.service(w, ws.Store)
	if !ok {
		return
	}
	value, found, err := svc.Stored(ref, req.Clone != "")
	switch {
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
	case !found:
		writeError(w, http.StatusNotFound, i18n.Tf("There is no secret %s: see 'frankenmanager secrets list'.", ref))
	default:
		writeJSON(w, http.StatusOK, map[string]string{"value": value})
	}
}

// deleteSecrets deletes secrets of a project, all or none.
func (s *Server) deleteSecrets(w http.ResponseWriter, r *http.Request) {
	var req struct {
		secretTarget
		Names []string `json:"names"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.Names) == 0 {
		writeError(w, http.StatusBadRequest, i18n.Tf("Missing field '%s'.", "names"))
		return
	}
	if err := secrets.CheckProject(req.Project); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.submitSecrets(w, r, "secrets.delete", req.secretTarget, func(svc *secrets.Service) (any, error) {
		return map[string]int{"deleted": len(req.Names)}, svc.Remove(req.Project, req.Names, req.Clone != "")
	})
}
