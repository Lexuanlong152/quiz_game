# goapp: Đố Nhanh

Backend cho game đố vui realtime, viết bằng Go và PostgreSQL.

Đã có:
- **Giai đoạn 1**: API quản lý bộ câu hỏi và câu hỏi, lưu trong PostgreSQL, có sẵn 19 bộ câu hỏi mẫu (300 câu): kiến thức chung, Việt Nam, công nghệ, lịch sử, địa lý thế giới, khoa học, động vật, thể thao, văn học, toán vui & đố mẹo, tiếng Anh, ẩm thực, cơ thể người, cùng 6 bộ **Thử thách** khó hơn (lịch sử, địa lý, khoa học, lập trình, văn học, toán & logic).
- **Giai đoạn 2**: tạo phòng có mã 4 số; người chơi vào phòng qua WebSocket; danh sách người chơi cập nhật realtime; chủ phòng mời người chơi ra hoặc đóng phòng; tải lại trang hay mất mạng thì tự vào lại.
- **Giai đoạn 3**: vòng chơi hoàn chỉnh. Đếm ngược, hiện câu hỏi, người chơi bấm đáp án trên điện thoại, chấm điểm theo tốc độ (đúng được 500–1000 điểm, càng nhanh càng nhiều), công bố đáp án kèm thống kê, bảng xếp hạng sau mỗi câu, bục nhận giải lúc kết thúc, chơi lại.
- **Giai đoạn 4**: các tính năng cho điện thoại và màn chiếu:
  - **Mã QR:** quét là vào phòng. Server tự đổi `localhost` thành IP LAN để điện thoại vào được.
  - **Âm thanh:** tổng hợp bằng Web Audio, có nút tắt/bật.
  - **Hiệu ứng:** pháo giấy, rung điện thoại khi bấm và khi biết đúng/sai, điểm số chạy lên, mũi tên lên/xuống hạng, bục nhận giải dâng lên lần lượt.
  - **Giao diện điện thoại:** 4 nút đáp án to xếp 2×2, giữ màn hình luôn sáng trong lúc chơi.
  - **Màn chiếu lớn:** chữ to, có nút toàn màn hình.
  - **Cài ra màn hình chính** điện thoại.
- **Giai đoạn 5**: sẵn sàng chạy trên Internet:
  - **HTTPS tự động** nhờ Caddy;
  - **khoá API quản trị** bằng `ADMIN_TOKEN` (người chơi không tra được đáp án);
  - **giới hạn tần suất** theo IP;
  - **header bảo mật** (CSP, HSTS);
  - **Docker tự kiểm tra sức khoẻ** app.

  Hướng dẫn deploy từng bước (VPS bất kỳ, AWS, nền tảng khác): **[docs/DEPLOY.md](docs/DEPLOY.md)**.
  Có sẵn **CI/CD bằng GitHub Actions**: push hoặc merge vào `develop` thì tự kiểm tra; vào `main` thì kiểm tra xong tự deploy lên server.

Module `task` cũ (lưu trong RAM) vẫn được giữ lại làm ví dụ so sánh.

## Thử chơi

1. Chạy server (xem phần Bắt đầu nhanh) rồi mở http://localhost:8080/host.html, chọn bộ câu hỏi và bấm **Tạo phòng**.
2. Mở thêm vài tab http://localhost:8080, nhập mã phòng và tên. Mỗi tab là một người chơi.
3. Bấm **Bắt đầu** ở tab chủ phòng, rồi trả lời ở các tab người chơi. Khi mọi người đã trả lời (hoặc hết giờ), đáp án được công bố; sau 8 giây game tự sang câu tiếp theo (chủ phòng bấm **Câu tiếp theo** nếu muốn chuyển ngay). Mỗi ván (kể cả **Chơi lại**) câu hỏi được xáo thứ tự ngẫu nhiên. Chọn bộ **🎲 Ngẫu nhiên** thì mỗi ván bốc 15 câu từ tất cả các bộ, chơi lại trong cùng phòng không gặp lại câu cũ cho tới khi gần hết câu.
4. Thử tải lại trang giữa chừng: người chơi quay về đúng câu đang hỏi, giữ nguyên điểm và đáp án đã chọn.

