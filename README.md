简体中文 | [English](README.en.md)
# sniplink
一个用 Go 语言编写的高并发 URL 短链服务项目‌。

[![Go Version](https://img.shields.io/badge/Go-1.22+-00ADD8?style=flat-square&logo=go)](https://go.dev)
[![Framework](https://img.shields.io/badge/Framework-Gin-008080?style=flat-square)](https://github.com/gin-gonic/gin)
[![ORM](https://img.shields.io/badge/ORM-GORM-1B9AAA?style=flat-square)](https://gorm.io)
[![Database](https://img.shields.io/badge/Database-MySQL-4479A1?style=flat-square&logo=mysql&logoColor=white)](https://www.mysql.com)
[![Cache](https://img.shields.io/badge/Cache-Redis-DC382D?style=flat-square&logo=redis&logoColor=white)](https://redis.io)
[![Deploy](https://img.shields.io/badge/Deploy-Docker-2496ED?style=flat-square&logo=docker&logoColor=white)](https://www.docker.com)

![首页](ui/index.png)

![短链生成](ui/links.png)

## 特性

- **短码生成**：Redis `INCR` 发号 + Sqids 混淆编码（字母表每次启动随机生成，短码不可预测、不可枚举），DB 唯一索引兜底，天然无冲突。
- **跳转缓存**：Cache-Aside 模式，配合空值缓存防止缓存穿透。
- **访问统计**：内存聚合 + 定时批量刷库，拒绝每次跳转写 DB，保证主链路性能。
- **工程化**：优雅关闭（Graceful Shutdown）、健康检查、动态限流、配置化驱动。
- **部署**：多阶段构建 Docker 镜像，极小体积，开箱即用。
- **多租户与鉴权**：基于 JWT 实现无状态用户认证，结合 Bcrypt 密码加盐哈希，保障用户账户安全。
- **数据隔离**：引入 UserID 外键索引，严格校验资源归属，彻底杜绝水平越权（IDOR）漏洞。
- **短链启停**：随时禁用/启用短链，禁用后跳转立即失效、可随时恢复；缓存双向同步失效，杜绝"禁用了还能跳"的窗口期。
- **游客临时短链**：免登录创建 24 小时有效的短链（`/guest.html`），按 IP 限流 + 每日配额（可配置），到期自动失效。
- **内置前端界面**：冷调瑞士极简风，含登录/控制台/链接库/游客创建四个页面，支持搜索筛选、启停管理、快捷复制与键盘快捷键。
- **标准化错误处理**：全局错误映射器（Error Mapper），将底层业务哨兵错误统一收敛为标准的 HTTP 状态码与结构化报错。

## 关键设计点

| 问题           | 方案                                                         |
| :------------- | :----------------------------------------------------------- |
| **短码生成**   | Redis `INCR` 发号器 + Sqids 混淆编码（字母表启动时随机生成），无碰撞重试压力且不可枚举 |
| **缓存穿透**   | 空值缓存（60s 过期）+ DB 唯一索引兜底                        |
| **跳转状态码** | 采用 **302** 临时重定向，便于精准统计点击量；若追求极致性能可换 301 |
| **访问统计**   | 内存 Channel 批量聚合，定时刷入 MySQL，避免行锁冲突          |
| **路由冲突**   | 短链走 Gin 的 `NoRoute` 兜底，API 走 `/api/v1` 显式注册，彻底避免通配符与静态路由冲突 |
| **短链启停**   | `enabled` 字段 + 缓存双向失效：禁用即删热缓存（跳转立即 404），启用即删"不存在"空值标记（立即恢复），无窗口期 |
| **游客防滥用** | 三层限流：组级全局令牌桶 → 按 IP 令牌桶（防突发）→ 每 IP 每日配额（Redis 原子计数，默认 5 条/天，可配置） |

## 架构

```text
客户端 ──> Gin ──> Service ──┬─> Redis (短码→长链缓存 + 发号器)
                             └─> MySQL (持久化)
```

## 项目目录结构

```text
sniplink/
├── cmd/server/             # 程序入口，依赖注入与生命周期管理
├── configs/                # 配置文件模板 (config.example.yaml)
├── internal/               # 内部业务逻辑（禁止外部 import）
│   ├── cache/              # Redis 缓存封装
│   ├── config/             # Viper 配置加载与解析
│   ├── handler/            # HTTP 控制器 (Gin) 与 统一错误映射
│   ├── idgen/              # 基于 Redis 的分布式发号器
│   ├── middleware/         # 限流、JWT 鉴权等全局中间件
│   ├── model/              # GORM 数据库模型 (User, Link)
│   ├── repository/         # MySQL 数据访问层 (DAO)
│   ├── router/             # 路由注册与装配 (区分公开与受保护路由)
│   ├── service/            # 核心业务逻辑与业务哨兵错误定义
│   └── utils/              # 通用工具包 (JWT 签发、Bcrypt 密码哈希)
├── scripts/                # 环境初始化与数据库迁移脚本 (setup_go_env.sh, migrate.sql)
├── test/                   # 项目测试
│   ├── benchmark/          # 压测脚本与报告
│   └── cloudflare-tunnel/  # 公网映射测试
├── web/                    # 前端静态资源 (登录页/控制台/链接库/游客创建页)
├── docker-compose.yml      # 本地开发中间件编排 (MySQL/Redis)
└── Makefile                # 自动化构建与运行脚本
```

## 快速开始

### 1. 开发环境初始化 (Ubuntu)

如果是全新的 Ubuntu 机器，一键初始化 Go 环境、国内代理及构建工具：

```bash
bash scripts/setup_go_env.sh
```

### 2. 启动依赖与运行服务

**部署前置：必须准备 `.env` 与 `configs/config.yaml`，二者缺一不可。**

```bash
cp .env.example .env                                 # 填写 MYSQL_PASSWORD 与 JWT_SECRET
cp configs/config.example.yaml configs/config.yaml   # 填写 DSN 中的数据库密码等
```

| 文件 | 作用 | 谁在消费 |
| :--- | :--- | :--- |
| `.env` | 敏感凭证：`MYSQL_PASSWORD`、`JWT_SECRET`（勿提交仓库） | `docker-compose.yml` 经 `env_file` 读取并拼接 `MYSQL_DSN`、`SNIPLINK_JWT_SECRET`；`make run` 启动前也会先加载 |
| `configs/config.yaml` | 主配置：监听地址、限流、默认有效期、日志等 | Viper 启动时硬性读取，**缺失进程直接退出**；Docker 构建时 `COPY configs` 打入镜像，运行时敏感项经环境变量覆盖 |

```make
make docker-up  # 启动 MySQL 和 Redis 容器
make migrate    # 初始化/升级表结构（重放 scripts/migrate.sql，幂等安全）
make run        # 启动 sniplink 服务 (依赖 go run)
```

*注：项目未启用 GORM `AutoMigrate`（以 `scripts/migrate.sql` 作为表结构的唯一事实来源）。新库执行 `make migrate` 建表；后续新增字段的 ALTER 与演示数据都会追加在该文件内，`make migrate` 可安全重放（`IF NOT EXISTS` / `INSERT IGNORE` 保证幂等）。*

### 3. 公网访问 (基于 Cloudflare Tunnel，免费，仅用于开发阶段测试)

本项目支持通过 Cloudflare Tunnel (内网穿透) 将本地服务快速暴露到公网，无需购买云服务器或公网 IP，即可拥有带 HTTPS 的真实域名。

**3.1 安装 cloudflared (通过 APT 源)**

推荐使用官方 APT 源安装，以保证后续能随系统自动更新，且具备签名校验（更安全）：

```bash
# 添加 Cloudflare 官方 GPG 签名密钥
sudo mkdir -p --mode=0755 /usr/share/keyrings
curl -fsSL https://pkg.cloudflare.com/cloudflare-public-v2.gpg | sudo tee /usr/share/keyrings/cloudflare-public-v2.gpg >/dev/null
# 添加 APT 软件源
echo 'deb [signed-by=/usr/share/keyrings/cloudflare-public-v2.gpg] https://pkg.cloudflare.com/cloudflared any main' | sudo tee /etc/apt/sources.list.d/cloudflared.list
# 更新源并安装
sudo apt-get update && sudo apt-get install -y cloudflared
```

**3.2 启动隧道**
确保你的 sniplink 服务 (`make run`) 正在 `8080` 端口运行，打开一个新的终端窗口，执行：

```
cloudflared tunnel --url http://localhost:8080
```

**3.3 获取公网地址**
终端会输出一段带有 `trycloudflare.com` 的地址，例如：

```
Your quick Tunnel has been created! Visit it at (it may take some time to be reachable):
https://petite-arnold-novel-mem.trycloudflare.com
```

**直接在浏览器访问该地址，即可在公网上体验你的短链服务！**
*注：由于演示环境使用的 Cloudflare 临时隧道域名较长，导致生成的短链在总长度上并不算‘短’。在生产环境中，只需将服务绑定到极短的自定义域名（如 a.cn）即可实现真正的极简短链。*
*这短链比长链还长，有些黑色幽默了，😄，不过只需自己去购买一个短域名绑定就好，生成的短链就是->'短域名/自定义名称'，这里可以参考bilibili的bt2.tv*
> **注意事项**：
>
> 1. **临时隧道**：`trycloudflare` 提供的是临时测试域名，每次重启 `cloudflared` 命令行，域名都会发生变化。
> 2. **保持在线**：只要你的本地电脑关机，或者关闭了 `cloudflared` 终端，公网链接就会立即失效。
> 3. **动态域名适配**：由于公网域名会变化，本项目前端 (`web/index.html`) 已采用 `window.location.origin` 动态拼接短链域名，后端 API 采用相对路径请求，实现了**无需修改任何代码**即可无缝适配公网部署。
> 4. **真实 IP 获取**：得益于 Gin 框架默认信任本地代理（`TrustedProxies`），当请求经由本地的 `cloudflared` 转发时，Gin 能自动从 HTTP 头的 `CF-Connecting-IP` 或 `X-Forwarded-For` 中提取出用户的真实公网 IP。这意味着后续如果要做基于 IP 的防刷限流，是可以直接精准定位到真实用户的。

### 4. 测试接口（本地）

**4.1. 用户注册**
```bash
curl -X POST http://localhost:8080/api/v1/register \
  -H "Content-Type: application/json" \
  -d '{"username": "admin", "password": "123456"}'
```
**4.2. 用户登录获取 Token**

```bash
curl -X POST http://localhost:8080/api/v1/login \
-H "Content-Type: application/json" \
-d '{"username": "admin", "password": "123456"}'
# 响应: {"token": "eyJhbG..."}
```

**4.3. 携带 Token 创建短链（受保护路由）**

```bash
curl -X POST http://localhost:8080/api/v1/links \
-H "Authorization: Bearer <你的Token>" \
-H "Content-Type: application/json" \
-d '{"url": "https://go.dev"}'
```

**4.4. 启用/禁用短链（受保护路由）**

```bash
curl -X PATCH http://localhost:8080/api/v1/links/<短码>/enabled \
-H "Authorization: Bearer <你的Token>" \
-H "Content-Type: application/json" \
-d '{"enabled": false}'
```

*禁用后跳转立即返回 404，可随时改回 `true` 恢复。*

**4.5. 列表查询与聚合概览（服务端分页）**

```bash
# 分页列表：status=all|active|disabled|expired；search 匹配短码/目标链接；sort=newest|clicks
curl "http://localhost:8080/api/v1/links/my_links?status=active&search=go&sort=clicks&page=1&page_size=10" \
-H "Authorization: Bearer <你的Token>"

# 聚合概览：标签计数 + 总点击 + 最受欢迎 TOP3
curl http://localhost:8080/api/v1/links/overview -H "Authorization: Bearer <你的Token>"
```

*说明：筛选/搜索/排序/分页全部在数据库层完成。`my_links` 返回 `{links, counts, total, page, page_size, total_pages}`；`counts` 为标签页计数（`all/active/disabled/expired`，语义与前端标签一致：expired 与 disabled 可能重叠）；概览接口额外返回 `clicks` 与 `top`。`page_size` 上限 100。*

**4.6. 游客创建临时短链（免登录，无需 Token）**

```bash
curl -X POST http://localhost:8080/api/v1/links/guest \
-H "Content-Type: application/json" \
-d '{"url": "https://go.dev"}'
```

*说明：固定 24 小时有效期、随机短码、归属 `user_id=0`（不出现在任何用户的 `my_links` 中），到期自动失效。防滥用：按 IP 限流（每分钟 3 次）+ 每 IP 每日配额（默认 5 条，`configs/config.yaml` 的 `sniplink.guest_daily_limit` 可调）。页面入口：`/guest.html`。*

**4.7. 测试跳转 (浏览器或 curl)：**
访问 `http://localhost:8080/golang`，将返回 `302 Found` 并跳转至 `https://go.dev`。

**4.8. 接口测试示例**

![短链创建与冲突检测](https://foruda.gitee.com/images/1792778841888796397/e7516498_7824773.png "image-20261023150610260.png")
![短链跳转测试](https://foruda.gitee.com/images/1792778876749411559/3d67d0a6_7824773.png "image-20261023150726460.png")

## 配置管理

本项目采用 **Viper** 进行配置管理：
1. `configs/config.yaml` 文件配置（本地开发）
2. **环境变量覆盖**（生产部署）

生产环境可通过注入环境变量动态替换配置（如 `MYSQL_DSN`, `REDIS_ADDR` 等），实现镜像复用与敏感信息隔离。

常用可调参数（`configs/config.yaml` 的 `sniplink:` 段，均支持环境变量覆盖）：

| 参数 | 说明 | 默认值 |
| :--- | :--- | :--- |
| `link_default_ttl` | 创建短链未指定有效期时的默认值 | `720h`（30 天） |
| `rate_limit_rps` / `rate_limit_burst` | API 路由组全局限流 | 800 / 1600 |
| `guest_daily_limit` | 游客每 IP 每日最多创建的短链条数（≤0 时回退内置默认 5） | 5 |

> 注：短码混淆字母表不进入配置——每次启动从 Base62 字符集随机洗牌生成（见 `internal/shortcode/codec.go`），短码不可预测、不可枚举，且无"密钥泄露"的攻击面。

## 性能压测 (Benchmark)

为了验证系统在高并发场景下的吞吐能力与稳定性，本项目使用 `wrk` 进行了多维度的压力测试，并针对不同并发数进行了瓶颈分析。

### 开发及压力测试环境

为了确保数据的真实性与可复现性，本次压测在本地 WSL2 虚拟化环境下进行：

| 组件           | 配置 / 版本信息                                           |
| :------------- | :-------------------------------------------------------- |
| **CPU**        | Intel(R) Core(TM) i5-8300H CPU @ 2.30GHz (WSL2 分配 4 核) |
| **内存**       | 7.8 GiB (WSL2 分配)                                       |
| **操作系统**   | Ubuntu 24.04.5 LTS                                        |
| **Linux 内核** | 6.18.33.2-microsoft-standard-WSL2                         |
| **Go 版本**    | go1.22.2 linux/amd64                                      |
| **Docker**     | Docker version 29.8.2                                     |
| **MySQL**      | MySQL 8.0.46 (Docker 部署)                                |
| **Redis**      | Redis server v=7.4.11 (Docker 部署)                       |
| **压测工具**   | wrk debian/4.1.0-4build2 (epoll)                          |

> **注**：受限于 WSL2 虚拟化网络转发开销（请求需经过 Windows 宿主机的 Hyper-V 虚拟交换机），以及测试机仅分配 4 核 CPU。在真实的物理 Linux 云服务器（如 8核16G）环境下，各项指标（QPS 与 P99 延迟）预计会显著提升。

### 测试场景与命令

* **测试接口**：短链跳转 (缓存命中场景) -> `GET http://localhost:8080/golang`
* **压测命令**：`wrk -t4 -c<并发数> -d10s --latency http://localhost:8080/golang`
* **参数说明**：4 个压测线程，持续 10 秒，开启延迟统计。

### 测试结果

通过调整不同并发连接数（`-c`），得出系统的吞吐量曲线如下：

| 并发数 (Connections) | 峰值 QPS (Req/Sec) | 平均延迟 (Avg Latency) | P99 延迟 (Tail Latency) | 系统状态与瓶颈表现                                          |
| :------------------: | :----------------: | :--------------------: | :---------------------: | :---------------------------------------------------------- |
|       **100**        |       9,260        |        11.51 ms        |        42.77 ms         | **表现极佳**，系统游刃有余。                                |
|       **200**        |     **9,811**      |        20.99 ms        |        61.23 ms         | **吞吐量巅峰**，QPS 逼近一万大关。                          |
|       **400**        |       9,595        |        42.47 ms        |        122.17 ms        | QPS 微降，P99 破 100ms，CPU 开始吃力。                      |
|       **800**        |       9,699        |        84.73 ms        |        257.76 ms        | 吞吐量依然坚挺，但长尾延迟明显，请求开始排队。              |
|       **1600**       |       9,425        |       173.23 ms        |        528.21 ms        | 达到硬件物理极限，P99 突破 500ms，出现少量 Socket Timeout。 |
> **注**：“测试详情及截图可查看 `sniplink/test/benchmark` 目录”


## 项目地址

- **GitHub**: [https://github.com/SuperApeA/sniplink](https://github.com/SuperApeA/sniplink)
- **Gitee**: [https://gitee.com/SupermusicA/sniplink](https://gitee.com/SupermusicA/sniplink)

## 关于作者

- **GitHub**: [@SuperApeA](https://github.com/SuperApeA)
- **Gitee**: [@SupermusicA](https://gitee.com/SupermusicA)

欢迎提交 Issue，如果这个项目对你有帮助，请给个 ⭐️ Star 支持一下！