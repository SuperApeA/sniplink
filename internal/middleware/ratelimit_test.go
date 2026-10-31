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
