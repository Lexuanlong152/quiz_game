# syntax=docker/dockerfile:1

# ---- Build stage ----
FROM golang:1.27-alpine AS build
WORKDIR /src

# Tải dependency trước, để Docker cache lại bước này khi chỉ sửa code.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w" -o /out/seed ./cmd/seed

# ---- Runtime stage ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /out/seed /
ENV APP_ENV=production HTTP_ADDR=:8080
EXPOSE 8080
USER nonroot:nonroot
# Docker định kỳ gọi lệnh này; app không trả lời (hoặc mất database) thì container bị đánh dấu "unhealthy".
HEALTHCHECK --interval=10s --timeout=5s --start-period=10s --retries=3 CMD ["/api", "healthcheck"]
ENTRYPOINT ["/api"]
