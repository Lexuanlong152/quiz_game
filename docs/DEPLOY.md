# Đưa Đố Nhanh lên Internet

Hướng dẫn này chạy app trên một **VPS** (máy chủ ảo Linux thuê theo tháng) bằng Docker Compose:

```
Điện thoại / màn chiếu ──HTTPS──> Caddy (cổng 80, 443) ──> app Go (:8080) ──> PostgreSQL
                                   tự lấy chứng chỉ        không mở ra ngoài   không mở ra ngoài
```

- **Caddy** tự xin và tự gia hạn chứng chỉ HTTPS miễn phí (Let's Encrypt), chuyển tiếp cả WebSocket.
- Chỉ Caddy mở cổng ra Internet. App và database chỉ nói chuyện với nhau trong mạng riêng của Docker.
- Toàn bộ nằm trong [`docker-compose.prod.yml`](../docker-compose.prod.yml) và [`deploy/Caddyfile`](../deploy/Caddyfile).

Dùng AWS thì xem thẳng phần [Deploy lên AWS](#deploy-lên-aws).

## Cần chuẩn bị

1. **Một VPS Linux** (Ubuntu 24.04 là dễ nhất), 1 CPU + 1 GB RAM là đủ cho vài chục phòng cùng lúc.
   Mở được cổng **80** và **443** ra Internet.
2. **Một tên miền** trỏ về IP của VPS (bản ghi `A`).
   Chưa có tên miền thì dùng **sslip.io** miễn phí, không cần đăng ký: VPS có IP `203.0.113.10` thì
   tên miền là `203-0-113-10.sslip.io` (đã tự trỏ về đúng IP đó, và vẫn lấy được HTTPS).
3. Code của dự án trên VPS: đẩy lên GitHub rồi `git clone`, hoặc chép cả thư mục lên bằng `scp`.

## Các bước

Chạy trên VPS (qua SSH):

```bash
# 1. Cài Docker
curl -fsSL https://get.docker.com | sh

# 2. Mở tường lửa (nếu VPS bật ufw)
sudo ufw allow 22/tcp && sudo ufw allow 80/tcp && sudo ufw allow 443/tcp && sudo ufw allow 443/udp

# 3. Lấy code, tạo file cấu hình
git clone <địa chỉ repo của bạn> donhanh && cd donhanh
cp .env.prod.example .env
openssl rand -hex 24   # -> dán vào POSTGRES_PASSWORD
openssl rand -hex 32   # -> dán vào ADMIN_TOKEN (giữ kín, dùng để quản lý bộ câu hỏi)
nano .env              # điền DOMAIN, POSTGRES_PASSWORD, ADMIN_TOKEN

# 4. Build và chạy (lần đầu mất vài phút)
docker compose -f docker-compose.prod.yml up -d --build --wait

# 5. Nạp các bộ câu hỏi mẫu (chạy lại không bị trùng; bản mới có thêm câu thì tự bổ sung)
docker compose -f docker-compose.prod.yml run --rm --entrypoint /seed api
```

Xong! Mở `https://<DOMAIN>/host.html` để tạo phòng. Mã QR trên màn hình sẽ trỏ đúng về `https://<DOMAIN>`.

> Gõ `docker compose -f docker-compose.prod.yml` mỗi lần thì dài. Đặt biến môi trường cho gọn:
> `export COMPOSE_FILE=docker-compose.prod.yml`, sau đó chỉ cần `docker compose up -d`, `docker compose logs`...

## Việc thường ngày

| Việc | Lệnh (trong thư mục `donhanh`, đã `export COMPOSE_FILE=docker-compose.prod.yml`) |
|---|---|
| Xem trạng thái | `docker compose ps` |
| Xem log app | `docker compose logs -f api` |
| Cập nhật phiên bản mới | `git pull && docker compose up -d --build --wait` |
| Khởi động lại | `docker compose restart api` |
| Sao lưu database | `docker compose exec db pg_dump -U donhanh donhanh > backup-$(date +%F).sql` |
| Khôi phục database | `docker compose exec -T db psql -U donhanh donhanh < backup-2026-12-17.sql` |
| Mở psql | `docker compose exec db psql -U donhanh donhanh` |

**Lưu ý khi cập nhật:** phòng chơi nằm trong RAM của app, nên khởi động lại app thì các phòng đang mở sẽ
đóng (người chơi nhận thông báo "phòng đã đóng"). Hãy cập nhật lúc không có ai đang chơi.
Bộ câu hỏi nằm trong database nên không mất.

## Quản lý bộ câu hỏi

API thêm/sửa/xoá và xem đáp án cần header `Authorization: Bearer <ADMIN_TOKEN>`:

```bash
TOKEN=...   # ADMIN_TOKEN trong file .env
curl -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
     -d '{"title":"Lịch sử","description":"Lớp 7A"}' https://<DOMAIN>/api/v1/quiz-sets
```

Hoặc dùng file `api.http` (extension REST Client): đổi `@base` thành `https://<DOMAIN>` và `@token` thành ADMIN_TOKEN.

Không đặt `ADMIN_TOKEN` thì API quản trị bị **tắt hẳn** ở production (trả 403); game vẫn chơi bình thường.

## Bảo mật đã có sẵn

- **Khoá API quản trị.** Chỉ danh sách bộ câu hỏi là công khai. Xem câu hỏi kèm đáp án, hay thêm/sửa/xoá, đều cần `ADMIN_TOKEN`, nên người chơi không tra được đáp án trong lúc chơi.
- **Giới hạn tần suất theo IP**, vượt quá thì trả `429`:
  - tạo phòng: 10 phòng liền một lúc, sau đó 1 phòng mỗi 10 giây;
  - vào phòng (WebSocket): 100 kết nối liền một lúc, sau đó 2 mỗi giây. Rộng như vậy vì cả lớp dùng chung wifi thì có chung một IP;
  - các API khác: 100 request liền một lúc, sau đó 10 mỗi giây.
- **IP thật của người dùng** lấy từ header `X-Forwarded-For` do Caddy gửi (`TRUST_PROXY=true`). Chỉ bật biến này khi app nằm sau proxy, nếu không người dùng có thể tự điền header để giả IP.
- **Header bảo mật:**
  - CSP chặt: chỉ chạy script/style từ chính domain, nên kể cả khi ai đó chèn được HTML qua tên người chơi thì cũng không chạy được script lạ;
  - HSTS, `X-Frame-Options`, `nosniff`.
- **Module `task` (ví dụ cũ) tự tắt** khi `APP_ENV=production`.
- **Không có cổng nào ngoài 80/443 mở ra ngoài.** Mật khẩu database lấy từ `.env`, không nằm trong code.

## Gỡ rối

| Hiện tượng | Nguyên nhân thường gặp |
|---|---|
| Trình duyệt báo lỗi chứng chỉ, log Caddy có `challenge failed` | Tên miền chưa trỏ đúng IP (đợi DNS vài phút), hoặc cổng 80 bị chặn. Xem `docker compose logs caddy`. |
| Trang trả `502 Bad Gateway` | App chưa chạy hoặc không kết nối được database: `docker compose ps`, `docker compose logs api`. |
| `docker compose` báo `required variable ... is missing` | Chưa điền biến đó trong file `.env`. |
| Mã QR trỏ sai địa chỉ | Kiểm tra `DOMAIN` (hoặc `PUBLIC_URL`) trong `.env`, rồi `docker compose up -d`. |

## Thử toàn bộ trên máy mình trước

Chạy đúng bộ file production nhưng với `DOMAIN=localhost` (Caddy sẽ dùng chứng chỉ tự ký nên trình duyệt sẽ cảnh báo, cứ bỏ qua):

```powershell
# file test.env
DOMAIN=localhost
PUBLIC_URL=https://localhost:8443
HTTP_PORT=8088
HTTPS_PORT=8443
POSTGRES_PASSWORD=matkhauthu123
ADMIN_TOKEN=token-thu-it-nhat-16-ky-tu

docker compose -f docker-compose.prod.yml --env-file test.env up -d --build --wait
docker compose -f docker-compose.prod.yml --env-file test.env run --rm --entrypoint /seed api
# mở https://localhost:8443/host.html
docker compose -f docker-compose.prod.yml --env-file test.env down -v   # dọn dẹp
```

## Deploy lên AWS

AWS có nhiều cách chạy app. Với Đố Nhanh, nên dùng **Lightsail**:

| Dịch vụ | Dùng cho Đố Nhanh? | Vì sao |
|---|---|---|
| **Lightsail** | ✅ **Nên dùng** | Là VPS giá trọn gói theo tháng. Chạy nguyên `docker-compose.prod.yml`, không phải sửa gì. |
| **EC2** | ✅ Được | Cách làm giống Lightsail nhưng phải tự cấu hình nhiều hơn, và tính tiền riêng từng phần (máy, ổ cứng, IP, băng thông). |
| **ECS Fargate + RDS** | ⚠️ Chưa cần | Đắt và phức tạp hơn. App chỉ chạy được 1 bản nên không tận dụng được khả năng tự tăng số máy. |
| **App Runner** | ❌ Không | AWS đã ngừng nhận khách hàng mới. |
| **Lambda** | ❌ Không | Phòng chơi nằm trong RAM và cần kết nối WebSocket giữ lâu, còn Lambda chỉ chạy theo từng request. |

### Chi phí (tham khảo, tháng 12/2026)

Giá có thể đổi, nên xem lại ở [trang giá Lightsail](https://aws.amazon.com/lightsail/pricing/) trước khi tạo máy.

| Khoản | Giá |
|---|---|
| Máy Linux 1 GB RAM, 40 GB ổ cứng, có IPv4 | 7 USD/tháng (đủ dùng) |
| Máy Linux 2 GB RAM, 60 GB ổ cứng, có IPv4 | 12 USD/tháng |
| IP tĩnh | Miễn phí khi đang gắn vào máy; 0,005 USD/giờ nếu để không |
| Snapshot (bản sao cả máy) | 0,05 USD/GB mỗi tháng |

Đừng chọn gói **IPv6-only** dù rẻ hơn: gói này không gắn được IP tĩnh, và mạng nào chỉ có IPv4 thì không vào được game.

**Tài khoản AWS mới** được tặng 100 USD credit, làm thêm vài nhiệm vụ thì được tối đa 200 USD.
Nếu chọn *Free plan*, tài khoản sẽ **tự đóng sau 6 tháng hoặc khi hết credit**, và app cũng dừng theo.
Muốn chạy lâu dài thì nhớ nâng lên *Paid plan* trước lúc đó.

> **Đặt cảnh báo chi phí ngay từ đầu:** tìm **Billing and Cost Management → Budgets → Create budget**, ví dụ 10 USD/tháng.
> AWS sẽ gửi email khi sắp vượt. Đây chỉ là cảnh báo, AWS không tự tắt máy giúp bạn.

### Lightsail, từng bước

**1. Tạo máy.** Vào <https://lightsail.aws.amazon.com> → **Create instance**:

- Region: **Singapore** (gần Việt Nam);
- Platform: **Linux/Unix** → **OS Only** → **Ubuntu 24.04 LTS**;
- Gói: 1 GB RAM, có IPv4;
- Đặt tên `donhanh` rồi bấm **Create instance**.

**2. Gắn IP tĩnh.** Vào **Networking → Create static IP**, gắn vào máy `donhanh`.
Làm bước này trước khi chọn tên miền, vì IP mặc định sẽ đổi mỗi lần tắt rồi bật lại máy.

**3. Mở cổng.** Bấm vào máy `donhanh` → tab **Networking → IPv4 Firewall**, thêm cho đủ:

| Application | Protocol | Port | Dùng để |
|---|---|---|---|
| SSH | TCP | 22 | Vào máy (có sẵn) |
| HTTP | TCP | 80 | Xin chứng chỉ HTTPS, chuyển sang https (thường có sẵn) |
| HTTPS | TCP | 443 | Chơi game (**phải tự thêm**) |
| Custom | UDP | 443 | HTTP/3 (không bắt buộc) |

Không mở cổng 5432 (database) và 8080 (app). Tường lửa này nằm ngoài máy nên không cần cài thêm `ufw`.

**4. Trỏ tên miền.** Tạo bản ghi `A` trỏ về IP tĩnh. Chưa có tên miền thì dùng sslip.io như ở phần
[Cần chuẩn bị](#cần-chuẩn-bị).

**5. Cài Docker.** Bấm **Connect using SSH** (mở terminal ngay trên trình duyệt), rồi chạy:

```bash
curl -fsSL https://get.docker.com | sh
sudo usermod -aG docker ubuntu   # để gõ docker không cần sudo

# Thêm 2 GB swap, phòng khi vừa chạy game vừa build bản mới mà thiếu RAM
sudo fallocate -l 2G /swapfile && sudo chmod 600 /swapfile
sudo mkswap /swapfile && sudo swapon /swapfile
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab

exit   # thoát rồi kết nối SSH lại, quyền docker mới có hiệu lực
```

**6. Đưa code lên máy.** Chọn một trong hai cách:

- **Code đã có trên GitHub:** `git clone <địa chỉ repo của bạn> donhanh`. Repo private thì cần thêm
  [deploy key](https://docs.github.com/en/authentication/connecting-to-github-with-ssh/managing-deploy-keys).
- **Chép thẳng từ máy Windows:** tải khoá SSH ở Lightsail (**Account → SSH keys**), rồi chạy trong PowerShell tại thư mục dự án:

  ```powershell
  tar -czf "$env:TEMP\donhanh.tgz" --exclude=.git --exclude=.env --exclude=bin .
  scp -i <file khoá .pem> "$env:TEMP\donhanh.tgz" ubuntu@<IP tĩnh>:
  ```

  Sau đó chạy trên server:

  ```bash
  mkdir -p donhanh && tar -xzf donhanh.tgz -C donhanh
  ```

**7. Cấu hình và chạy.** Vào thư mục bằng `cd donhanh`, rồi làm tiếp ở phần [Các bước](#các-bước):
từ lệnh `cp .env.prod.example .env` của bước 3 cho đến hết bước 5.

**8. Kiểm tra.** Từ máy của bạn, mở `https://<DOMAIN>/healthz`. Trang hiện ra và không có cảnh báo chứng chỉ là được.
Sau đó mở `https://<DOMAIN>/host.html`, tạo phòng rồi quét mã QR bằng điện thoại dùng **4G** (không dùng chung wifi)
để chắc chắn người ngoài cũng vào được.

### Cập nhật và sao lưu

- **Cập nhật:** tiện nhất là để GitHub tự deploy, xem phần [Tự động deploy bằng GitHub Actions](#tự-động-deploy-bằng-github-actions).
  Nếu làm tay và dùng `git clone` thì làm theo bảng [Việc thường ngày](#việc-thường-ngày). Nếu chép thẳng thì làm lại bước 6,
  rồi chạy `docker compose -f docker-compose.prod.yml up -d --build --wait` trong thư mục `donhanh`.
  File `.env` và database trên server vẫn giữ nguyên.
- **Sao lưu cả máy:** bấm vào máy `donhanh` → tab **Snapshots** → bật **Automatic snapshots**. Lightsail chụp mỗi ngày và giữ 7 bản gần nhất.
  Khi khôi phục, Lightsail tạo ra một máy **mới** từ snapshot; bạn chuyển IP tĩnh sang máy đó là xong, không phải sửa tên miền.
- **Sao lưu riêng database:** nên làm trước mỗi lần cập nhật lớn, bằng lệnh `pg_dump` trong bảng [Việc thường ngày](#việc-thường-ngày).

### Không dùng nữa thì xoá hẳn

Máy Lightsail đang **tắt (Stopped) vẫn bị tính tiền**. Muốn ngừng trả tiền thì phải xoá đủ ba thứ:
máy (**Delete instance**), IP tĩnh, và các snapshot thủ công. Nhớ tải bản sao lưu database về trước.

### Nếu dùng EC2

Làm như Lightsail, chỉ khác các điểm sau:

- **Tạo máy:** chọn **Ubuntu 24.04**, loại `t3.micro` (1 GB RAM), ổ cứng 20 GB.
- **Mở cổng:** dùng **Security Group**. Cho phép cổng 80 và 443 từ mọi nơi (`0.0.0.0/0`), cổng 22 chỉ từ **My IP**.
- **IP tĩnh:** gọi là **Elastic IP**. IPv4 công khai luôn bị tính 0,005 USD/giờ (khoảng 3,6 USD/tháng), kể cả khi đang dùng.
- **Sao lưu:** dùng EBS snapshot thay cho snapshot của Lightsail.

### Nếu sau này chuyển sang ECS Fargate + RDS

Ngoài các lưu ý ở phần [Nền tảng khác](#nền-tảng-khác-flyio-railway-render), cần để ý:

- **Luôn chỉ có 1 task:** đặt `desiredCount = 1` và tắt auto scaling. Khi cập nhật, đặt `minimumHealthyPercent = 0` và
  `maximumPercent = 100` để ECS tắt bản cũ rồi mới bật bản mới, không chạy hai bản cùng lúc.
- **Load balancer (ALB):** health check gọi `/healthz`. App gửi ping qua WebSocket mỗi 20 giây, nên giữ *idle timeout* của ALB lớn hơn con số đó.
- **IP người chơi:** `TRUST_PROXY=true` đúng khi trước app chỉ có **một** lớp proxy (ALB). Thêm CloudFront phía trước nữa thì app sẽ
  thấy IP của CloudFront thay vì của người chơi, làm giới hạn tần suất tính sai. Khi đó phải sửa hàm `RealIP` trong `internal/server/middleware.go`.
- **Database:** `DATABASE_URL` trỏ về RDS và dùng `sslmode=require`. Chỉ cho Security Group của app truy cập cổng 5432.
- **Mật khẩu:** lưu `DATABASE_URL` và `ADMIN_TOKEN` trong Secrets Manager hoặc SSM Parameter Store, không ghi thẳng vào task definition.

## Tự động deploy bằng GitHub Actions

Dự án dùng hai nhánh:

| Nhánh | Dùng để | Khi push hoặc merge vào |
|---|---|---|
| `develop` | Gom các thay đổi đang làm | GitHub chỉ **kiểm tra**: test, lint, build thử |
| `main` | Bản đang chạy cho người dùng | GitHub kiểm tra, **qua hết thì deploy** lên server |

Pull request vào `develop` hoặc `main` cũng được kiểm tra, nhưng không bao giờ được deploy.
Khi merge pull request, GitHub tạo một lần push vào nhánh đích, nên merge vào `main` cũng sẽ deploy.

```
push main ──> test, lint, build thử ──(đều qua)──> deploy:
                                                    1. build image, đẩy lên ghcr.io (kho image của GitHub)
                                                    2. SSH vào server, chép docker-compose.prod.yml + deploy/
                                                    3. chạy deploy/remote-deploy.sh: tải image mới, khởi động lại,
                                                       nạp câu hỏi mẫu mới
```

- Workflow nằm trong [`.github/workflows/ci.yml`](../.github/workflows/ci.yml), job `deploy`.
- Server không cần mã nguồn và không phải tự build, nên máy 1 GB RAM vẫn chạy nhẹ nhàng.
- Push liên tiếp vào `develop` hoặc vào một PR: lần kiểm tra cũ bị huỷ, chỉ kiểm tra bản mới nhất. Trên `main` thì không huỷ, để không cắt ngang lần deploy đang chạy.
- Khi chưa cấu hình, job `deploy` tự bỏ qua, CI vẫn chạy bình thường.

**Cần có trước:** server đã chạy được ít nhất một lần theo hướng dẫn ở trên, và đã có file `~/donhanh/.env`.
GitHub Actions không tạo hay sửa mật khẩu trong file này, chỉ ghi thêm dòng `API_IMAGE=...`.

### Cấu hình một lần

**1. Cho GitHub vào được cổng SSH.** Máy của GitHub đổi IP liên tục, nên phải mở cổng 22 cho mọi IP.
- EC2: **Security Groups → Edit inbound rules**, đổi nguồn của dòng SSH thành `0.0.0.0/0`.
- Lightsail: tab **Networking**, sửa dòng SSH và bỏ giới hạn IP.

Ubuntu trên AWS chỉ cho đăng nhập bằng khoá, không cho dùng mật khẩu, nên chỉ ai có file khoá mới vào được.
Dù vậy, bot sẽ liên tục dò cổng này, và đó là cái giá của cách làm đơn giản.

**2. Tạo khoá SSH riêng cho GitHub.** Chạy trên server:

```bash
ssh-keygen -t ed25519 -N "" -C github-deploy -f ~/.ssh/github_deploy
cat ~/.ssh/github_deploy.pub >> ~/.ssh/authorized_keys   # cho phép khoá này đăng nhập
cat ~/.ssh/github_deploy                                  # copy TOÀN BỘ, kể cả dòng BEGIN và END
rm ~/.ssh/github_deploy ~/.ssh/github_deploy.pub          # copy xong thì xoá, server không cần giữ

# In ra "dấu vân tay" của server, để GitHub chỉ tin đúng server này:
echo "$(curl -s https://checkip.amazonaws.com) $(cut -d' ' -f1,2 /etc/ssh/ssh_host_ed25519_key.pub)"
```

**3. Khai báo trên GitHub.** Vào repo → **Settings → Secrets and variables → Actions**:

| Tab | Tên | Giá trị |
|---|---|---|
| **Secrets** | `DEPLOY_SSH_KEY` | Khoá vừa copy (cả dòng `-----BEGIN ...` và `-----END ...`) |
| **Variables** | `DEPLOY_HOST` | IP của server, ví dụ `16.178.2.241` |
| **Variables** | `DEPLOY_KNOWN_HOSTS` | Dòng cuối cùng in ra ở bước 2, dạng `16.178.2.241 ssh-ed25519 AAAA...` |
| Variables (không bắt buộc) | `DEPLOY_USER` | Tên đăng nhập, mặc định `ubuntu` |
| Variables (không bắt buộc) | `DEPLOY_DIR` | Thư mục trên server, mặc định `donhanh` (tính từ thư mục home) |

Khoá SSH bắt buộc để ở **Secrets**, vì GitHub sẽ giấu nó khỏi log. Hai giá trị còn lại không bí mật nên để ở Variables.
Phần IP ở đầu `DEPLOY_KNOWN_HOSTS` phải giống hệt `DEPLOY_HOST`.

**4. Chạy thử.** Tab **Actions → CI/CD → Run workflow** (chọn nhánh `main`). Job `deploy` xanh là xong,
mở `https://<DOMAIN>/host.html` để kiểm tra.

### Dùng hằng ngày

| Việc | Cách làm |
|---|---|
| Làm tính năng mới | Tạo nhánh từ `develop`, mở pull request vào `develop`, CI xanh thì merge |
| Đưa bản mới lên server | Mở pull request **`develop` → `main`**, CI xanh thì merge; GitHub tự deploy |
| Sửa gấp trên server | Sửa trên nhánh tách từ `main`, merge vào `main`, rồi merge `main` ngược về `develop` |
| Deploy lại mà không sửa code | **Actions → CI/CD → Run workflow** |
| Quay lại bản cũ | **Actions**, mở lần chạy cũ đã xanh → **Re-run all jobs** |
| Xem image đã build | Trang repo → mục **Packages** |
| Thu hồi quyền của GitHub | Trên server, xoá dòng `github-deploy` trong `~/.ssh/authorized_keys` |

Mỗi lần deploy, app khởi động lại nên **các phòng đang chơi sẽ bị đóng**. Hãy merge vào `main` lúc không có ai đang chơi.

**Nên bật bảo vệ nhánh `main`**, để không ai lỡ tay push thẳng code chưa qua kiểm tra lên server:
1. Vào repo → **Settings → Rules → Rulesets → New ruleset → New branch ruleset**.
2. **Ruleset name:** `main`. **Enforcement status:** Active. **Target branches:** Add target → Include by pattern → `main`.
3. Tick **Require a pull request before merging**.
4. Tick **Require status checks to pass**, rồi bấm **Add checks** và chọn `test`, `lint`, `docker`.
   Các check này chỉ hiện ra sau khi CI đã chạy ít nhất một lần.
5. Bấm **Create**.

Làm tương tự cho `develop` nếu muốn mọi thay đổi đều phải qua pull request.

| Lỗi trong log của job `deploy` | Cách sửa |
|---|---|
| `Thiếu secret DEPLOY_SSH_KEY hoặc variable DEPLOY_KNOWN_HOSTS` | Làm lại bước 3, kiểm tra tên viết đúng chữ hoa. |
| `Connection timed out` | Cổng 22 chưa mở cho mọi IP (bước 1), hoặc `DEPLOY_HOST` sai. |
| `Host key verification failed` | `DEPLOY_KNOWN_HOSTS` sai hoặc server đã được tạo lại. Chạy lại lệnh `echo` cuối ở bước 2. |
| `Permission denied (publickey)` | Khoá trong secret không khớp với `authorized_keys`, hoặc bị thiếu dòng BEGIN/END. |
| `Khong thay file .env` | Server chưa được deploy tay lần đầu, hoặc `DEPLOY_DIR` sai. |

## Nền tảng khác (Fly.io, Railway, Render...)

Chạy được, vì app chỉ là một Docker image cộng PostgreSQL. Cần nhớ:

- **Chỉ chạy đúng 1 bản (instance).** Phòng chơi nằm trong RAM: nếu chạy 2 bản, người chơi có thể vào nhầm bản không có phòng của mình.
- **Tắt chế độ tự ngủ khi không có request** (auto stop / scale to zero), vì ngủ là mất hết phòng đang mở.
- **Đặt các biến môi trường:**
  - `APP_ENV=production`, `DATABASE_URL`, `ADMIN_TOKEN`;
  - `PUBLIC_URL=https://<domain-của-nền-tảng>`;
  - `TRUST_PROXY=true` (các nền tảng này đều có proxy đứng trước app).
- **Kiểm tra sức khoẻ:** cấu hình health check gọi `GET /healthz`. Nạp dữ liệu mẫu bằng lệnh `/seed`.
