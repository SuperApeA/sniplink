package utils

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestHashPassword(t *testing.T) {
	hash, err := HashPassword("secret123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !CheckPasswordHash("secret123", hash) {
		t.Fatal("正确密码应校验通过")
	}
	if CheckPasswordHash("wrong", hash) {
		t.Fatal("错误密码不应通过")
	}
}

func TestGenerateToken(t *testing.T) {
	tok, err := GenerateToken(7, "secret", time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	parsed, err := jwt.Parse(tok, func(token *jwt.Token) (interface{}, error) {
		return []byte("secret"), nil
	})
	if err != nil {
		t.Fatalf("解析 Token 失败: %v", err)
	}
	if !parsed.Valid {
		t.Fatal("Token 无效")
	}
	claims := parsed.Claims.(jwt.MapClaims)
	if int(claims["user_id"].(float64)) != 7 {
		t.Fatalf("user_id 声明不匹配: %v", claims["user_id"])
	}
}
