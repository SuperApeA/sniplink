package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

// RateLimit 单机令牌桶限流。集群环境请换成基于 Redis 的分布式限流。
func RateLimit(rps float64, burst int) gin.HandlerFunc {
	limiter := rate.NewLimiter(rate.Limit(rps), burst)
	return func(c *gin.Context) {
		if !limiter.Allow() {
			c.Header("Retry-After", "1")
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many requests"})
			return
		}
		c.Next()
	}
}

// PerIPRateLimit 按 IP 的令牌桶限流,用于公开接口(如游客创建短链)防单点刷量。
// 与 RateLimit 的区别:全局桶会被单个访客耗尽,按 IP 分桶才能保证访客之间的公平。
// 职责边界:本层只防"短时突发",总量控制由 service 层的每日配额(cache.GuestQuota)负责。
// 实现:内存 map + 定期整体重建。单机部署够用;集群环境同样应换成 Redis 分布式限流。
func PerIPRateLimit(rps float64, burst int, maxIPs int) gin.HandlerFunc {
	var (
		mu       sync.Mutex
		limiters = make(map[string]*rate.Limiter)
		lastGC   = time.Now()
	)

	// 条目数达到上限或到了清理周期时整体重建。
	// 代价是重建后所有 IP 的桶重新计满,对"防刷"场景可以接受。
	reset := func() {
		limiters = make(map[string]*rate.Limiter)
		lastGC = time.Now()
	}

	get := func(ip string) *rate.Limiter {
		mu.Lock()
		defer mu.Unlock()
		if l, ok := limiters[ip]; ok {
			return l
		}
		if len(limiters) >= maxIPs || time.Since(lastGC) > 10*time.Minute {
			reset()
		}
		l := rate.NewLimiter(rate.Limit(rps), burst)
		limiters[ip] = l
		return l
	}

	return func(c *gin.Context) {
		// ClientIP 已由 Gin 按 TrustedProxies 规则从 X-Forwarded-For /
		// CF-Connecting-IP 中提取真实来源,代理场景下不会把代理 IP 当成访客。
		if !get(c.ClientIP()).Allow() {
			c.Header("Retry-After", "60")
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many requests"})
			return
		}
		c.Next()
	}
}
