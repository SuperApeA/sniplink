package service

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"sniplink/internal/cache"
	"sniplink/internal/config"
	"sniplink/internal/idgen"
	"sniplink/internal/model"
	"sniplink/internal/repository"
	"sniplink/internal/shortcode"
)

// newTestDB 用内存 SQLite 构造测试数据，避免依赖真实 MySQL。
// 注意：model.Link 的 gorm tag 含 MySQL 专属 collation，故手动建表而非 AutoMigrate；
// 只要列名与 model 字段的 snake_case 默认映射保持一致，运行时 CRUD 即可正常工作。
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	// TranslateError: true 让驱动把唯一约束冲突翻译成 gorm.ErrDuplicatedKey，
	// 与生产 main.go 配置保持一致，Shorten 的 ErrCodeTaken 映射才能生效。
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{TranslateError: true})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// 单连接，保证内存库在连接池复用期间不丢失
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	ddl := `CREATE TABLE links (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		code VARCHAR(16) NOT NULL UNIQUE,
		url VARCHAR(2048) NOT NULL,
		click_count BIGINT NOT NULL DEFAULT 0,
		enabled BOOLEAN NOT NULL DEFAULT 1,
		expires_at DATETIME,
		user_id BIGINT NOT NULL,
		created_at DATETIME NOT NULL,
		updated_at DATETIME NOT NULL
	);`
	if err := db.Exec(ddl).Error; err != nil {
		t.Fatalf("create table: %v", err)
	}
	return db
}

