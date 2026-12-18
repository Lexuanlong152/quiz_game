package adminauth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuard(t *testing.T) {
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }

	tests := []struct {
		name      string
		token     string
		allowOpen bool
		header    string
		want      int
	}{
		{"correct token", "s3cret-token-123456", false, "Bearer s3cret-token-123456", http.StatusTeapot},
		{"wrong token", "s3cret-token-123456", false, "Bearer nope", http.StatusUnauthorized},
		{"token prefix only", "s3cret-token-123456", false, "Bearer s3cret", http.StatusUnauthorized},
		{"missing header", "s3cret-token-123456", false, "", http.StatusUnauthorized},
		{"wrong scheme", "s3cret-token-123456", false, "Basic s3cret-token-123456", http.StatusUnauthorized},
		{"empty bearer", "s3cret-token-123456", false, "Bearer ", http.StatusUnauthorized},
		{"token required even in dev", "s3cret-token-123456", true, "", http.StatusUnauthorized},
		{"dev without token is open", "", true, "", http.StatusTeapot},
		{"production without token is disabled", "", false, "Bearer anything", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := New(tt.token, tt.allowOpen).Wrap(ok)
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.header != "" {
				r.Header.Set("Authorization", tt.header)
			}
			w := httptest.NewRecorder()
			h(w, r)
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d", w.Code, tt.want)
			}
		})
	}
}
