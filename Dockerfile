# syntax=docker/dockerfile:1

# 1) 웹 UI 빌드 (플랫폼 무관한 정적 파일이라 빌드 머신 아키텍처에서 한 번만 실행)
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# 2) Go 서버 빌드 (CGO 불필요 → 대상 아키텍처로 교차 컴파일)
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS server
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/kube-dynamic-dns ./cmd/server

# 3) 실행 이미지
FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.source="https://github.com/gihwanJang/kube-dynamic-dns"
WORKDIR /app
COPY --from=server /out/kube-dynamic-dns /app/kube-dynamic-dns
ENV APP_ENV=prod \
    GIN_MODE=release \
    PORT=8080 \
    DATA_DIR=/data
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/kube-dynamic-dns"]
