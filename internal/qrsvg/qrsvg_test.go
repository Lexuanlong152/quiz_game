package qrsvg

import (
	"encoding/xml"
	"fmt"
	"strings"
	"testing"

	"rsc.io/qr"
)

// TestRenderMatchesCode vẽ lại SVG thành lưới ô rồi so với mã QR gốc, từng ô một.
func TestRenderMatchesCode(t *testing.T) {
	const text = "http://192.168.1.10:8080/play.html?code=1234"
	svg, err := Render(text)
	if err != nil {
		t.Fatal(err)
	}

	var doc struct {
		ViewBox string `xml:"viewBox,attr"`
		Path    struct {
			D string `xml:"d,attr"`
		} `xml:"path"`
	}
	if err := xml.Unmarshal(svg, &doc); err != nil {
		t.Fatalf("SVG không phải XML hợp lệ: %v", err)
	}

	code, _ := qr.Encode(text, qr.M)
	n := code.Size + 2*quiet
	if want := fmt.Sprintf("0 0 %d %d", n, n); doc.ViewBox != want {
		t.Fatalf("viewBox = %q, want %q", doc.ViewBox, want)
	}

	grid := make([][]bool, n)
	for i := range grid {
		grid[i] = make([]bool, n)
	}
	for _, part := range strings.Split(doc.Path.D, "z") {
		if part == "" {
			continue
		}
		var x, y, w, w2 int
		if _, err := fmt.Sscanf(part, "M%d %dh%dv1h-%d", &x, &y, &w, &w2); err != nil || w != w2 {
			t.Fatalf("lệnh vẽ lạ %q: %v", part, err)
		}
		for i := range w {
			if grid[y][x+i] {
				t.Fatalf("ô (%d,%d) bị vẽ hai lần", x+i, y)
			}
			grid[y][x+i] = true
		}
	}

	for y := range n {
		for x := range n {
			inCode := x >= quiet && y >= quiet && x < quiet+code.Size && y < quiet+code.Size
			want := inCode && code.Black(x-quiet, y-quiet)
			if grid[y][x] != want {
				t.Fatalf("ô (%d,%d): vẽ %v, mã gốc %v", x, y, grid[y][x], want)
			}
		}
	}
}

func TestRenderTooLong(t *testing.T) {
	if _, err := Render(strings.Repeat("x", 5000)); err == nil {
		t.Fatal("muốn lỗi khi nội dung quá dài cho mã QR")
	}
}
