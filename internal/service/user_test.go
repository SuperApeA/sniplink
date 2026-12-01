package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"sniplink/internal/cache"
	"sniplink/internal/mail"
	"sniplink/internal/repository"
)

// newTestUserRepo 用内存 SQLite 构造用户仓库（users 表 DDL 与 model.User 对齐）。
// 表名是复数 users：测试用 GORM 默认 NamingStrategy，生产是 SingularTable(user)。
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
		email VARCHAR(255) DEFAULT NULL UNIQUE,
		email_verified_at DATETIME DEFAULT NULL,
		password_hash VARCHAR(255) NOT NULL,
		created_at DATETIME NOT NULL
	);`
	if err := db.Exec(ddl).Error; err != nil {
		t.Fatalf("create table: %v", err)
	}
	return repository.NewUserRepo(db)
}

// fakeMailer 记录发信调用，不产生任何外部依赖。
// 加锁是必需的：投递在独立协程里执行，而断言在主协程读取，否则 -race 会报数据竞争。
type fakeMailer struct {
	mu    sync.Mutex
	sent  []string // 收件人
	codes []string // 对应验证码
}

func (f *fakeMailer) SendVerifyCode(ctx context.Context, to, code string, ttl time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, to)
	f.codes = append(f.codes, code)
	return nil
}

// snapshot 返回当前已发送记录的副本，供断言使用。
func (f *fakeMailer) snapshot() ([]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...), append([]string(nil), f.codes...)
}

// count 返回已发送邮件数。
func (f *fakeMailer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

// newTestAuthService 组装"SQLite + miniredis + fake mailer"的完整 service。
func newTestAuthService(t *testing.T) (*AuthService, *cache.EmailCodeStore, *fakeMailer) {
	t.Helper()
	repo := newTestUserRepo(t)

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	codes := cache.NewEmailCodeStore(rdb, 10*time.Minute, 60*time.Second, 10)
	m := &fakeMailer{}
	return NewAuthService(repo, codes, m), codes, m
}

// seedCode 直接在缓存里放一个验证码，绕开发信，用于注册相关用例。
func seedCode(t *testing.T, codes *cache.EmailCodeStore, email, code string) {
	t.Helper()
	if err := codes.Save(context.Background(), email, code, time.Now()); err != nil {
		t.Fatalf("seed code: %v", err)
	}
}

func TestAuthServiceRegister(t *testing.T) {
	svc, codes, _ := newTestAuthService(t)
	ctx := context.Background()

	seedCode(t, codes, "alice@example.com", "123456")
	user, err := svc.Register(ctx, RegisterParams{
		Username: "alice",
		Email:    "Alice@Example.com", // 大小写与空格应被规范化
		Password: "secret123",
		Code:     "123456",
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if user.ID == 0 || user.Username != "alice" {
		t.Fatalf("返回用户不符: %+v", user)
	}
	if user.Email == nil || *user.Email != "alice@example.com" {
		t.Fatalf("邮箱应被规范化为小写, 实际 %v", user.Email)
	}
	if user.EmailVerifiedAt == nil {
		t.Fatal("验证码注册成功应同时标记邮箱已验证")
	}
	// 密码必须已 bcrypt 哈希落库，不能是明文
	if user.PasswordHash == "secret123" || !strings.HasPrefix(user.PasswordHash, "$2") {
		t.Fatalf("密码应已 bcrypt 哈希, 实际 %q", user.PasswordHash)
	}

	// 重复用户名 → ErrUserExists
	seedCode(t, codes, "other@example.com", "111111")
	if _, err := svc.Register(ctx, RegisterParams{
		Username: "alice", Email: "other@example.com", Password: "another123", Code: "111111",
	}); !errors.Is(err, ErrUserExists) {
		t.Fatalf("重复用户名应返回 ErrUserExists, 实际 %v", err)
	}
}

func TestRegisterRequiresValidCode(t *testing.T) {
	svc, codes, _ := newTestAuthService(t)
	ctx := context.Background()

	seedCode(t, codes, "bob@example.com", "654321")

	// 验证码错误
	if _, err := svc.Register(ctx, RegisterParams{
		Username: "bob", Email: "bob@example.com", Password: "secret123", Code: "000000",
	}); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("错误验证码应返回 ErrEmailCodeInvalid, 实际 %v", err)
	}

	// 输错一次后原码立即失效（GetDel 已消费），即使这次输对了也进不去。
	// 这正是防暴力枚举的关键：每个码只能被尝试一次。
	if _, err := svc.Register(ctx, RegisterParams{
		Username: "bob", Email: "bob@example.com", Password: "secret123", Code: "654321",
	}); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("输错一次后原码应失效, 实际 %v", err)
	}
}

func TestRegisterRejectsEmailInUsername(t *testing.T) {
	svc, codes, _ := newTestAuthService(t)
	ctx := context.Background()

	seedCode(t, codes, "carol@example.com", "222222")
	// 用户名含 @ 会破坏"用户名/邮箱"双通道登录的唯一性，必须拒绝
	if _, err := svc.Register(ctx, RegisterParams{
		Username: "carol@example.com", Email: "carol@example.com", Password: "secret123", Code: "222222",
	}); !errors.Is(err, ErrInvalidParams) {
		t.Fatalf("用户名含 @ 应返回 ErrInvalidParams, 实际 %v", err)
	}
}

func TestSendEmailCode(t *testing.T) {
	svc, _, m := newTestAuthService(t)
	ctx := context.Background()

	if err := svc.SendEmailCode(ctx, " Dave@Example.com "); err != nil {
		t.Fatalf("SendEmailCode: %v", err)
	}

	// 异步投递：轮询而非固定 sleep，避免快慢机器上的时序抖动。
	deadline := time.Now().Add(2 * time.Second)
	for m.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	sent, codes := m.snapshot()
	if len(sent) != 1 || sent[0] != "dave@example.com" {
		t.Fatalf("应向规范化后的邮箱发信, 实际 %v", sent)
	}
	if len(codes) != 1 || len(codes[0]) != emailCodeDigits {
		t.Fatalf("验证码应为 %d 位, 实际 %v", emailCodeDigits, codes)
	}

	// 同一邮箱立刻再发 → 命中冷却
	if err := svc.SendEmailCode(ctx, "dave@example.com"); !errors.Is(err, ErrEmailTooFrequent) {
		t.Fatalf("冷却期内应返回 ErrEmailTooFrequent, 实际 %v", err)
	}
}

func TestSendEmailCodeInvalidEmail(t *testing.T) {
	svc, _, _ := newTestAuthService(t)
	for _, bad := range []string{"", "not-an-email", "a@b", "a@b.", "Name <a@b.com>"} {
		if err := svc.SendEmailCode(context.Background(), bad); !errors.Is(err, ErrInvalidEmail) {
			t.Fatalf("%q 应返回 ErrInvalidEmail, 实际 %v", bad, err)
		}
	}
}

func TestSendEmailCodeWhenMailerMissing(t *testing.T) {
	repo := newTestUserRepo(t)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	// mailer 为 nil：SMTP 未配置的场景，必须明确报"未配置"而不是假装成功
	svc := NewAuthService(repo, cache.NewEmailCodeStore(rdb, 10*time.Minute, time.Minute, 10), nil)
	if err := svc.SendEmailCode(context.Background(), "x@example.com"); !errors.Is(err, ErrMailNotConfigured) {
		t.Fatalf("mailer 为 nil 应返回 ErrMailNotConfigured, 实际 %v", err)
	}
}

func TestAuthServiceLogin(t *testing.T) {
	svc, codes, _ := newTestAuthService(t)
	ctx := context.Background()
	secret := "test-secret"
	ttl := 30 * time.Minute

	seedCode(t, codes, "eve@example.com", "333333")
	if _, err := svc.Register(ctx, RegisterParams{
		Username: "eve", Email: "eve@example.com", Password: "secret123", Code: "333333",
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	// 用户名登录
	token, name, err := svc.Login(ctx, "eve", "secret123", secret, ttl)
	if err != nil || token == "" {
		t.Fatalf("用户名登录应成功, err=%v token=%q", err, token)
	}
	if name != "eve" {
		t.Fatalf("登录应返回真实用户名, 实际 %q", name)
	}

	// 邮箱登录，且大小写不敏感；返回的仍是用户名而不是邮箱
	for _, identifier := range []string{"eve@example.com", "EVE@Example.COM"} {
		token, name, err = svc.Login(ctx, identifier, "secret123", secret, ttl)
		if err != nil || token == "" {
			t.Fatalf("邮箱登录 %q 应成功, err=%v token=%q", identifier, err, token)
		}
		if name != "eve" {
			t.Fatalf("邮箱登录应返回用户名 eve, 实际 %q", name)
		}
	}

	// 密码错误 → 统一 ErrInvalidCredentials
	if _, _, err := svc.Login(ctx, "eve", "wrong-pass", secret, ttl); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("密码错误应返回 ErrInvalidCredentials, 实际 %v", err)
	}

	// 账号不存在 → 同样 ErrInvalidCredentials（防枚举）
	if _, _, err := svc.Login(ctx, "nobody", "secret123", secret, ttl); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("用户不存在应返回 ErrInvalidCredentials, 实际 %v", err)
	}
}

var _ mail.Mailer = (*fakeMailer)(nil)
