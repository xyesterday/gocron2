# syntax=docker/dockerfile:1
FROM node:22-alpine AS web
WORKDIR /app/web/vue
COPY web/vue/package*.json ./
RUN npm ci --no-audit --no-fund
COPY web/vue ./
RUN npm run build

FROM golang:1.26-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# 前端构建产物通过 go:embed 内嵌进二进制
COPY --from=web /app/web/vue/dist/ web/public/
# 纯 Go (含 SQLite), 不需要 CGO, 因此可以直接静态编译
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/gocron2 ./cmd/gocron2 && \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/gocron2-node ./cmd/gocron2-node

FROM alpine:3.22
RUN apk add --no-cache bash tini ca-certificates tzdata
WORKDIR /app
COPY --from=builder /out/ bin/
# conf/ 存放配置与 SQLite 数据库文件, log/ 存放日志, 建议挂载为卷
VOLUME ["/app/conf", "/app/log"]
EXPOSE 5920 5921
ENTRYPOINT ["tini", "--"]
CMD ["sh", "-c", "./bin/gocron2-node -allow-root & exec ./bin/gocron2 web"]
