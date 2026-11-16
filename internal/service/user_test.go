package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"sniplink/internal/repository"
)

// newTestUserRepo 用内存 SQLite 构造用户仓库（users 表 DDL 与 model.User 对齐）。
func newTestUserRepo(t *testing.T) *repository.UserRepo {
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
		password_hash VARCHAR(255) NOT NULL,
		created_at DATETIME NOT NULL
	);`
	if err := db.Exec(ddl).Error; err != nil {
		t.Fatalf("create table: %v", err)
	}
	return repository.NewUserRepo(db)
}

func TestAuthServiceRegister(t *testing.T) {
	repo := newTestUserRepo(t)
	svc := NewAuthService(repo)
	ctx := context.Background()

	user, err := svc.Register(ctx, "alice", "secret123")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if user.ID == 0 || user.Username != "alice" {
		t.Fatalf("返回用户不符: %+v", user)
	}
	// 密码必须已 bcrypt 哈希落库，不能是明文
	if user.PasswordHash == "secret123" || !strings.HasPrefix(user.PasswordHash, "$2") {
		t.Fatalf("密码应已 bcrypt 哈希, 实际 %q", user.PasswordHash)
	}

	// 重复用户名 → ErrUserExists
	if _, err := svc.Register(ctx, "alice", "another123"); !errors.Is(err, ErrUserExists) {
		t.Fatalf("重复用户名应返回 ErrUserExists, 实际 %v", err)
	}
}

func TestAuthServiceLogin(t *testing.T) {
	repo := newTestUserRepo(t)
	svc := NewAuthService(repo)
	ctx := context.Background()
	secret := "test-secret"
	ttl := 30 * time.Minute

	if _, err := svc.Register(ctx, "bob", "secret123"); err != nil {
		t.Fatalf("Register: %v", err)
	}

	// 正确凭证 → 签发 JWT
	token, err := svc.Login(ctx, "bob", "secret123", secret, ttl)
	if err != nil || token == "" {
		t.Fatalf("登录应成功, err=%v token=%q", err, token)
	}

	// 密码错误 → 统一 ErrInvalidCredentials
	if _, err := svc.Login(ctx, "bob", "wrong-pass", secret, ttl); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("密码错误应返回 ErrInvalidCredentials, 实际 %v", err)
	}

	// 用户不存在 → 同样 ErrInvalidCredentials（防用户名枚举）
	if _, err := svc.Login(ctx, "nobody", "secret123", secret, ttl); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("用户不存在应返回 ErrInvalidCredentials, 实际 %v", err)
	}
}