**Chơi bằng điện thoại:** điện thoại và máy tính dùng chung wifi, rồi quét mã QR trên trang chủ phòng.
- Mã QR luôn trỏ tới địa chỉ mà điện thoại vào được, kể cả khi bạn mở trang chủ phòng bằng `localhost`. Khi đó server tự đổi sang IP LAN của máy, ví dụ `192.168.1.10`, và bỏ qua card mạng ảo của Docker/WSL.
- Lần đầu chạy, Windows có thể hỏi cho phép chương trình qua tường lửa: chọn **Private network**. Quét được mã mà điện thoại báo không kết nối được thì thường là do tường lửa.
- Khi deploy lên Internet, đặt biến `PUBLIC_URL` (xem phần Cấu hình) để mã QR dùng đúng tên miền.

Trình duyệt chỉ cho phát tiếng sau khi người dùng chạm vào trang ít nhất một lần, nên âm thanh bắt đầu từ lần bấm đầu tiên. Rung chỉ có trên Android. Giữ màn hình sáng (Wake Lock) chỉ chạy trên HTTPS hoặc localhost, nên khi chơi trong LAN bằng `http://192.168...` thì điện thoại vẫn tự tắt màn hình như bình thường; game sẽ tự kết nối lại khi mở lại màn hình.

## Bắt đầu nhanh

Yêu cầu: Go 1.27+, Docker Desktop (đang chạy).

```powershell
docker compose up -d --wait db   # 1. Bật PostgreSQL (cổng 5432)
go run ./cmd/seed                # 2. Tạo bảng + nạp các bộ câu hỏi mẫu (chạy lại không bị trùng; có câu mới thì tự bổ sung)
go run ./cmd/api                 # 3. Chạy server ở http://localhost:8080
```

Thử: `Invoke-RestMethod http://localhost:8080/api/v1/quiz-sets`, hoặc mở `api.http` bằng extension REST Client.

Chạy toàn bộ bằng Docker (cả app lẫn database): `docker compose up --build`.

## Cấu trúc thư mục

```
cmd/
  api/                      # chạy HTTP server
  seed/                     # nạp dữ liệu mẫu (giống php artisan db:seed)
internal/
  adminauth/                # khoá API quản trị bằng ADMIN_TOKEN
  ratelimit/                # giới hạn số request mỗi IP (token bucket)
  config/                   # đọc cấu hình từ biến môi trường
  httpx/                    # helper JSON request/response
  joinlink/                 # tạo link vào phòng: PUBLIC_URL, hoặc tự tìm IP LAN thay cho localhost
  qrsvg/                    # vẽ mã QR thành ảnh SVG (mã hoá bằng thư viện rsc.io/qr)
  server/                   # router, middleware (IP thật, header bảo mật, giới hạn tần suất), http.Server
  quiz/                     # domain bộ câu hỏi: model, validate, service, handler
  game/                     # phòng chơi realtime qua WebSocket (lưu trong RAM)
    room.go                 #   mỗi phòng là một goroutine (mô hình actor)
    game_flow.go            #   vòng chơi: trạng thái, hẹn giờ, chấm điểm, xếp hạng
    client.go               #   mỗi kết nối: goroutine đọc + goroutine ghi
    manager.go              #   danh sách phòng, tạo mã phòng
    handler.go              #   REST tạo phòng + nâng cấp lên WebSocket
  web/static/               # giao diện HTML/CSS/JS, nhúng vào file thực thi
    host.js / play.js       #   trang chủ phòng (màn chiếu) / trang người chơi (điện thoại)
    fx.js                   #   âm thanh, pháo giấy, rung, giữ màn hình sáng (dùng chung)
  task/                     # domain task (ví dụ cũ)
  seed/data/*.json          # bộ câu hỏi mẫu, nhúng vào file thực thi (thêm câu: xem mục Thêm câu hỏi mẫu)
  storage/
    memory/                 # repository lưu trong RAM (cho task)
    postgres/               # repository PostgreSQL (cho quiz)
      migrations/*.sql      # file tạo bảng, tự chạy khi app khởi động
      pgtest/               # helper cho test với database thật
deploy/Caddyfile            # cấu hình Caddy (HTTPS, reverse proxy) khi chạy thật
deploy/remote-deploy.sh     # GitHub Actions gọi script này trên server để chạy bản mới
.github/workflows/ci.yml    # CI/CD: test, lint, build cho develop/main/PR; main thì tự deploy
docker-compose.prod.yml     # chạy thật: Caddy + app + PostgreSQL
docs/DEPLOY.md              # hướng dẫn đưa lên Internet
```

