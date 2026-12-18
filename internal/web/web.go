// Package web phục vụ giao diện HTML/CSS/JS, được nhúng thẳng vào file thực thi.
package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static
var files embed.FS

// Module phục vụ các file tĩnh tại "/" (index.html, host.html, play.html...).
type Module struct{}

// Register gắn file server vào mux. "GET /" khớp mọi đường dẫn chưa có route
// nào cụ thể hơn, nên không đè lên /api/... hay /ws/...
func (Module) Register(mux *http.ServeMux) {
	static, err := fs.Sub(files, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServerFS(static))
}
