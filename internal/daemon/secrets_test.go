package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/leobsst/frankenmanager/internal/core/events"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/vault/vaulttest"
)

// The secrets of the dashboard: a value of a clone is its own, revealed
// without falling back on the one of its source, and a clone that does not
// exist is refused before anything is queued.
func TestSecretsAPI(t *testing.T) {
	vaulttest.Use(t)
	s := statusServer(t, fakeDocker{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Queue.Run(ctx)

	ws, err := s.Backend(events.NewLog(nil))
	if err != nil {
		t.Fatal(err)
	}
	err = ws.Store.SaveClone(store.Clone{Host: "blog-x.test", Source: "blog.test", Path: t.TempDir(), Branch: "x"})
	_ = ws.Close()
	if err != nil {
		t.Fatal(err)
	}

	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
	operate := func(path, body string) {
		t.Helper()
		w := call(http.MethodPost, path, body)
		if w.Code != http.StatusAccepted {
			t.Fatalf("%s %s = %d (%s)", path, body, w.Code, w.Body)
		}
		var op Operation
		if err := json.Unmarshal(w.Body.Bytes(), &op); err != nil {
			t.Fatal(err)
		}
		if done := waitFor(t, s.Queue, op.ID); done.Status != Succeeded {
			t.Fatalf("%s %s: %s", path, body, done.Error)
		}
	}
	reveal := func(body string) (int, string) {
		t.Helper()
		w := call(http.MethodPost, "/api/v1/secrets/reveal", body)
		var got struct{ Value string }
		_ = json.Unmarshal(w.Body.Bytes(), &got)
		return w.Code, got.Value
	}

	operate("/api/v1/secrets", `{"project":"blog","name":"APP_KEY","value":"of-the-project"}`)
	operate("/api/v1/secrets", `{"project":"blog","name":"APP_KEY","value":"of-the-clone","clone":"blog-x.test"}`)
	for body, want := range map[string]int{
		`{"project":"blog","name":"APP_KEY","value":"v","clone":"nope.test"}`: http.StatusBadRequest,
		`{"project":"blog","name":"APP-KEY","value":"v"}`:                     http.StatusBadRequest,
		`{"project":"blog","name":"APP_KEY","value":""}`:                      http.StatusBadRequest,
	} {
		if w := call(http.MethodPost, "/api/v1/secrets", body); w.Code != want {
			t.Errorf("%s = %d, want %d (%s)", body, w.Code, want, w.Body)
		}
	}

	w := call(http.MethodGet, "/api/v1/secrets", "")
	var list SecretList
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Secrets) != 2 || list.Secrets[0].Clone != "" || list.Secrets[1].Clone != "blog-x.test" ||
		strings.Join(list.Projects, ",") != "shared,blog" || len(list.Clones) != 1 || strings.Contains(w.Body.String(), "of-the-") {
		t.Fatalf("list = %s", w.Body)
	}

	if code, v := reveal(`{"project":"blog","name":"APP_KEY"}`); code != http.StatusOK || v != "of-the-project" {
		t.Errorf("project value = %d %q", code, v)
	}
	if code, v := reveal(`{"project":"blog","name":"APP_KEY","clone":"blog-x.test"}`); code != http.StatusOK || v != "of-the-clone" {
		t.Errorf("clone value = %d %q", code, v)
	}

	operate("/api/v1/secrets/delete", `{"project":"blog","names":["APP_KEY"],"clone":"blog-x.test"}`)
	if code, v := reveal(`{"project":"blog","name":"APP_KEY","clone":"blog-x.test"}`); code != http.StatusNotFound {
		t.Errorf("deleted clone value = %d %q, want 404", code, v)
	}
	if code, v := reveal(`{"project":"blog","name":"APP_KEY"}`); code != http.StatusOK || v != "of-the-project" {
		t.Errorf("project value after the clone's deletion = %d %q", code, v)
	}
}