## API

Các route đánh dấu 🔒 cần header `Authorization: Bearer <ADMIN_TOKEN>`. Khi dev mà không đặt `ADMIN_TOKEN` thì các route này mở sẵn cho tiện; khi production mà không đặt thì chúng bị tắt.

| Method | Path | Mô tả |
|---|---|---|
| GET | `/healthz` | Kiểm tra server và kết nối database |
| GET | `/api/v1/quiz-sets` | Danh sách bộ câu hỏi (kèm `question_count`) |
| POST | `/api/v1/quiz-sets` 🔒 | Tạo bộ: `{"title", "description"}` |
| GET | `/api/v1/quiz-sets/{id}` 🔒 | Xem bộ, kèm toàn bộ câu hỏi |
| PATCH | `/api/v1/quiz-sets/{id}` 🔒 | Sửa bộ (field nào cũng tuỳ chọn) |
| DELETE | `/api/v1/quiz-sets/{id}` 🔒 | Xoá bộ và mọi câu hỏi bên trong |
| GET | `/api/v1/quiz-sets/{id}/questions` 🔒 | Danh sách câu hỏi của bộ |
| POST | `/api/v1/quiz-sets/{id}/questions` 🔒 | Thêm câu hỏi vào cuối bộ |
| GET | `/api/v1/questions/{id}` 🔒 | Xem một câu hỏi |
| PATCH | `/api/v1/questions/{id}` 🔒 | Sửa câu hỏi |
| DELETE | `/api/v1/questions/{id}` 🔒 | Xoá câu hỏi |
| POST | `/api/v1/rooms` | Tạo phòng: `{"quiz_set_id": 1}`, hoặc `{"random": true}` để bốc câu từ mọi bộ → `{"code", "host_token", "quiz_set", "join_url"}` |
| GET | `/api/v1/rooms/{code}` | Thông tin phòng (số người chơi, chủ phòng có đang kết nối không, `join_url`) |
| GET | `/api/v1/rooms/{code}/qr.svg` | Ảnh mã QR chứa `join_url` |
| GET | `/ws/rooms/{code}` | Kết nối WebSocket vào phòng |

### WebSocket

Mọi message có dạng `{"type": "...", "data": {...}}`. Message **đầu tiên** client gửi phải là `hello`:

```jsonc
{"type": "hello", "data": {"role": "host", "token": "<host_token>"}}
{"type": "hello", "data": {"role": "player", "nickname": "An", "token": ""}}  // token: để vào lại
```

