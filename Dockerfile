# syntax=docker/dockerfile:1
#
# 单镜像全栈构建：admin + user 两个 SPA 编译后由 go:embed 打进同一个二进制，
# 由同一个进程在同一端口（8080）提供服务。不再需要独立的前端容器与 nginx。
# FRONTEND_SOURCE=build（默认，本地独立构建）| prebuilt（CI 复用前置 frontend 任务已编译验证的 dist，消除二次重复编译）。
ARG FRONTEND_SOURCE=build

# ---- 阶段 1a：从源码构建两个前端（本地 docker build 默认路径，启用 pnpm store BuildKit 缓存） ----
FROM --platform=$BUILDPLATFORM node:24.11.1-alpine AS frontend-build

WORKDIR /src

ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0 \
    PNPM_HOME="/pnpm" \
    PATH="/pnpm:$PATH"
RUN corepack enable

# 先只拷 manifest，让依赖安装层能在源码变动时命中缓存
COPY frontend/admin/package.json frontend/admin/pnpm-lock.yaml ./admin/
COPY frontend/user/package.json  frontend/user/pnpm-lock.yaml  ./user/
RUN --mount=type=cache,id=maimen-pnpm-store,target=/pnpm/store \
    cd admin && pnpm install --frozen-lockfile --store-dir=/pnpm/store
RUN --mount=type=cache,id=maimen-pnpm-store,target=/pnpm/store \
    cd user  && pnpm install --frozen-lockfile --store-dir=/pnpm/store

COPY frontend/admin ./admin
COPY frontend/user  ./user

# admin 走 fullstack 模式：注入 __DJ_ADMIN_BASE__ 占位符，
# 后端启动时按 web.admin_path 替换，使同一份产物能挂到任意自定义前缀。
RUN cd admin && pnpm run build:fullstack
RUN cd user  && pnpm run build

# ---- 阶段 1b：CI 复用前置 frontend 任务已通过测试与构建的产物 ----
FROM scratch AS frontend-prebuilt
COPY .ci-frontend-dist/admin /src/admin/dist
COPY .ci-frontend-dist/user  /src/user/dist

FROM frontend-${FRONTEND_SOURCE} AS frontend

# ---- 阶段 2：构建内嵌前端的 Go 二进制（启用 Go mod + GOCACHE 增量编译缓存） ----
# 版本必须 >= go.mod 的 go 指令，官方镜像默认 GOTOOLCHAIN=local 不会自动拉取更高工具链。
FROM --platform=$BUILDPLATFORM golang:1.26.12-bookworm@sha256:3b99e9aac875be108f84977411858dff8155b1ee26f154a4c025139f7b3353ff AS builder

ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
ARG APP_VERSION=v1.0.0
RUN echo "Building for $TARGETOS/$TARGETARCH$TARGETVARIANT"

WORKDIR /src

ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN --mount=type=cache,id=maimen-gomod,target=/go/pkg/mod \
    go mod download

COPY . .

# go:embed 只能读取包目录内的文件，所以前端产物必须落到 internal/web/dist/ 下
COPY --from=frontend /src/admin/dist ./internal/web/dist/admin
COPY --from=frontend /src/user/dist  ./internal/web/dist/user

RUN --mount=type=cache,id=maimen-gomod,target=/go/pkg/mod \
    --mount=type=cache,id=maimen-gobuild,target=/root/.cache/go-build \
    set -eux; \
    export GOOS="$TARGETOS" GOARCH="$TARGETARCH"; \
    if [ "$TARGETARCH" = "arm" ] && [ -n "$TARGETVARIANT" ]; then export GOARM="${TARGETVARIANT#v}"; fi; \
    if [ "$TARGETARCH" = "amd64" ] && [ -n "$TARGETVARIANT" ]; then export GOAMD64="${TARGETVARIANT#v}"; fi; \
    go build -trimpath -tags release,fullstack -ldflags="-s -w -X github.com/dujiao-next/internal/version.Version=${APP_VERSION} -X github.com/dujiao-next/internal/version.BuildType=release" -o /out/dujiao-next ./cmd/server; \
    go build -trimpath -ldflags="-s -w" -o /out/payment-ops ./cmd/payment-ops

# ---- 阶段 3：运行时 ----
FROM alpine:latest

WORKDIR /app

RUN apk --no-cache add ca-certificates tzdata \
    && mkdir -p /app/db /app/uploads /app/logs

COPY --from=builder /out/dujiao-next /app/dujiao-next
COPY --from=builder /out/payment-ops /app/payment-ops
COPY config.yml.example /app/config.yml.example

EXPOSE 8080

CMD ["./dujiao-next"]
