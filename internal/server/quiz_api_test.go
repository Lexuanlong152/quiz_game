package server_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"goapp/internal/adminauth"
	"goapp/internal/quiz"
	"goapp/internal/server"
	"goapp/internal/storage/postgres"
	"goapp/internal/storage/postgres/pgtest"
)

const testAdminToken = "test-admin-token-0123456789"

// newQuizServer chạy API quiz có bật ADMIN_TOKEN. Client của server (srv.Client(),
// được hàm do() dùng) tự gửi kèm token, như một người quản trị.
func newQuizServer(t *testing.T) *httptest.Server {
	t.Helper()
	db := pgtest.New(t)
	log := slog.New(slog.DiscardHandler)
	h := quiz.NewHandler(quiz.NewService(postgres.NewQuizRepository(db)), adminauth.New(testAdminToken, false), log)
	srv := httptest.NewServer(server.Routes(log, db, h))
	t.Cleanup(srv.Close)
	srv.Client().Transport = withToken{base: srv.Client().Transport, token: testAdminToken}
	return srv
}

// withToken là http.RoundTripper gắn header Authorization vào mọi request.
type withToken struct {
	base  http.RoundTripper
	token string
}

func (t withToken) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context()) // RoundTripper không được sửa request gốc
	r.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(r)
}

// Người không có token: chỉ xem được danh sách bộ câu hỏi, không xem được đáp án, không sửa được gì.
func TestQuizAPIRequiresAdmin(t *testing.T) {
	srv := newQuizServer(t)
	_, body := do(t, srv, http.MethodPost, "/api/v1/quiz-sets", `{"title":"Bí mật"}`)
	var set quiz.Set
	mustJSON(t, body, &set)
	setPath := "/api/v1/quiz-sets/" + strconv.FormatInt(set.ID, 10)

	anonymous := http.DefaultClient
	tests := []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/api/v1/quiz-sets", http.StatusOK},
		{http.MethodGet, setPath, http.StatusUnauthorized},
		{http.MethodGet, setPath + "/questions", http.StatusUnauthorized},
		{http.MethodGet, "/api/v1/questions/1", http.StatusUnauthorized},
		{http.MethodPost, "/api/v1/quiz-sets", http.StatusUnauthorized},
		{http.MethodPatch, setPath, http.StatusUnauthorized},
		{http.MethodDelete, setPath, http.StatusUnauthorized},
		{http.MethodPost, setPath + "/questions", http.StatusUnauthorized},
		{http.MethodPatch, "/api/v1/questions/1", http.StatusUnauthorized},
		{http.MethodDelete, "/api/v1/questions/1", http.StatusUnauthorized},
	}
	for _, tt := range tests {
		req, _ := http.NewRequestWithContext(t.Context(), tt.method, srv.URL+tt.path, strings.NewReader(`{}`))
		res, err := anonymous.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tt.want {
			t.Errorf("%s %s: status = %d, want %d", tt.method, tt.path, res.StatusCode, tt.want)
		}
	}
}

func TestQuizAPI(t *testing.T) {
	srv := newQuizServer(t)

	res, _ := do(t, srv, http.MethodGet, "/healthz", "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("healthz with db: status = %d", res.StatusCode)
	}

	// Tạo bộ câu hỏi
	res, body := do(t, srv, http.MethodPost, "/api/v1/quiz-sets", `{"title":"Địa lý","description":"VN"}`)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create set: %d %s", res.StatusCode, body)
	}
	var set quiz.Set
	mustJSON(t, body, &set)
	setPath := "/api/v1/quiz-sets/" + strconv.FormatInt(set.ID, 10)

	// Thêm câu hỏi
	res, body = do(t, srv, http.MethodPost, setPath+"/questions",
		`{"text":"Thủ đô?","choices":["Hà Nội","Huế"],"answer":0}`)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create question: %d %s", res.StatusCode, body)
	}
	var q quiz.Question
	mustJSON(t, body, &q)
	if q.TimeLimit != 15 || q.Position != 1 {
		t.Errorf("defaults not applied: %+v", q)
	}
	qPath := "/api/v1/questions/" + strconv.FormatInt(q.ID, 10)

	// Xem bộ câu hỏi kèm câu hỏi
	res, body = do(t, srv, http.MethodGet, setPath, "")
	var full quiz.Set
	mustJSON(t, body, &full)
	if res.StatusCode != http.StatusOK || len(full.Questions) != 1 || full.QuestionCount != 1 {
		t.Fatalf("get set: %d %s", res.StatusCode, body)
	}

	// Sửa: chỉ còn 2 đáp án nhưng answer = 3 -> 422 kèm tên field
	res, body = do(t, srv, http.MethodPatch, qPath, `{"answer":3}`)
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), `"field":"answer"`) {
		t.Errorf("patch invalid answer: %d %s", res.StatusCode, body)
	}

	// Sửa hợp lệ
	res, body = do(t, srv, http.MethodPatch, qPath, `{"choices":["Huế","Hà Nội","Đà Nẵng"],"answer":1}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("patch question: %d %s", res.StatusCode, body)
	}

	// Xoá bộ câu hỏi -> câu hỏi cũng mất
	if res, _ = do(t, srv, http.MethodDelete, setPath, ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete set: %d", res.StatusCode)
	}
	if res, _ = do(t, srv, http.MethodGet, qPath, ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("question after set delete: %d", res.StatusCode)
	}
}

func TestQuizAPIErrors(t *testing.T) {
	srv := newQuizServer(t)
	_, body := do(t, srv, http.MethodPost, "/api/v1/quiz-sets", `{"title":"X"}`)
	var set quiz.Set
	mustJSON(t, body, &set)
	qURL := "/api/v1/quiz-sets/" + strconv.FormatInt(set.ID, 10) + "/questions"

	tests := []struct {
		name, method, path, body string
		want                     int
	}{
		{"empty title", http.MethodPost, "/api/v1/quiz-sets", `{"title":" "}`, http.StatusUnprocessableEntity},
		{"set not found", http.MethodGet, "/api/v1/quiz-sets/999999", "", http.StatusNotFound},
		{"id not a number", http.MethodGet, "/api/v1/quiz-sets/abc", "", http.StatusNotFound},
		{"questions of missing set", http.MethodGet, "/api/v1/quiz-sets/999999/questions", "", http.StatusNotFound},
		{"question to missing set", http.MethodPost, "/api/v1/quiz-sets/999999/questions", `{"text":"?","choices":["a","b"],"answer":0}`, http.StatusNotFound},
		{"missing answer", http.MethodPost, qURL, `{"text":"?","choices":["a","b"]}`, http.StatusUnprocessableEntity},
		{"one choice", http.MethodPost, qURL, `{"text":"?","choices":["a"],"answer":0}`, http.StatusUnprocessableEntity},
		{"unknown field", http.MethodPost, qURL, `{"text":"?","choices":["a","b"],"answer":0,"x":1}`, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, body := do(t, srv, tt.method, tt.path, tt.body)
			if res.StatusCode != tt.want {
				t.Errorf("status = %d, want %d, body = %s", res.StatusCode, tt.want, body)
			}
		})
	}
}

func mustJSON(t *testing.T, b []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
}
