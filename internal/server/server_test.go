package server_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"goapp/internal/server"
	"goapp/internal/storage/memory"
	"goapp/internal/task"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	h := task.NewHandler(task.NewService(memory.NewTaskRepository()), log)
	srv := httptest.NewServer(server.Routes(log, nil, h))
	t.Cleanup(srv.Close)
	return srv
}

func do(t *testing.T, srv *httptest.Server, method, path, body string) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, b
}

func TestHealthz(t *testing.T) {
	srv := newTestServer(t)
	res, body := do(t, srv, http.MethodGet, "/healthz", "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
	if !strings.Contains(string(body), `"ok"`) {
		t.Errorf("body = %s", body)
	}
	if res.Header.Get("X-Request-ID") == "" {
		t.Error("missing X-Request-ID header")
	}
}

func TestTaskCRUD(t *testing.T) {
	srv := newTestServer(t)

	// Create
	res, body := do(t, srv, http.MethodPost, "/api/v1/tasks", `{"title":"Học Go"}`)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create: status = %d, body = %s", res.StatusCode, body)
	}
	var created task.Task
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.Title != "Học Go" || created.ID == "" {
		t.Fatalf("create: unexpected task %+v", created)
	}
	if loc := res.Header.Get("Location"); loc != "/api/v1/tasks/"+created.ID {
		t.Errorf("Location = %q", loc)
	}

	// Get
	res, _ = do(t, srv, http.MethodGet, "/api/v1/tasks/"+created.ID, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("get: status = %d", res.StatusCode)
	}

	// Update
	res, body = do(t, srv, http.MethodPatch, "/api/v1/tasks/"+created.ID, `{"done":true}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("update: status = %d, body = %s", res.StatusCode, body)
	}
	var updated task.Task
	if err := json.Unmarshal(body, &updated); err != nil {
		t.Fatal(err)
	}
	if !updated.Done || updated.Title != "Học Go" {
		t.Errorf("update: unexpected task %+v", updated)
	}

	// List
	res, body = do(t, srv, http.MethodGet, "/api/v1/tasks", "")
	var list []task.Task
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK || len(list) != 1 {
		t.Fatalf("list: status = %d, len = %d", res.StatusCode, len(list))
	}

	// Delete
	res, _ = do(t, srv, http.MethodDelete, "/api/v1/tasks/"+created.ID, "")
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: status = %d", res.StatusCode)
	}
	res, _ = do(t, srv, http.MethodGet, "/api/v1/tasks/"+created.ID, "")
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("get after delete: status = %d", res.StatusCode)
	}
}

func TestTaskErrors(t *testing.T) {
	srv := newTestServer(t)

	tests := []struct {
		name, method, path, body string
		want                     int
	}{
		{"empty body", http.MethodPost, "/api/v1/tasks", "", http.StatusBadRequest},
		{"malformed json", http.MethodPost, "/api/v1/tasks", `{"title":`, http.StatusBadRequest},
		{"unknown field", http.MethodPost, "/api/v1/tasks", `{"title":"x","foo":1}`, http.StatusBadRequest},
		{"two objects", http.MethodPost, "/api/v1/tasks", `{"title":"x"}{"title":"y"}`, http.StatusBadRequest},
		{"empty title", http.MethodPost, "/api/v1/tasks", `{"title":""}`, http.StatusUnprocessableEntity},
		{"too large", http.MethodPost, "/api/v1/tasks", `{"title":"` + strings.Repeat("a", 2<<20) + `"}`, http.StatusRequestEntityTooLarge},
		{"get missing", http.MethodGet, "/api/v1/tasks/nope", "", http.StatusNotFound},
		{"patch missing", http.MethodPatch, "/api/v1/tasks/nope", `{"done":true}`, http.StatusNotFound},
		{"delete missing", http.MethodDelete, "/api/v1/tasks/nope", "", http.StatusNotFound},
		{"wrong method", http.MethodPut, "/api/v1/tasks", "", http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, body := do(t, srv, tt.method, tt.path, tt.body)
			if res.StatusCode != tt.want {
				t.Errorf("status = %d, want %d, body = %.200s", res.StatusCode, tt.want, body)
			}
		})
	}
}

func TestRecover(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	h := server.Recover(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}
