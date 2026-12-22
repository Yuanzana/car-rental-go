# 构建阶段：镜像固定到受维护的 Go 版本并锁定摘要；go.mod 声明 go 1.24.0 以兼容该镜像。
FROM docker.m.daocloud.io/library/golang:1.24-bookworm@sha256:1a6d4452c65dea36aac2e2d606b01b4a029ec90cc1ae53890540ce6173ea77ac AS build
ENV CGO_ENABLED=0 GOPROXY=https://goproxy.cn,direct GOSUMDB=sum.golang.google.cn GOTOOLCHAIN=local
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker \
 && go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate

# 运行阶段：非 root 用户运行；时区 Asia/Shanghai
FROM docker.m.daocloud.io/library/debian@sha256:8fc23199a66929a35c183c2592c022cd5a99f07fd512fc0e1b9cee4b7329fe2c
ENV TZ=Asia/Shanghai
RUN groupadd --system app && useradd --system --gid app --no-create-home --shell /usr/sbin/nologin app \
    && mkdir -p /app/data/uploads \
    && chown -R app:app /app
WORKDIR /app
COPY --from=build --chown=app:app /out/api /app/api
COPY --from=build --chown=app:app /out/worker /app/worker
COPY --from=build --chown=app:app /out/migrate /app/migrate
USER app
ENTRYPOINT ["/app/api"]
