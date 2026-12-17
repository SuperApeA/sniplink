package utils

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// GenerateToken 签发 JWT Token。
//
// 载荷里带 iat（签发时刻），不是可有可无的装饰：
// 改密码后要让旧令牌立即失效，而 JWT 无状态、无法逐个吊销，
// 只能靠"令牌签发时间早于某次作废时刻"来判定（见 cache.TokenRevoker）。
// 没有 iat 就没有这个判据。
func GenerateToken(userID uint64, secret string, expTime time.Duration) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id": userID,
		"iat":     now.Unix(),
		"exp":     now.Add(expTime).Unix(),
	})
	return token.SignedString([]byte(secret))
}

// HashPassword 密码加密（使用 bcrypt 加盐）。
// cost 取 10：单次校验约 50–100ms，足以让离线爆破变慢，
// 又不至于让登录接口在高并发下被 CPU 拖垮。
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), 10)
	return string(bytes), err
}

// CheckPasswordHash 密码校验
func CheckPasswordHash(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}
