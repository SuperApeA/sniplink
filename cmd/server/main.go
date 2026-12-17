package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	"sniplink/internal/cache"
	"sniplink/internal/config"
	"sniplink/internal/handler"
	"sniplink/internal/idgen"
	"sniplink/internal/repository"
	"sniplink/internal/router"
	"sniplink/internal/service"
	"sniplink/internal/shortcode"
)

func main() {
	// 1. 加载配置
	cfg := config.Load()

	// 2. 初始化基础设施
	db := initMySQL(cfg)
	rdb := initRedis(cfg)

	// 3. 组装依赖。按依赖方向分层：仓储 → 缓存/发号 → 领域服务 → HTTP 处理器
	linkRepo := repository.NewLinkRepo(db)
	userRepo := repository.NewUserRepo(db)

	linkCache := cache.NewLinkCache(rdb, cfg.Redis.CacheTTL, cfg.Redis.EmptyCacheTTL)
	guestQuota := cache.NewGuestQuota(rdb, cfg.Sniplink.GuestDailyLimit)
	gen := idgen.New(rdb)
	codec := shortcode.NewCodec() // 字母表每次启动随机生成，短码不可预测、不可枚举

	// 邮箱验证码：发信器可由配置缺省关闭（SMTP 未配置时 mailReady=false，注册不可用但服务照常启动），
	// 验证码存储始终可用（不依赖 SMTP，便于日后改为"账号已有邮箱时只校验不发信"）。
	mailer, mailReady := handler.MailerFromConfig(cfg)
	if !mailReady {
		log.Println("smtp not configured: email verification code is disabled")
	}
	emailCodes := cache.NewEmailCodeStore(rdb, 10*time.Minute, 60*time.Second, 10)
	// 令牌吊销：改密后让旧 JWT 立即失效。标记的存活时间取 JWT 有效期，
	// 窗口一过标记自动过期，不需要任何清理任务。
	tokenRevoker := cache.NewTokenRevoker(rdb, cfg.Sniplink.JwtExpirationTime)

	linkSvc := service.NewLinkService(linkRepo, linkCache, guestQuota, gen, codec)
	authSvc := service.NewAuthService(userRepo, emailCodes, mailer, tokenRevoker)

	userHandler := handler.NewAuthHandler(authSvc, cfg, mailReady)
	linkHandle := handler.NewLinkHandler(linkSvc, cfg)
	ginRouter := router.Setup(cfg, linkHandle, userHandler, tokenRevoker)

	// 4. 构造 HTTP Server
	srv := &http.Server{
		Addr:              cfg.Sniplink.Addr,
		Handler:           ginRouter,
		ReadHeaderTimeout: cfg.Sniplink.ReadHeaderTimeout,
	}

	// 5. 后台启动监听
	go runServer(srv)

	// 6. 阻塞等待退出信号，并执行优雅关闭
	gracefulShutdown(srv, linkSvc, db, rdb)

	log.Println("bye")
}

// initMySQL 初始化数据库连接
func initMySQL(cfg *config.Config) *gorm.DB {
	db, err := gorm.Open(mysql.Open(cfg.MySQL.DSN), &gorm.Config{
		Logger:         logger.Default.LogMode(logger.Warn),
		TranslateError: true,
		NamingStrategy: schema.NamingStrategy{
			SingularTable: true, // 关键点：强制使用单数表名，model的蛇形命名就是表名
		},
	})
	if err != nil {
		log.Fatalf("connect mysql failed: %v", err)
	}
	return db
}

// initRedis 初始化 Redis 客户端
func initRedis(cfg *config.Config) *redis.Client {
	rdb := redis.NewClient(&redis.Options{
		Addr:         cfg.Redis.Addr,
		Password:     cfg.Redis.Password,
		DB:           cfg.Redis.DB,
		PoolSize:     cfg.Redis.PoolSize,
		MinIdleConns: cfg.Redis.MinIdleConns,
		DialTimeout:  cfg.Redis.DialTimeout,
		ReadTimeout:  cfg.Redis.ReadTimeout,
		WriteTimeout: cfg.Redis.WriteTimeout,
		PoolTimeout:  cfg.Redis.PoolTimeout,
	})

	pingCtx, pingCancel := context.WithTimeout(context.Background(), cfg.Redis.PingTimeout)
	defer pingCancel()

	if err := rdb.Ping(pingCtx).Err(); err != nil {
		log.Fatalf("connect redis failed: %v", err)
	}
	return rdb
}

// runServer 在独立协程中启动 HTTP 服务
func runServer(srv *http.Server) {
	log.Printf("sniplink server listening on %s", srv.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("listen: %v", err)
	}
}

// gracefulShutdown 处理系统信号并优雅关闭资源。
// 关闭顺序不可调换：先断 HTTP，再停业务后台任务，最后关连接池。
func gracefulShutdown(srv *http.Server, linkSvc *service.LinkService, db *gorm.DB, rdb *redis.Client) {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("shutting down...")

	// 1. 优雅关闭 HTTP 服务 (给正在处理的请求 10 秒钟)
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown error: %v", err)
		if errors.Is(err, context.DeadlineExceeded) {
			log.Println("shutdown timeout, forcing close")
		}
		// Shutdown 只负责"等"：超时或出错时仍有连接活着，这里强制断开。
		// 正常关闭走不到这里——err == nil 意味着所有连接已自行结束。
		_ = srv.Close()
	}

	// 2. 停止业务后台任务。LinkService 的统计 worker 退出前会把缓冲的点击刷进数据库，
	//    必须早于 DB 关闭——反过来的话，停机瞬间最后一批统计会打到已关闭的连接上。
	//    放在 srv.Shutdown 之后也保证不会再有新的 recordClick 进来，排空的是完整一批。
	linkSvc.Close()

	// 3. 关闭底层连接池 (注意顺序：先关 HTTP 再关服务再关 DB/Redis)
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
	_ = rdb.Close()
}