| Chiều | type | Ý nghĩa |
|---|---|---|
| server → client | `welcome` | Vào phòng thành công; người chơi nhận `player_id` và `token` để vào lại |
| server → client | `lobby` | Trạng thái phòng (`state`) + danh sách người chơi (điểm, đã trả lời chưa), gửi lại mỗi khi có thay đổi |
| server → client | `starting` | Sắp bắt đầu, còn `remaining_ms` |
| server → client | `question` | Câu hỏi + đáp án lựa chọn + thời gian còn lại (**không** kèm đáp án đúng) |
| server → client | `answer_ack` | Đã nhận câu trả lời |
| server → client | `reveal` | Đáp án đúng, số người chọn mỗi đáp án, bảng xếp hạng |
| server → client | `answer_result` | Kết quả riêng: đúng/sai, điểm câu này, tổng điểm, hạng |
| server → client | `game_over` | Bảng xếp hạng cuối |
| server → client | `error` | Lỗi, ví dụ `nickname_taken`, `room_full`, `already_answered` |
| server → client | `kicked` / `replaced` / `room_closed` | Bị mời ra / mở ở tab khác / phòng đóng |
| chủ phòng → server | `start` / `next` / `play_again` | Bắt đầu / công bố đáp án hoặc sang câu tiếp / quay về phòng chờ |
| chủ phòng → server | `kick` `{"player_id"}` / `close_room` | Mời người chơi ra / đóng phòng |
| người chơi → server | `answer` `{"question_index", "choice"}` | Trả lời (thời gian tính ở server) |
| người chơi → server | `leave` | Rời phòng |

Phòng tự đóng sau 10 phút không còn ai kết nối. Phòng lưu trong RAM nên khởi động lại server là mất phòng (bộ câu hỏi trong database vẫn còn).

Một câu hỏi:
```json
{
  "text": "Thủ đô của Việt Nam là thành phố nào?",
  "choices": ["TP. Hồ Chí Minh", "Hà Nội", "Huế", "Đà Nẵng"],
  "answer": 1,
  "time_limit": 15
}
```
- `choices`: 2 đến 4 đáp án, không trùng nhau
- `answer`: vị trí đáp án đúng, **bắt đầu từ 0** (bắt buộc)
- `time_limit`: 5 đến 120 giây, bỏ trống thì mặc định 15

Lỗi dữ liệu trả `422` kèm tên field: `{"error": "must be between 2 and 4 items", "field": "choices"}`.

## Thêm câu hỏi mẫu

Mỗi bộ là một file trong `internal/seed/data/`, mỗi câu một dòng:

```json
{ "text": "Câu hỏi?", "choices": ["A", "B", "C", "D"], "answer": 2, "time_limit": 20 }
```

- `answer` là vị trí đáp án đúng, đếm từ 0. `time_limit` có thể bỏ, mặc định là 15 giây.
- **Thêm bộ mới:** tạo file mới, ví dụ `14-am-nhac.json`, có `title`, `description`, `questions`.
- **Thêm câu vào bộ cũ:** thêm dòng vào file của bộ đó.
- Chạy `go test ./internal/seed` để kiểm tra file: thiếu đáp án, đáp án trùng, `answer` vượt quá số đáp án, câu hỏi trùng giữa các bộ... đều bị báo lỗi.
- Chạy `go run ./cmd/seed` để nạp. Bộ mới được tạo; bộ đã có chỉ được thêm những câu còn thiếu. Seed không bao giờ sửa hay xoá câu hỏi đã có trong database.
## Database

- Bảng: `quiz_sets`, `questions`, `schema_migrations` (ghi lại migration nào đã chạy).
- **Thêm bảng mới**: tạo file `internal/storage/postgres/migrations/0002_ten_gi_do.sql`. Lần chạy app tiếp theo sẽ tự áp dụng.
  Đừng sửa file migration đã chạy rồi; muốn thay đổi thì tạo file mới.
- Gõ SQL trực tiếp: `docker compose exec db psql -U goapp -d goapp`
- Xoá sạch dữ liệu, làm lại từ đầu: `docker compose down -v` rồi chạy lại 3 bước ở phần Bắt đầu nhanh.

Máy này có sẵn một PostgreSQL 16 cài trên Windows chạy ở cổng 5433. App **không** dùng bản đó mà dùng bản trong Docker ở cổng 5432.

## Cấu hình

