package middleware

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

// Revoker 查询"某用户的令牌从何时起作废"。
// 定义接口而不是直接依赖 cache 包，避免中间件反向依赖缓存实现。
type Revoker interface {
	RevokedAt(ctx context.Context, userID uint64) (time.Time, error)
}

// JWTAuth 校验 Bearer 令牌并注入 user_id。
//
// revoker 为 nil 时跳过吊销检查（单测、未配置缓存的环境）。
// 吊销的判定用"签发时间早于作废时刻"，见 cache.TokenRevoker 的注释。
func JWTAuth(secret string, revoker Revoker) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}

		tokenString := strings.TrimPrefix(authHeader, "Bearer ")
		token, err := jwt.Parse(
			tokenString,
			func(token *jwt.Token) (interface{}, error) {
				return []byte(secret), nil
			},
			// 显式限定算法：不允许调用方通过 header 指定其他算法。
			// 一旦密钥类型判断将来被改动，算法混淆就有空间，这里先堵住。
			jwt.WithValidMethods([]string{"HS256"}),
		)
		if err != nil || !token.Valid {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			return
		}

		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			return
		}

		// comma-ok 而不是裸断言：手工构造的、签名合法但缺声明的令牌
		// 若用裸断言会 panic 并被 Recovery 兜成 500，把"令牌不合规"
		// 误报成"服务故障"。
		rawID, ok := claims["user_id"].(float64)
		if !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			return
		}
		userID := uint64(rawID)

		// iat 用于吊销判定。老版本签发的令牌可能没有 iat：
		// 按 0 处理（最保守），未吊销时正常可用，一旦该用户改过密码即失效。
		var issuedAt int64
		if rawIat, ok := claims["iat"].(float64); ok {
			issuedAt = int64(rawIat)
		}

		if isRevoked(c, revoker, userID, issuedAt) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			return
		}

		c.Set("user_id", userID)
		c.Next()
	}
}

// isRevoked 判断令牌是否已被吊销。
//
// Redis 出错时放行（fail-open）：这是所有受保护接口的共同前置，
// 若因为缓存抖动把全部请求打成 401，等于一次小型全站故障；
// 相比之下"改密后旧令牌可能多活一会儿"是更小的代价。错误会记日志。
func isRevoked(c *gin.Context, revoker Revoker, userID uint64, issuedAt int64) bool {
	if revoker == nil {
		return false
	}
	revokedAt, err := revoker.RevokedAt(c.Request.Context(), userID)
	if err != nil {
		log.Printf("[auth] check token revocation for user %d failed: %v", userID, err)
		return false
	}
	if revokedAt.IsZero() {
		return false
	}
	// 严格小于：iat 只有秒级精度，改密后用户可能在同一秒内重新登录，
	// 用 <= 会把刚签发的新令牌一起判死。
	return issuedAt < revokedAt.Unix()
}
