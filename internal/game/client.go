package game

import (
	"context"
	"time"

	"github.com/coder/websocket"
)

// client là một kết nối WebSocket (của chủ phòng hoặc một người chơi).
//
// Mỗi client có 2 goroutine:
//   - goroutine đọc: chính là goroutine của HTTP handler, đọc message rồi chuyển cho Room;
//   - goroutine ghi (writeLoop): lấy message từ channel send rồi ghi ra mạng.
//
// Room không bao giờ ghi thẳng ra mạng (có thể chậm), mà chỉ bỏ message vào channel send.
// Nhờ vậy một điện thoại mạng yếu không làm cả phòng bị chậm theo.
type client struct {
	ws   *websocket.Conn
	send chan []byte

	// Hai field dưới do goroutine của Room gán và chỉ Room đọc.
	isHost   bool
	playerID int
}

func newClient(ws *websocket.Conn, buffer int) *client {
	return &client{ws: ws, send: make(chan []byte, buffer)}
}

// writeLoop chạy tới khi channel send bị đóng (Room cho client rời phòng) hoặc ghi lỗi.
// Định kỳ gửi ping để phát hiện kết nối chết (ví dụ điện thoại tắt màn hình, mất wifi).
func (c *client) writeLoop(pingInterval, writeTimeout time.Duration) {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()

	for {
		select {
		case msg, ok := <-c.send:
			if !ok {
				// Room đã đóng channel: gửi khung "close" lịch sự rồi kết thúc.
				_ = c.ws.Close(websocket.StatusNormalClosure, "")
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
			err := c.ws.Write(ctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				_ = c.ws.CloseNow()
				return
			}

		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
			err := c.ws.Ping(ctx)
			cancel()
			if err != nil {
				_ = c.ws.CloseNow()
				return
			}
		}
	}
}