| Biến | Mặc định | Ghi chú |
|---|---|---|
| `APP_ENV` | `development` | `development` hoặc `production` |
| `HTTP_ADDR` | `:8080` | |
| `DATABASE_URL` | `postgres://goapp:goapp@localhost:5432/goapp?sslmode=disable` | **Bắt buộc** khi production |
| `PUBLIC_URL` | (trống) | Địa chỉ công khai, ví dụ `https://donhanh.example.com`, dùng cho link và mã QR vào phòng. Bỏ trống thì lấy theo địa chỉ trình duyệt đang mở; nếu đó là `localhost` thì đổi sang IP LAN. **Chạy bằng Docker** thì nên đặt (ví dụ `http://192.168.1.10:8080`), vì trong container không thấy IP LAN của máy thật. |
| `ADMIN_TOKEN` | (trống) | Mật khẩu cho API quản trị bộ câu hỏi, ít nhất 16 ký tự (`openssl rand -hex 32`). Trống: mở khi dev, **tắt** khi production |
| `TRUST_PROXY` | `false` | `true` khi app nằm sau reverse proxy (Caddy...): lấy IP thật từ `X-Forwarded-For` để giới hạn tần suất đúng người. **Đừng bật** khi người dùng gọi thẳng vào app |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `HTTP_READ_TIMEOUT` / `HTTP_WRITE_TIMEOUT` / `HTTP_IDLE_TIMEOUT` | `10s` / `15s` / `60s` | |
| `SHUTDOWN_TIMEOUT` | `15s` | |

PowerShell: `$env:LOG_LEVEL="debug"; go run ./cmd/api`

## Test

```powershell
go test ./...                     # unit test; test cần database sẽ tự bỏ qua (SKIP)

# Toàn bộ test, gồm cả test với PostgreSQL thật (cần db đang chạy):
$env:TEST_DATABASE_URL="postgres://goapp:goapp@localhost:5432/goapp?sslmode=disable"
go test ./...
```

Test với database tạo một schema tạm (`test_xxxxx`) cho mỗi lần chạy rồi tự xoá, nên không đụng vào dữ liệu đang dùng.

## Các lệnh thường dùng

| Việc cần làm | Lệnh Go/Docker (Windows) | Make (Linux/macOS/WSL) |
|---|---|---|
| Bật database | `docker compose up -d --wait db` | `make db-up` |
| Nạp dữ liệu mẫu | `go run ./cmd/seed` | `make seed` |
| Chạy server | `go run ./cmd/api` | `make run` |
| Test | `go test ./...` | `make test` / `make test-db` |
| Build | `go build -o bin/api.exe ./cmd/api` | `make build` |
| Format | `gofmt -w .` | `make fmt` |
| Mở psql | `docker compose exec db psql -U goapp -d goapp` | `make db-shell` |
| Chạy tất cả bằng Docker | `docker compose up --build` | `make docker-run` |

> `go test -race` cần CGO (gcc) trên Windows; CI trên Linux chạy sẵn race detector và PostgreSQL.
> Chạy race detector trên máy này bằng Docker:
> `docker run --rm -v "${PWD}:/src" -w /src -e TEST_DATABASE_URL="postgres://goapp:goapp@host.docker.internal:5432/goapp?sslmode=disable" golang:1.27 go test -race ./...`

## Lộ trình

1. ~~API quản lý bộ câu hỏi + PostgreSQL~~ ✅
2. ~~Tạo phòng chơi, người chơi vào phòng qua WebSocket~~ ✅
3. ~~Vòng chơi: câu hỏi, đếm ngược, chấm điểm, bảng xếp hạng realtime~~ ✅
4. ~~Giao diện web cho điện thoại, mã QR, âm thanh, hiệu ứng~~ ✅
5. ~~Sẵn sàng deploy lên Internet: HTTPS, bảo mật, hướng dẫn~~ ✅ (xem [docs/DEPLOY.md](docs/DEPLOY.md))

Ý tưởng tiếp theo: trang quản trị để soạn bộ câu hỏi bằng giao diện thay vì gọi API, chuỗi trả lời đúng liên tiếp (streak), xáo trộn vị trí đáp án.
