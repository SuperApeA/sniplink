# ==========================================
# 第一阶段：编译 (Builder)
# ==========================================
FROM golang:1.22-alpine AS builder

WORKDIR /app

# 设置国内代理，加速依赖下载
ENV GOPROXY=https://goproxy.cn,direct

# 优化构建缓存：先拷贝 go.mod 和 go.sum，下载依赖
COPY go.mod go.sum ./
RUN go mod download

# 拷贝全部源码并编译
COPY . .
# 交叉编译，剥离调试信息，生成名为 sniplink 的二进制文件
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o sniplink ./cmd/server

# ==========================================
# 第二阶段：运行 (Runner)
# ==========================================
FROM alpine:latest

# 1. 替换国内镜像源、安装依赖并清理缓存一步完成
RUN sed -i 's/dl-cdn.alpinelinux.org/mirrors.aliyun.com/g' /etc/apk/repositories && \
    apk --no-cache add ca-certificates tzdata gettext

# 2. 设置时区
ENV TZ=Asia/Shanghai

WORKDIR /app/sniplink

# 3. 拷贝构建产物、配置与前端资源
COPY --from=builder /app/sniplink /app/sniplink/sniplink
COPY configs /app/sniplink/configs
COPY web /app/sniplink/web

EXPOSE 8080

# Exec 格式，让 sniplink GO 程序接管 PID 1
CMD ["./sniplink"]