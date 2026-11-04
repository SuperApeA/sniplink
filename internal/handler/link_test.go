package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"sniplink/internal/cache"
	"sniplink/internal/config"
	"sniplink/internal/idgen"
	"sniplink/internal/model"
	"sniplink/internal/repository"
	"sniplink/internal/service"
	"sniplink/internal/shortcode"
)

// newTestDB 用内存 SQLite 构造测试数据（与 service 测试同款），避免依赖真实 MySQL。
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	// TranslateError: true 让驱动把唯一约束冲突翻译成 gorm.ErrDuplicatedKey，
	// 与生产 main.go 配置保持一致，service 层的 ErrCodeTaken 映射才能生效。
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{TranslateError: true})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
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

// newTestService 用「内存 SQLite + miniredis」构造真实依赖。
func newTestService(t *testing.T) (*service.LinkService, *repository.LinkRepo, *gorm.DB, func()) {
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
			ShortcodeAlphabet:  "qoBZD9v5zupji2YWX1aSOEb6QCNrmw8kfnGAtTgUJ0RI3PeV7lKhsyLx4MHFdc",
			ShortcodeMinLength: 6,
		},
		Redis: config.RedisConfig{CacheTTL: time.Hour, EmptyCacheTTL: time.Minute},
	}
	codec, err := shortcode.NewCodec(cfg.Sniplink.ShortcodeAlphabet, cfg.Sniplink.ShortcodeMinLength)
	if err != nil {
		t.Fatalf("NewCodec: %v", err)
	}
	svc := service.NewLinkService(repo, linkCache, guestQuota, gen, codec, cfg)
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

// ---------- Handler 测试 ----------

