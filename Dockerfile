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

# 替换 Alpine 软件源为阿里云镜像，并安装依赖
RUN sed -i 's/https:\/\/dl-cdn.alpinelinux.org/http:\/\/dl-cdn.alpinelinux.org/g' /etc/apk/repositories && \
    apk --no-cache add ca-certificates tzdata gettext

# 安装 CA 证书、时区数据
RUN apk --no-cache add ca-certificates tzdata
ENV TZ=Asia/Shanghai

WORKDIR /app/sniplink

# 拷贝二进制文件、配置文件和前端资源
COPY --from=builder /app/sniplink /app/sniplink/sniplink
COPY configs /app/sniplink/configs
COPY web /app/sniplink/web

EXPOSE 8080

# Exec 格式，让 sniplink GO 程序接管 PID 1
CMD ["./sniplink"]