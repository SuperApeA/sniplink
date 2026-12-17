.PHONY: help run build test bench clean tidy migrate docker-up docker-down docker-all-up docker-all-down docker-logs docker-clean build-linux

# 默认显示帮助信息
default: help

# 显示帮助菜单
help:
	@echo "sniplink 项目常用指令："
	@echo "  make restart         - 快速重启应用（热更新代码）"
	@echo "  make tidy            - 整理依赖并格式化代码"
	@echo "  make migrate         - 执行数据库迁移（建表/升级/种子，幂等可重放）"
	@echo "  make run             - 本地运行服务 (需先 make docker-up 启动中间件)"
	@echo "  make test            - 运行单元测试并输出覆盖率"
	@echo "  make build           - 编译当前系统的二进制文件"
	@echo "  make build-linux     - 编译 Linux 生产环境二进制文件 (交叉编译+瘦身)"
	@echo "  make docker-up       - 仅启动本地开发所需的 MySQL/Redis 容器"
	@echo "  make docker-down     - 停止本地开发的 MySQL/Redis 容器"
	@echo "  make docker-all-up   - 一键构建并启动整个项目 (Go+MySQL+Redis 全容器化)"
	@echo "  make docker-all-down - 停止并移除整个项目的容器和网络"
	@echo "  make docker-logs     - 查看 app 容器日志"
	@echo "  make docker-clean    - 彻底清理容器、网络和数据卷 (⚠️清空数据库)"

# 快速重启应用（热更新代码）
restart:
	docker compose up -d --build app
	@echo "✅ 项目已启动，请访问 http://localhost:8080"

# 开发时运行（本地跑代码，自动加载 .env 文件）
run:
	set -a && . ./.env && set +a && go run ./cmd/server

# 整理依赖并格式化代码
tidy:
	go mod tidy
	go fmt ./...

# 执行数据库迁移：新库建表 / 存量库升级 / 幂等种子，可安全重放
# （利用容器内自带的 MYSQL_ROOT_PASSWORD 环境变量，无需明文密码）
migrate:
	docker exec -i sniplink-mysql sh -c 'exec mysql -uroot -p"$$MYSQL_ROOT_PASSWORD" sniplink' < scripts/migrate.sql

# 编译当前系统二进制文件
build:
	go build -o sniplink ./cmd/server

# 编译 Linux 可执行文件（用于生产部署）
build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o sniplink-linux ./cmd/server

# 跑测试并输出覆盖率
test:
	go test -v -cover ./...

# 跑性能压测
bench:
	@echo "开始压测跳转接口 http://localhost:8080/golang ..."
	wrk -t4 -c100 -d10s --latency http://localhost:8080/golang

# ================= Docker 开发指令 =================
# 仅启动基础依赖 (MySQL 和 Redis)，供本地开发时使用
docker-up:
	docker compose up -d mysql redis

# 停止基础依赖
docker-down:
	docker compose stop mysql redis

# ================= Docker 全容器指令 =================
# 一键构建并启动所有服务 (Go + MySQL + Redis)
docker-all-up:
	docker compose up -d --build
	@echo "✅ 项目已启动，请访问 http://localhost:8080"

# 停止并移除所有服务
docker-all-down:
	docker compose down

# 查看 app 容器日志
docker-logs:
	docker compose logs -f app

# 彻底清理（包含数据卷，警告：会清空数据库数据）
docker-clean:
	docker compose down -v
	@echo "🧹 已彻底清理容器、网络及数据卷"

# 清理本地编译产物
clean:
	rm -f sniplink sniplink-linux
