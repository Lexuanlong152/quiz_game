// Package httpx chứa các helper HTTP dùng chung: đọc/ghi JSON và lỗi.
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const maxBodyBytes = 1 << 20 // 1 MiB

// Error là lỗi kèm HTTP status, trả nguyên văn cho client.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// WriteJSON ghi v dưới dạng JSON với status cho trước.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError ghi lỗi dạng {"error": "..."}.
func WriteError(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, map[string]string{"error": msg})
}

// DecodeJSON đọc body request vào dst: giới hạn kích thước,
// từ chối field lạ và dữ liệu thừa sau object JSON.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		switch {
		case errors.As(err, &maxErr):
			return &Error{Status: http.StatusRequestEntityTooLarge, Message: "request body too large"}
		case errors.Is(err, io.EOF):
			return &Error{Status: http.StatusBadRequest, Message: "request body is empty"}
		default:
			return &Error{Status: http.StatusBadRequest, Message: fmt.Sprintf("invalid JSON: %v", err)}
		}
	}
	if dec.More() {
		return &Error{Status: http.StatusBadRequest, Message: "request body must contain a single JSON object"}
	}
	return nil
}
