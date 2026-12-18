// Package adminauth bảo vệ các API quản trị (thêm/sửa/xoá bộ câu hỏi, xem đáp án)
// bằng một mật khẩu chung: biến môi trường ADMIN_TOKEN.
//
// Client gửi kèm header:  Authorization: Bearer <ADMIN_TOKEN>
package adminauth

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"

	"goapp/internal/httpx"
)

// Guard kiểm tra quyền quản trị.
type Guard struct {
	hash [32]byte // lưu mã băm của token, không lưu token gốc
	mode mode
}

type mode int

const (
	modeToken    mode = iota // có ADMIN_TOKEN: bắt buộc gửi đúng token
	modeOpen                 // không có token, đang dev: ai cũng dùng được cho tiện
	modeDisabled             // không có token, production: tắt hẳn API quản trị
)

// New tạo Guard. token rỗng thì: khi dev (allowOpen = true) mọi request đều được qua,
// khi production thì API quản trị bị tắt, để không bao giờ vô tình mở cho cả Internet.
func New(token string, allowOpen bool) *Guard {
	switch {
	case token != "":
		return &Guard{hash: sha256.Sum256([]byte(token)), mode: modeToken}
	case allowOpen:
		return &Guard{mode: modeOpen}
	default:
		return &Guard{mode: modeDisabled}
	}
}

// Wrap bọc handler: chỉ cho chạy khi request có quyền quản trị.
func (g *Guard) Wrap(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch g.mode {
		case modeOpen:
			next(w, r)
		case modeDisabled:
			httpx.WriteError(w, http.StatusForbidden, "admin API is disabled: set ADMIN_TOKEN to enable it")
		default:
			if !g.valid(r) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="admin"`)
				httpx.WriteError(w, http.StatusUnauthorized, "admin token required")
				return
			}
			next(w, r)
		}
	}
}

func (g *Guard) valid(r *http.Request) bool {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		return false
	}
	// So sánh mã băm bằng ConstantTimeCompare: thời gian so sánh luôn như nhau dù sai ở
	// ký tự nào, nên kẻ tấn công không đoán dần được token qua việc đo thời gian phản hồi.
	// Băm trước còn giấu luôn cả độ dài của token.
	sum := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(sum[:], g.hash[:]) == 1
}
