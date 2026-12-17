package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"sniplink/internal/cache"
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
	return newTestServiceWithQuota(t, 5)
}

// newTestServiceWithQuota 与 newTestService 相同，但可指定游客每日配额上限。
// 配额上限在构造 GuestQuota 时归一化（<=0 回退默认值），因此边界用例需要从这里注入。
func newTestServiceWithQuota(t *testing.T, guestDailyLimit int) (*LinkService, *repository.LinkRepo, *gorm.DB, func()) {
	t.Helper()
	db := newTestDB(t)
	repo := repository.NewLinkRepo(db)

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis 启动失败: %v", err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	linkCache := cache.NewLinkCache(rdb, time.Hour, time.Minute)
	guestQuota := cache.NewGuestQuota(rdb, guestDailyLimit)
	gen := idgen.New(rdb)
	codec := shortcode.NewCodec()
	svc := NewLinkService(repo, linkCache, guestQuota, gen, codec)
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
		{"http://localhost:8080/x", false}, // localhost 允许（本地调试）
		{"https://abc", true},              // 单标签主机名，公网不可访问
		{"https://abc.def", false},         // 两个标签视为合法域名
		{"", true},
		{"ftp://x.com", true}, // 非法 scheme
		{"go.dev", true},      // 无 scheme
		{"https://", true},    // 无 host

		// ---- 危险目标拦截（防短链成为打访客内网的跳板）----
		{"https://192.168.1.1/admin", true},                  // RFC1918 私网
		{"http://10.0.0.5/x", true},                          // 私网 A 段
		{"http://172.16.0.1/x", true},                        // 私网 B 段
		{"http://127.0.0.1:6379/x", true},                    // 回环
		{"http://169.254.169.254/latest/meta-data", true},    // 链路本地（云厂商 metadata）
		{"http://0.0.0.0/x", true},                           // 未指定地址
		{"http://100.64.1.1/x", true},                        // CGNAT
		{"http://[::1]/x", true},                             // IPv6 回环
		{"http://[::ffff:192.168.1.1]/x", true},              // IPv4-mapped 私网
		{"http://3232235777/x", true},                        // 十进制 IP 混淆（=192.168.1.1）
		{"https://printer.local/x", true},                    // 特殊后缀
		{"https://svc.internal/x", true},                     // 特殊后缀
		{"https://nas.lan/x", true},                          // 特殊后缀
		// 已知边界：域名型目标（127.0.0.1.nip.io 解析到回环）字符串层放行——
		// 创建时不做 DNS 解析（TOCTOU + 双方视角不一致），严防需跳转层判定
		{"https://127.0.0.1.nip.io/x", false},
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

func TestGetUserLinksPage(t *testing.T) {
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()

	// 造混合数据：用户1 有 有效/停用/过期 三种状态 + 不同点击数
	now := time.Now()
	past := now.Add(-24 * time.Hour)
	future := now.Add(24 * time.Hour)
	db.Create(&model.Link{Code: "aa", URL: "https://a.com", UserID: 1, ClickCount: 5, Enabled: true, ExpiresAt: &future})
	// Enabled 带 gorm:"default:true"，Create 时零值 false 会被数据库默认值覆盖，
	// 直接写 Enabled:false 入库仍是 true。要造"停用"状态必须建完再 Update。
	bb := &model.Link{Code: "bb", URL: "https://b.com", UserID: 1, ClickCount: 9}
	db.Create(bb)
	db.Model(bb).Update("enabled", false)
	db.Create(&model.Link{Code: "cc", URL: "https://c.com", UserID: 1, ClickCount: 7, Enabled: true, ExpiresAt: &past})
	db.Create(&model.Link{Code: "dd", URL: "https://d.com", UserID: 2})
	ctx := context.Background()

	// 1. 全量分页：3 条，第一页 2 条
	res, err := svc.GetUserLinksPage(ctx, 1, ListParams{Page: 1, PageSize: 2})
	if err != nil {
		t.Fatalf("err %v", err)
	}
	if len(res.Links) != 2 || res.Total != 3 || res.TotalPages != 2 {
		t.Fatalf("全量分页不符: links=%d total=%d pages=%d", len(res.Links), res.Total, res.TotalPages)
	}
	if res.Counts.AllCount != 3 || res.Counts.ActiveCount != 1 || res.Counts.DisabledCount != 1 || res.Counts.ExpiredCount != 1 {
		t.Fatalf("标签计数不符: %+v", res.Counts)
	}
	// 默认 newest 排序：第一页应是 cc/cc? created_at 相同——用点击排序验证更可靠，这里验证排序键存在即可

	// 2. 状态筛选
	res, err = svc.GetUserLinksPage(ctx, 1, ListParams{Status: "disabled", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("err %v", err)
	}
	if res.Total != 1 || len(res.Links) != 1 || res.Links[0].Code != "bb" {
		t.Fatalf("disabled 筛选不符: total=%d %+v", res.Total, res.Links)
	}

	res, err = svc.GetUserLinksPage(ctx, 1, ListParams{Status: "expired", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("err %v", err)
	}
	if res.Total != 1 || res.Links[0].Code != "cc" {
		t.Fatalf("expired 筛选不符: total=%d", res.Total)
	}

	// 3. 搜索（匹配 code 子串）
	res, err = svc.GetUserLinksPage(ctx, 1, ListParams{Search: "aa", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("err %v", err)
	}
	if res.Total != 1 || res.Links[0].Code != "aa" {
		t.Fatalf("搜索不符: total=%d", res.Total)
	}

	// 4. 点击排序
	res, err = svc.GetUserLinksPage(ctx, 1, ListParams{Sort: "clicks", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("err %v", err)
	}
	if len(res.Links) != 3 || res.Links[0].ClickCount != 9 || res.Links[1].ClickCount != 7 || res.Links[2].ClickCount != 5 {
		t.Fatalf("clicks 排序不符: %+v", res.Links)
	}

	// 5. 参数钳制：page=0/size=999 → page=1, size=100（内含数据仍正确）
	res, err = svc.GetUserLinksPage(ctx, 1, ListParams{Page: 0, PageSize: 999})
	if err != nil {
		t.Fatalf("err %v", err)
	}
	if res.Page != 1 || res.PageSize != 100 || res.TotalPages != 1 {
		t.Fatalf("参数钳制不符: page=%d size=%d pages=%d", res.Page, res.PageSize, res.TotalPages)
	}

	// 6. 用户隔离：用户 2 只有 dd
	res, err = svc.GetUserLinksPage(ctx, 2, ListParams{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("err %v", err)
	}
	if res.Total != 1 || res.Links[0].Code != "dd" {
		t.Fatalf("用户隔离不符: total=%d", res.Total)
	}
}

func TestGetUserOverview(t *testing.T) {
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()

	db.Create(&model.Link{Code: "aa", URL: "https://a.com", UserID: 1, ClickCount: 5, Enabled: true})
	// 同上：停用状态无法用 Create 写入（default:true 会覆盖零值）。
	bb := &model.Link{Code: "bb", URL: "https://b.com", UserID: 1, ClickCount: 9}
	db.Create(bb)
	db.Model(bb).Update("enabled", false)

	overview, err := svc.GetUserOverview(context.Background(), 1)
	if err != nil {
		t.Fatalf("err %v", err)
	}
	if overview.AllCount != 2 || overview.ActiveCount != 1 || overview.DisabledCount != 1 {
		t.Fatalf("概览计数不符: %+v", overview)
	}
	if overview.ClicksSum != 14 {
		t.Fatalf("总点击不符: %d", overview.ClicksSum)
	}
	if len(overview.Top) != 2 || overview.Top[0].ClickCount != 9 {
		t.Fatalf("Top 榜不符: %+v", overview.Top)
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

func TestShortenGuestForbiddenTarget(t *testing.T) {
	svc, _, _, cleanup := newTestService(t)
	defer cleanup()

	// 私网目标：游客路径同样拦截，且不消耗每日配额（校验失败在配额扣减之前）
	if _, err := svc.ShortenGuest(context.Background(), "http://192.168.1.1/admin", "1.1.1.1"); !errors.Is(err, ErrForbiddenTarget) {
		t.Fatalf("私网目标应返回 ErrForbiddenTarget, 实际 %v", err)
	}

	// 登录用户路径同样拦截
	if _, err := svc.Shorten(context.Background(), "http://[::ffff:10.0.0.1]/x", "", time.Hour, 1); !errors.Is(err, ErrForbiddenTarget) {
		t.Fatalf("登录用户私网目标应返回 ErrForbiddenTarget, 实际 %v", err)
	}

	// 配额未被消耗：同 IP 仍可正常创建
	if _, err := svc.ShortenGuest(context.Background(), "https://go.dev", "1.1.1.1"); err != nil {
		t.Fatalf("拦截不应消耗配额, 实际 %v", err)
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
	// 模拟未配置(guest_daily_limit<=0):应在构造 GuestQuota 时回退到内置默认 5,
	// 而不是放开限制。
	svc, _, _, cleanup := newTestServiceWithQuota(t, 0)
	defer cleanup()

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
