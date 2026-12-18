// Package qrsvg vẽ mã QR thành ảnh SVG.
//
// Thư viện rsc.io/qr lo phần khó (mã hoá dữ liệu, sửa lỗi Reed-Solomon) và trả về
// một lưới ô vuông đen/trắng. Package này chỉ việc vẽ lưới đó ra SVG: ảnh vector
// nên phóng to trên màn chiếu vẫn nét, và nhẹ hơn PNG.
package qrsvg

import (
	"bytes"
	"fmt"

	"rsc.io/qr"
)

// quiet là số ô trắng chừa quanh mã. Chuẩn QR yêu cầu 4 ô để máy quét nhận ra mép mã.
const quiet = 4

// Render mã hoá text thành mã QR rồi vẽ ra SVG.
//
// Mức sửa lỗi M khôi phục được khi khoảng 15% mã bị che hoặc mờ: đủ cho việc quét từ
// màn chiếu, mà mã vẫn thưa (ô to) nên dễ quét từ xa.
func Render(text string) ([]byte, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, fmt.Errorf("encode qr: %w", err)
	}

	n := code.Size + 2*quiet
	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, n, n)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#fff"/>`, n, n)
	b.WriteString(`<path fill="#000" d="`)

	// Mỗi hàng: gộp các ô đen liền nhau thành một hình chữ nhật, cho file nhỏ hơn.
	// "M x y h w v 1 h -w z" = đi tới (x,y), vẽ sang phải w ô, xuống 1, sang trái w, đóng hình.
	for y := range code.Size {
		for x := 0; x < code.Size; {
			if !code.Black(x, y) {
				x++
				continue
			}
			start := x
			for x < code.Size && code.Black(x, y) {
				x++
			}
			w := x - start
			fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", start+quiet, y+quiet, w, w)
		}
	}

	b.WriteString(`"/></svg>`)
	return b.Bytes(), nil
}
