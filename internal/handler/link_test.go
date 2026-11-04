package handler

import (
	"bytes"
	"encoding/json"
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
	db.Create(&model.Link{Code: "a", UserID: 1})
	db.Create(&model.Link{Code: "b", UserID: 1})
	h := NewLinkHandler(svc, &config.Config{})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/links/my_links", nil)
	c.Set("user_id", uint64(1))
	h.GetUserLinks(c)

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200, 实际 %d", w.Code)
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
