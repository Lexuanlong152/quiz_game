APP     := api
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
TEST_DATABASE_URL ?= postgres://goapp:goapp@localhost:5432/goapp?sslmode=disable

.PHONY: help run build test test-db cover lint fmt tidy db-up db-down db-reset db-shell seed docker-build docker-run clean

help: ## Liệt kê các lệnh
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-14s %s\n", $$1, $$2}'

run: ## Chạy server ở chế độ dev (cần db-up trước)
	go run ./cmd/$(APP)

build: ## Build binary vào ./bin
	go build -ldflags "$(LDFLAGS)" -o bin/$(APP) ./cmd/$(APP)
	go build -o bin/seed ./cmd/seed

test: ## Chạy unit test (bỏ qua test cần database)
	go test -race -count=1 ./...

test-db: ## Chạy toàn bộ test, gồm cả test với PostgreSQL
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -race -count=1 ./...

cover: ## Test + báo cáo coverage HTML
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

lint: ## Chạy golangci-lint
	golangci-lint run ./...

fmt: ## Format code
	gofmt -w .

tidy: ## Dọn go.mod/go.sum
	go mod tidy

db-up: ## Bật PostgreSQL bằng Docker
	docker compose up -d --wait db

db-down: ## Tắt PostgreSQL (giữ dữ liệu)
	docker compose stop db

db-reset: ## XOÁ SẠCH dữ liệu và tạo lại database
	docker compose down -v db
	docker compose up -d --wait db

db-shell: ## Mở psql để gõ SQL trực tiếp
	docker compose exec db psql -U goapp -d goapp

seed: ## Nạp bộ câu hỏi mẫu
	go run ./cmd/seed

docker-build: ## Build Docker image
	docker build --build-arg VERSION=$(VERSION) -t goapp:$(VERSION) -t goapp:latest .

docker-run: ## Chạy cả app và database bằng docker compose
	docker compose up --build

clean: ## Xoá file build
	rm -rf bin coverage.out coverage.html
