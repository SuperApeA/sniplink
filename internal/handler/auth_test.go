package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"sniplink/internal/cache"
	"sniplink/internal/repository"
	"sniplink/internal/service"
)

// newAuthHandlerForTest 用内存 SQLite + miniredis 构造 AuthHandler，
// 只覆盖不依赖真实 MySQL/Redis 的读接口。
func newAuthHandlerForTest(t *testing.T, domains []string) *AuthHandler {
	t.Helper()

	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	ddl := `CREATE TABLE users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username VARCHAR(50) NOT NULL UNIQUE,
		email VARCHAR(255) DEFAULT NULL UNIQUE,
		email_verified_at DATETIME DEFAULT NULL,
		password_hash VARCHAR(255) NOT NULL,
		created_at DATETIME NOT NULL
	);`
	if err := db.Exec(ddl).Error; err != nil {
		t.Fatalf("create table: %v", err)
	}

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	codes := cache.NewEmailCodeStore(rdb, 10*time.Minute, time.Minute, 10)
	svc := service.NewAuthService(repository.NewUserRepo(db), codes, nil, nil, domains)
	return &AuthHandler{auth: svc}
}

func TestListEmailDomains(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name    string
		domains []string
		wantLen int
	}{
		{"配置了白名单", []string{"qq.com", "163.com"}, 2},
		{"未配置白名单", nil, 0},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newAuthHandlerForTest(t, c.domains)

			w := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(w)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/email/domains", nil)

			h.ListEmailDomains(ctx)

			if w.Code != http.StatusOK {
				t.Fatalf("期望 200, 实际 %d", w.Code)
			}

			var resp struct {
				Domains []string `json:"domains"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("解析响应失败: %v", err)
			}
			if len(resp.Domains) != c.wantLen {
				t.Fatalf("域名数量不符: 期望 %d, 实际 %v", c.wantLen, resp.Domains)
			}

			// 未配置时必须是空数组而不是 null：
			// 前端只判断 length，null 会让"是否限制"的判断落进 TypeError。
			if c.wantLen == 0 && !strings.Contains(w.Body.String(), `"domains":[]`) {
				t.Fatalf("未配置时应返回空数组而非 null, 实际 %s", w.Body.String())
			}
		})
	}
}