// newTestService 用「内存 SQLite + miniredis」构造真实依赖，供单元测试使用。
func newTestService(t *testing.T) (*LinkService, *repository.LinkRepo, *gorm.DB, func()) {
	t.Helper()
	db := newTestDB(t)
	repo := repository.NewLinkRepo(db)

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis 启动失败: %v", err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	linkCache := cache.NewLinkCache(rdb)
	guestQuota := cache.NewGuestQuota(rdb)
	gen := idgen.New(rdb, "test:idgen")
	cfg := &config.Config{
		Sniplink: config.SniplinkConfig{
			GuestDailyLimit:    5,
			ShortcodeAlphabet:  "qoBZD9v5zupji2YWX1aSOEb6QCNrmw8kfnGAtTgUJ0RI3PeV7lKhsyLx4MHFdc",
			ShortcodeMinLength: 6,
		},
		Redis: config.RedisConfig{
			CacheTTL:      time.Hour,
			EmptyCacheTTL: time.Minute,
		},
	}
	codec, err := shortcode.NewCodec(cfg.Sniplink.ShortcodeAlphabet, cfg.Sniplink.ShortcodeMinLength)
	if err != nil {
		t.Fatalf("NewCodec: %v", err)
	}
	svc := NewLinkService(repo, linkCache, guestQuota, gen, codec, cfg)
	cleanup := func() {
		svc.Close()
		_ = rdb.Close()
		mr.Close()
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	return svc, repo, db, cleanup
}

// ---------- 纯函数测试 ----------

func TestNormalizeURL(t *testing.T) {
	cases := []struct {
		in      string
		wantErr bool
	}{
		{"https://go.dev", false},
		{"http://example.com/path?q=1", false},
		{"http://localhost:8080/x", false},       // localhost 允许
		{"https://192.168.1.1/x", false},         // IP 允许
		{"https://abc", true},                    // 单标签主机名，公网不可访问
		{"https://abc.def", false},               // 两个标签视为合法域名
		{"", true},
		{"ftp://x.com", true}, // 非法 scheme
		{"go.dev", true},      // 无 scheme
		{"https://", true},    // 无 host
	}
	for _, c := range cases {
		_, err := normalizeURL(c.in)
		if (err != nil) != c.wantErr {
			t.Errorf("normalizeURL(%q): err=%v, wantErr=%v", c.in, err, c.wantErr)
		}
	}
}

func TestValidCustomCode(t *testing.T) {
	if err := validCustomCode("golang"); err != nil {
		t.Errorf("golang 应为合法: %v", err)
	}
	if err := validCustomCode("a_b-1"); err != nil {
		t.Errorf("a_b-1 应为合法: %v", err)
	}
	if err := validCustomCode("api"); err != ErrReservedCode {
		t.Errorf("api 应为保留字, got %v", err)
	}
	if err := validCustomCode("bad code"); err != ErrInvalidCode {
		t.Errorf("含空格应为非法, got %v", err)
	}
	if err := validCustomCode("a/b"); err != ErrInvalidCode {
		t.Errorf("含斜杠应为非法, got %v", err)
	}
}

// ---------- 业务方法测试 ----------

func TestShortenCustomCodeTaken(t *testing.T) {
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()
	db.Create(&model.Link{Code: "taken", URL: "https://a.com", UserID: 1})

	_, err := svc.Shorten(context.Background(), "https://b.com", "taken", 0, 1)
	if err != ErrCodeTaken {
		t.Fatalf("期望 ErrCodeTaken, 实际 %v", err)
	}
}

func TestShortenAutoGenerate(t *testing.T) {
	svc, _, _, cleanup := newTestService(t)
	defer cleanup()

	link, err := svc.Shorten(context.Background(), "https://go.dev", "", 0, 42)
	if err != nil {
		t.Fatalf("Shorten: %v", err)
	}
	if link.Code == "" {
		t.Fatal("生成的短码为空")
	}
	if link.UserID != 42 {
		t.Fatalf("UserID=%d", link.UserID)
	}
	if link.URL != "https://go.dev" {
		t.Fatalf("URL=%s", link.URL)
	}

	link2, err := svc.Shorten(context.Background(), "https://x.com", "", 0, 42)
	if err != nil {
		t.Fatalf("Shorten2: %v", err)
	}
	if link2.Code == link.Code {
		t.Fatal("两次自动生成应得到不同短码")
	}
}

func TestShortenInvalidURL(t *testing.T) {
	svc, _, _, cleanup := newTestService(t)
	defer cleanup()
	if _, err := svc.Shorten(context.Background(), "not-a-url", "", 0, 1); err != ErrInvalidURL {
		t.Fatalf("期望 ErrInvalidURL, 实际 %v", err)
	}
}

func TestResolveCacheAside(t *testing.T) {
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()
	db.Create(&model.Link{Code: "abc", URL: "https://target.com", UserID: 1})

	// 第一次：回源 DB
	u, err := svc.Resolve(context.Background(), "abc")
	if err != nil || u != "https://target.com" {
		t.Fatalf("resolve1: u=%q err=%v", u, err)
	}
	// 第二次：命中缓存
	u, err = svc.Resolve(context.Background(), "abc")
	if err != nil || u != "https://target.com" {
		t.Fatalf("resolve2(缓存): u=%q err=%v", u, err)
	}
}

func TestResolveNotFoundAndCachePenetration(t *testing.T) {
	svc, _, _, cleanup := newTestService(t)
	defer cleanup()

	if _, err := svc.Resolve(context.Background(), "nope"); err != ErrNotFound {
		t.Fatalf("期望 ErrNotFound, 实际 %v", err)
	}
	// 第二次应命中空值缓存，不再回源
	if _, err := svc.Resolve(context.Background(), "nope"); err != ErrNotFound {
		t.Fatalf("期望命中空值缓存 ErrNotFound, 实际 %v", err)
	}
}

func TestResolveExpired(t *testing.T) {
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()
	past := time.Now().Add(-time.Hour)
	db.Create(&model.Link{Code: "exp", URL: "https://x.com", UserID: 1, ExpiresAt: &past})

	if _, err := svc.Resolve(context.Background(), "exp"); err != ErrNotFound {
		t.Fatalf("过期短链应返回 ErrNotFound, 实际 %v", err)
	}
}

func TestGetUserLinks(t *testing.T) {
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()
	db.Create(&model.Link{Code: "a", UserID: 1})
	db.Create(&model.Link{Code: "b", UserID: 2})

	links, err := svc.GetUserLinks(context.Background(), 1)
	if err != nil {
		t.Fatalf("err %v", err)
	}
	if len(*links) != 1 {
		t.Fatalf("用户 1 应只有 1 条短链, 实际 %d", len(*links))
	}
}

func TestDelete(t *testing.T) {
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()
	db.Create(&model.Link{Code: "d", UserID: 1})

	if err := svc.Delete(context.Background(), "d"); err != nil {
		t.Fatalf("delete %v", err)
	}
	var cnt int64
	db.Model(&model.Link{}).Where("code = ?", "d").Count(&cnt)
	if cnt != 0 {
		t.Fatal("短链未被删除")
	}
}

// ---------- 启用/禁用测试 ----------

func TestShortenDefaultsEnabled(t *testing.T) {
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()

	link, err := svc.Shorten(context.Background(), "https://go.dev", "", 0, 1)
	if err != nil {
		t.Fatalf("shorten: %v", err)
	}
	var row model.Link
	if err := db.Where("code = ?", link.Code).First(&row).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if !row.Enabled {
		t.Fatal("新建短链应默认启用")
	}
}

func TestSetEnabledDisableAndEnable(t *testing.T) {
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()
	db.Create(&model.Link{Code: "t", URL: "https://x.com", UserID: 1})

	// 预热缓存,构造"缓存是热的"这一最不利场景
	if u, err := svc.Resolve(context.Background(), "t"); err != nil || u != "https://x.com" {
		t.Fatalf("预热: u=%q err=%v", u, err)
	}

	// 禁用后:即使缓存是热的,也必须立即不可跳转
	if err := svc.SetEnabled(context.Background(), "t", false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := svc.Resolve(context.Background(), "t"); err != ErrNotFound {
		t.Fatalf("禁用后应 ErrNotFound, 实际 %v", err)
	}

	// 禁用期间的 Resolve 会写入"不存在"空值标记;启用必须清掉它,跳转立即恢复
	if err := svc.SetEnabled(context.Background(), "t", true); err != nil {
		t.Fatalf("enable: %v", err)
	}
	u, err := svc.Resolve(context.Background(), "t")
	if err != nil || u != "https://x.com" {
		t.Fatalf("启用后应恢复跳转, u=%q err=%v", u, err)
	}
}

func TestSetEnabledIdempotent(t *testing.T) {
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()
	db.Create(&model.Link{Code: "same", URL: "https://x.com", UserID: 1})

	// 把已禁用的链接再禁一次:不能因 affected rows=0 而误报不存在
	if err := svc.SetEnabled(context.Background(), "same", false); err != nil {
		t.Fatalf("disable1: %v", err)
	}
	if err := svc.SetEnabled(context.Background(), "same", false); err != nil {
		t.Fatalf("disable2(重复禁用): %v", err)
	}
}

func TestSetEnabledNotFound(t *testing.T) {
	svc, _, _, cleanup := newTestService(t)
	defer cleanup()

	// 与 Delete 契约一致:不存在的短码返回 nil(存在性由 handler 先 Get 校验),
	// 这里只验证不会 panic、不会误报错误。
	if err := svc.SetEnabled(context.Background(), "ghost", true); err != nil {
		t.Fatalf("对不存在短码应返回 nil, 实际 %v", err)
	}
}

// ---------- 游客创建测试 ----------

func TestShortenGuest(t *testing.T) {
	svc, _, _, cleanup := newTestService(t)
	defer cleanup()

	link, err := svc.ShortenGuest(context.Background(), "https://go.dev", "1.1.1.1")
	if err != nil {
		t.Fatalf("ShortenGuest: %v", err)
	}
	if link.UserID != 0 {
		t.Fatalf("游客链接 user_id 应为 0, 实际 %d", link.UserID)
	}
	if link.Code == "" {
		t.Fatal("游客短码不应为空")
	}
	if link.ExpiresAt == nil {
		t.Fatal("游客链接应有强制有效期")
	}
	// 有效期应约等于 24 小时(允许 1 分钟的执行误差)
	remain := time.Until(*link.ExpiresAt)
	if remain > 24*time.Hour || remain < 24*time.Hour-time.Minute {
		t.Fatalf("有效期应约 24 小时, 实际 %v", remain)
	}
	if !link.Enabled {
		t.Fatal("游客链接应默认启用")
	}
}

func TestShortenGuestInvalidURL(t *testing.T) {
	svc, _, _, cleanup := newTestService(t)
	defer cleanup()

	if _, err := svc.ShortenGuest(context.Background(), "not-a-url", "1.1.1.1"); err != ErrInvalidURL {
		t.Fatalf("期望 ErrInvalidURL, 实际 %v", err)
	}
}

func TestShortenGuestDailyQuota(t *testing.T) {
	svc, _, _, cleanup := newTestService(t)
	defer cleanup()

	const ip = "9.9.9.9"
	// 前 5 次(配置额度)正常创建
	for i := 0; i < 5; i++ {
		if _, err := svc.ShortenGuest(context.Background(), "https://go.dev", ip); err != nil {
			t.Fatalf("第 %d 次应成功: %v", i+1, err)
		}
	}
	// 第 6 次超限
	if _, err := svc.ShortenGuest(context.Background(), "https://go.dev", ip); err != ErrGuestQuotaExceeded {
		t.Fatalf("第 6 次期望 ErrGuestQuotaExceeded, 实际 %v", err)
	}
	// 被拒绝的尝试同样占用额度:之后持续拒绝
	if _, err := svc.ShortenGuest(context.Background(), "https://go.dev", ip); err != ErrGuestQuotaExceeded {
		t.Fatalf("超限后应持续拒绝, 实际 %v", err)
	}
	// 其他 IP 额度独立,不受影响
	if _, err := svc.ShortenGuest(context.Background(), "https://go.dev", "8.8.8.8"); err != nil {
		t.Fatalf("其他 IP 应独立计数: %v", err)
	}
}

func TestShortenGuestQuotaFallback(t *testing.T) {
	svc, _, _, cleanup := newTestService(t)
	defer cleanup()

	// 模拟未配置(guest_daily_limit<=0):应回退到内置默认 5,而不是放开限制
	svc.cfg.Sniplink.GuestDailyLimit = 0

	const ip = "7.7.7.7"
	for i := 0; i < 5; i++ {
		if _, err := svc.ShortenGuest(context.Background(), "https://go.dev", ip); err != nil {
			t.Fatalf("回退额度内第 %d 次应成功: %v", i+1, err)
		}
	}
	if _, err := svc.ShortenGuest(context.Background(), "https://go.dev", ip); err != ErrGuestQuotaExceeded {
		t.Fatalf("回退额度超限应拒绝, 实际 %v", err)
	}
}
