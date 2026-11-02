package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RateLimit(100, 1)) // 每秒 100，突发容量 1
	r.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })

	tooMany := 0
	for i := 0; i < 5; i++ {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		r.ServeHTTP(w, req)
		if w.Code == http.StatusTooManyRequests {
			tooMany++
		}
	}
	if tooMany < 1 {
		t.Fatalf("期望至少 1 个请求被限流, 实际 %d", tooMany)
	}
}

func TestPerIPRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// 每 IP 每分钟 3 次(0.05 rps),突发 2
	r.Use(PerIPRateLimit(3.0/60.0, 2, 4096))
	r.GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })

	// 同一 IP:前 2 次放行(突发),第 3 次起被限流
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.RemoteAddr = "1.2.3.4:1000"
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("同 IP 第 %d 次请求应放行, 实际 %d", i+1, w.Code)
		}
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.RemoteAddr = "1.2.3.4:1000"
	r.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("同 IP 第 3 次请求应被限流, 实际 %d", w.Code)
	}

	// 另一个 IP:不受前面请求影响,独立放行
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/x", nil)
	req2.RemoteAddr = "5.6.7.8:2000"
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("不同 IP 应独立限流并放行, 实际 %d", w2.Code)
	}
}
