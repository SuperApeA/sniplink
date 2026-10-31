package utils

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// GenerateToken 签发 JWT Token
func GenerateToken(userID uint64, secret string, expTime time.Duration) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id": userID,
		"exp":     time.Now().Add(expTime).Unix(),
	})
	return token.SignedString([]byte(secret))
}

// HashPassword 密码加密（使用 bcrypt 加盐）
// 注意：cost 14 计算强度较高，防爆破，但也会消耗一点 CPU 时间。默认通常是 10。
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), 10)
	return string(bytes), err
}

// CheckPasswordHash 密码校验
func CheckPasswordHash(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}