func TestCreateLink(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, _, _, cleanup := newTestService(t)
	defer cleanup()
	h := NewLinkHandler(svc, &config.Config{})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	body, _ := json.Marshal(map[string]string{"url": "https://go.dev", "custom_code": "golang"})
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("user_id", uint64(1))

	h.CreateLink(c)
	if w.Code != http.StatusCreated {
		t.Fatalf("期望 201, 实际 %d, body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Code     string `json:"code"`
		URL      string `json:"url"`
		ShortURL string `json:"short_url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if resp.Code != "golang" || resp.URL != "https://go.dev" || resp.ShortURL == "" {
		t.Fatalf("响应不符合预期: %+v", resp)
	}
}

func TestCreateLinkInvalidBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, _, _, cleanup := newTestService(t)
	defer cleanup()
	h := NewLinkHandler(svc, &config.Config{})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewReader([]byte("not-json")))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("user_id", uint64(1))

	h.CreateLink(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("期望 400, 实际 %d", w.Code)
	}
}

func TestGetLinkOwnership(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()
	db.Create(&model.Link{Code: "abc", URL: "https://x.com", UserID: 1, ClickCount: 5})
	h := NewLinkHandler(svc, &config.Config{})

	// 本人 → 200
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/links/abc", nil)
	c.Params = gin.Params{{Key: "code", Value: "abc"}}
	c.Set("user_id", uint64(1))
	h.GetLink(c)
	if w.Code != http.StatusOK {
		t.Fatalf("本人查询期望 200, 实际 %d", w.Code)
	}

	// 他人 → 403（越权防护）
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodGet, "/api/v1/links/abc", nil)
	c2.Params = gin.Params{{Key: "code", Value: "abc"}}
	c2.Set("user_id", uint64(2))
	h.GetLink(c2)
	if w2.Code != http.StatusForbidden {
		t.Fatalf("他人查询应被拒绝 403, 实际 %d", w2.Code)
	}
}

func TestDeleteLink(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()
	db.Create(&model.Link{Code: "d", UserID: 1})
	h := NewLinkHandler(svc, &config.Config{})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/v1/links/d", nil)
	c.Params = gin.Params{{Key: "code", Value: "d"}}
	c.Set("user_id", uint64(1))
	h.DeleteLink(c)

	if w.Code != http.StatusNoContent {
		t.Fatalf("期望 204, 实际 %d", w.Code)
	}
	var cnt int64
	db.Model(&model.Link{}).Where("code = ?", "d").Count(&cnt)
	if cnt != 0 {
		t.Fatal("短链未被删除")
	}
}

func TestGetUserLinksHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()
	for i := 0; i < 15; i++ {
		db.Create(&model.Link{Code: fmt.Sprintf("p%02d", i), URL: "https://x.com", UserID: 1})
	}
	h := NewLinkHandler(svc, &config.Config{})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/links/my_links?page=2&page_size=10", nil)
	c.Set("user_id", uint64(1))
	h.GetUserLinks(c)

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200, 实际 %d", w.Code)
	}

	// 新响应结构：links 为当前页切片，total/total_pages 为筛选后总数
	var resp struct {
		Links      []model.Link `json:"links"`
		Total      int64        `json:"total"`
		Page       int          `json:"page"`
		PageSize   int          `json:"page_size"`
		TotalPages int64        `json:"total_pages"`
		Counts     struct {
			All    int64 `json:"all"`
			Active int64 `json:"active"`
		} `json:"counts"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(resp.Links) != 10 || resp.Total != 15 || resp.Page != 2 || resp.TotalPages != 2 {
		t.Fatalf("分页不符: links=%d total=%d page=%d pages=%d", len(resp.Links), resp.Total, resp.Page, resp.TotalPages)
	}
	if resp.Counts.All != 15 {
		t.Fatalf("标签计数不符: %+v", resp.Counts)
	}

	// 非法参数回落默认：page=0&size=9999 → page=1, size 钳到 100（clamp 由 service 层负责）
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodGet, "/api/v1/links/my_links?page=abc&page_size=9999", nil)
	c2.Set("user_id", uint64(1))
	h.GetUserLinks(c2)

	var resp2 struct {
		Page     int `json:"page"`
		PageSize int `json:"page_size"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &resp2); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if resp2.Page != 1 || resp2.PageSize != 100 {
		t.Fatalf("非法参数应回落/钳制: page=%d size=%d", resp2.Page, resp2.PageSize)
	}
}

func TestGetOverviewHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()
	db.Create(&model.Link{Code: "aa", URL: "https://a.com", UserID: 1, ClickCount: 5, Enabled: true})
	db.Create(&model.Link{Code: "bb", URL: "https://b.com", UserID: 1, ClickCount: 9, Enabled: false})
	h := NewLinkHandler(svc, &config.Config{})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/links/overview", nil)
	c.Set("user_id", uint64(1))
	h.GetOverview(c)

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200, 实际 %d", w.Code)
	}
	var resp struct {
		All    int64          `json:"all"`
		Clicks int64          `json:"clicks"`
		Top    []model.Link   `json:"top"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if resp.All != 2 || resp.Clicks != 14 || len(resp.Top) != 2 || resp.Top[0].ClickCount != 9 {
		t.Fatalf("概览不符: %+v", resp)
	}
}

func TestHandleShort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc, _, db, cleanup := newTestService(t)
	defer cleanup()
	db.Create(&model.Link{Code: "go", URL: "https://go.dev", UserID: 1})
	h := NewLinkHandler(svc, &config.Config{})

	// 命中 → 302 跳转
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/go", nil)
	h.HandleShort(c)
	if w.Code != http.StatusFound {
		t.Fatalf("期望 302, 实际 %d", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "https://go.dev" {
		t.Fatalf("Location 应为 https://go.dev, 实际 %s", loc)
	}

	// 未命中 → 404
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodGet, "/missing", nil)
	h.HandleShort(c2)
	if w2.Code != http.StatusNotFound {
		t.Fatalf("期望 404, 实际 %d", w2.Code)
	}
}

func TestCreateLinkDefaultTTLAndPermanent(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name       string
		cfgTTL     time.Duration
		expireIn   int64
		wantExpiry bool
	}{
		{"默认配置30天生效", 30 * 24 * time.Hour, 0, true},
		{"显式永久(-1)", 30 * 24 * time.Hour, -1, false},
		{"配置为0则默认永久", 0, 0, false},
		{"显式7天", 30 * 24 * time.Hour, 7 * 86400, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _, cleanup := newTestService(t)
			defer cleanup()
			cfg := &config.Config{Sniplink: config.SniplinkConfig{LinkDefaultTTL: tc.cfgTTL}}
			h := NewLinkHandler(svc, cfg)

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			body, _ := json.Marshal(map[string]interface{}{"url": "https://go.dev", "expire_in": tc.expireIn})
			c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/links", bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set("user_id", uint64(1))
			h.CreateLink(c)

			if w.Code != http.StatusCreated {
				t.Fatalf("期望 201, 实际 %d, body=%s", w.Code, w.Body.String())
			}
			var resp struct {
				ExpiresAt *time.Time `json:"expires_at"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("解析响应失败: %v", err)
			}
			if (resp.ExpiresAt != nil) != tc.wantExpiry {
				t.Fatalf("expiry 期望=%v, 实际=%v (body=%s)", tc.wantExpiry, resp.ExpiresAt != nil, w.Body.String())
			}
		})
	}
}
