#!/usr/bin/env bash
# Chạy TRÊN SERVER, do GitHub Actions gọi qua SSH (xem job "deploy" trong .github/workflows/ci.yml).
# Cách dùng: remote-deploy.sh <image>, ví dụ: remote-deploy.sh ghcr.io/ten/quiz_game:abc123
# Mật khẩu đăng nhập ghcr.io đọc từ stdin (không truyền qua tham số, để không lộ trong danh sách tiến trình).
set -euo pipefail

image="${1:?Thieu ten image}"
cd "$(dirname "$0")/.."   # thư mục chứa docker-compose.prod.yml và .env

if [ ! -f .env ]; then
  echo "Khong thay file .env trong $(pwd). Hay deploy tay lan dau theo docs/DEPLOY.md." >&2
  exit 1
fi

compose() { docker compose -f docker-compose.prod.yml "$@"; }

docker login ghcr.io -u "${GHCR_USER:-github}" --password-stdin
trap 'docker logout ghcr.io >/dev/null' EXIT

# Ghi image mới vào .env, để các lệnh "docker compose" chạy tay sau này cũng dùng đúng bản này.
sed -i -e '/^API_IMAGE=/d' -e '$a\' .env   # xoá dòng cũ, thêm xuống dòng cuối file nếu thiếu
echo "API_IMAGE=${image}" >> .env

compose pull api
compose up -d --no-build --wait
compose exec -T caddy caddy reload --config /etc/caddy/Caddyfile   # áp dụng Caddyfile mới (nếu có sửa)
compose run --rm -T --entrypoint /seed api   # nạp câu hỏi mẫu mới (nếu có); chạy lại không bị trùng
docker image prune -af >/dev/null         # xoá các bản image cũ không còn container nào dùng, tránh đầy ổ cứng
compose ps
