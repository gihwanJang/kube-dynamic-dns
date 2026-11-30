# syntax=docker/dockerfile:1

# 1) Build the web UI (static files are platform independent, so build once on the build machine architecture)
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# 2) Build the Go server (no CGO, so cross-compile for the target architecture)
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS server
ARG TARGETOS TARGETARCH
# Release version embedded in the binary (reported by /healthz and the startup log)
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X kube-dynamic-dns/internal/version.Version=${VERSION}" \
    -o /out/kube-dynamic-dns ./cmd/server

# 3) Runtime image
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
