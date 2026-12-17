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

// testEnv 一次测试所需的完整依赖。
// 暴露 mr 是因为"发码冷却"是真实存在的跨调用状态：
// 注册发码后再发重置码会被 60 秒冷却挡住，测试必须能主动跨过这段时间。
type testEnv struct {
	svc     *AuthService
	codes   *cache.EmailCodeStore
	mailer  *fakeMailer
	revoker *cache.TokenRevoker
	mr      *miniredis.Miniredis
}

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
	mu     sync.Mutex
	sent   []string
	codes  []string
	scenes []mail.Scene
}

func (f *fakeMailer) SendVerifyCode(ctx context.Context, to, code string, scene mail.Scene, ttl time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, to)
	f.codes = append(f.codes, code)
	f.scenes = append(f.scenes, scene)
	return nil
}

// snapshot 返回当前已发送记录的副本，供断言使用。
func (f *fakeMailer) snapshot() ([]string, []string, []mail.Scene) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...),
		append([]string(nil), f.codes...),
		append([]mail.Scene(nil), f.scenes...)
}

// count 返回已发送邮件数。
func (f *fakeMailer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

// newTestEnv 组装"SQLite + miniredis + fake mailer + 真实吊销器"的完整 service。
// 吊销器用真实实现（只是底层 Redis 换成 miniredis），这样"改密后令牌失效"是被真正验证的。
func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	repo := newTestUserRepo(t)

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	codes := cache.NewEmailCodeStore(rdb, 10*time.Minute, 60*time.Second, 10)
	revoker := cache.NewTokenRevoker(rdb, 30*time.Minute)
	m := &fakeMailer{}
	return &testEnv{
		svc:     NewAuthService(repo, codes, m, revoker),
		codes:   codes,
		mailer:  m,
		revoker: revoker,
		mr:      mr,
	}
}

// seedCode 直接在缓存里放一个验证码，绕开发信。
//
// 先快进 61 秒越过发送冷却：冷却键按邮箱共享、不分用途，
// 若上一步刚发过码（例如注册），这里直接 Save 会被冷却挡住。
// 快进 61 秒不会让验证码过期（TTL 10 分钟）。
func (e *testEnv) seedCode(t *testing.T, p cache.Purpose, email, code string) {
	t.Helper()
	e.mr.FastForward(61 * time.Second)
	if err := e.codes.Save(context.Background(), p, email, code, time.Now()); err != nil {
		t.Fatalf("seed code: %v", err)
	}
}

// waitMail 等待异步投递完成（轮询而非固定 sleep，避免快慢机器上的时序抖动）。
func (e *testEnv) waitMail(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for e.mailer.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
}

// registerUser 造一个已注册用户，供登录/改密用例复用。
func (e *testEnv) registerUser(t *testing.T, username, email, password string) {
	t.Helper()
	e.seedCode(t, cache.PurposeRegister, email, "111111")
	if _, err := e.svc.Register(context.Background(), RegisterParams{
		Username: username, Email: email, Password: password, Code: "111111",
	}); err != nil {
		t.Fatalf("seed user %s: %v", username, err)
	}
}

func TestAuthServiceRegister(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	env.seedCode(t, cache.PurposeRegister, "alice@example.com", "123456")
	user, err := env.svc.Register(ctx, RegisterParams{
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
	env.seedCode(t, cache.PurposeRegister, "other@example.com", "111111")
	if _, err := env.svc.Register(ctx, RegisterParams{
		Username: "alice", Email: "other@example.com", Password: "another123", Code: "111111",
	}); !errors.Is(err, ErrUserExists) {
		t.Fatalf("重复用户名应返回 ErrUserExists, 实际 %v", err)
	}
}

func TestRegisterRequiresValidCode(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	env.seedCode(t, cache.PurposeRegister, "bob@example.com", "654321")

	// 验证码错误
	if _, err := env.svc.Register(ctx, RegisterParams{
		Username: "bob", Email: "bob@example.com", Password: "secret123", Code: "000000",
	}); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("错误验证码应返回 ErrEmailCodeInvalid, 实际 %v", err)
	}

	// 输错一次后原码立即失效（GetDel 已消费），即使这次输对了也进不去。
	// 这正是防暴力枚举的关键：每个码只能被尝试一次。
	if _, err := env.svc.Register(ctx, RegisterParams{
		Username: "bob", Email: "bob@example.com", Password: "secret123", Code: "654321",
	}); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("输错一次后原码应失效, 实际 %v", err)
	}
}

func TestRegisterRejectsEmailInUsername(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	env.seedCode(t, cache.PurposeRegister, "carol@example.com", "222222")
	// 用户名含 @ 会破坏"用户名/邮箱"双通道登录的唯一性，必须拒绝
	if _, err := env.svc.Register(ctx, RegisterParams{
		Username: "carol@example.com", Email: "carol@example.com", Password: "secret123", Code: "222222",
	}); !errors.Is(err, ErrInvalidParams) {
		t.Fatalf("用户名含 @ 应返回 ErrInvalidParams, 实际 %v", err)
	}
}

func TestRegisterRejectsBadPasswordLength(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	cases := []struct {
		email    string
		password string
	}{
		{"pw1@example.com", "12345"},                 // 过短
		{"pw2@example.com", strings.Repeat("a", 73)}, // 超过 bcrypt 的 72 字节上限
	}
	for _, c := range cases {
		env.seedCode(t, cache.PurposeRegister, c.email, "333333")
		_, err := env.svc.Register(ctx, RegisterParams{
			Username: "pwuser", Email: c.email, Password: c.password, Code: "333333",
		})
		if !errors.Is(err, ErrWeakPassword) {
			t.Fatalf("密码长度 %d 应返回 ErrWeakPassword, 实际 %v", len(c.password), err)
		}
	}
}

func TestSendRegisterCode(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	if err := env.svc.SendRegisterCode(ctx, " Dave@Example.com "); err != nil {
		t.Fatalf("SendRegisterCode: %v", err)
	}

	env.waitMail(t)
	sent, codes, scenes := env.mailer.snapshot()
	if len(sent) != 1 || sent[0] != "dave@example.com" {
		t.Fatalf("应向规范化后的邮箱发信, 实际 %v", sent)
	}
	if len(codes) != 1 || len(codes[0]) != emailCodeDigits {
		t.Fatalf("验证码应为 %d 位, 实际 %v", emailCodeDigits, codes)
	}
	if len(scenes) != 1 || scenes[0] != mail.SceneRegister {
		t.Fatalf("注册发码应使用注册场景, 实际 %v", scenes)
	}

	// 同一邮箱立刻再发 → 命中冷却
	if err := env.svc.SendRegisterCode(ctx, "dave@example.com"); !errors.Is(err, ErrEmailTooFrequent) {
		t.Fatalf("冷却期内应返回 ErrEmailTooFrequent, 实际 %v", err)
	}
}

func TestSendRegisterCodeInvalidEmail(t *testing.T) {
	env := newTestEnv(t)
	for _, bad := range []string{"", "not-an-email", "a@b", "a@b.", "Name <a@b.com>"} {
		if err := env.svc.SendRegisterCode(context.Background(), bad); !errors.Is(err, ErrInvalidEmail) {
			t.Fatalf("%q 应返回 ErrInvalidEmail, 实际 %v", bad, err)
		}
	}
}

func TestSendRegisterCodeWhenMailerMissing(t *testing.T) {
	repo := newTestUserRepo(t)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	// mailer 为 nil：SMTP 未配置的场景，必须明确报"未配置"而不是假装成功
	svc := NewAuthService(repo, cache.NewEmailCodeStore(rdb, 10*time.Minute, time.Minute, 10), nil, nil)
	if err := svc.SendRegisterCode(context.Background(), "x@example.com"); !errors.Is(err, ErrMailNotConfigured) {
		t.Fatalf("mailer 为 nil 应返回 ErrMailNotConfigured, 实际 %v", err)
	}
}

func TestSendResetPasswordCode(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	// 未注册的邮箱不能收重置码，否则接口成了免费发信网关
	if err := env.svc.SendResetPasswordCode(ctx, "nobody@example.com"); !errors.Is(err, ErrEmailNotRegistered) {
		t.Fatalf("未注册邮箱应返回 ErrEmailNotRegistered, 实际 %v", err)
	}
	if env.mailer.count() != 0 {
		t.Fatalf("未注册邮箱不应发信, 实际发了 %d 封", env.mailer.count())
	}

	env.registerUser(t, "frank", "frank@example.com", "secret123")
	// 注册刚发过码，冷却键还在：跨过它才能发重置码。
	env.mr.FastForward(61 * time.Second)

	if err := env.svc.SendResetPasswordCode(ctx, "frank@example.com"); err != nil {
		t.Fatalf("已注册邮箱应可发重置码: %v", err)
	}
	env.waitMail(t)

	_, _, scenes := env.mailer.snapshot()
	if len(scenes) == 0 || scenes[len(scenes)-1] != mail.SceneResetPassword {
		t.Fatalf("重置发码应使用重置场景, 实际 %v", scenes)
	}
}

func TestAuthServiceLogin(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	secret := "test-secret"
	ttl := 30 * time.Minute

	env.registerUser(t, "eve", "eve@example.com", "secret123")

	// 用户名登录
	token, name, err := env.svc.Login(ctx, "eve", "secret123", secret, ttl)
	if err != nil || token == "" {
		t.Fatalf("用户名登录应成功, err=%v token=%q", err, token)
	}
	if name != "eve" {
		t.Fatalf("登录应返回真实用户名, 实际 %q", name)
	}

	// 邮箱登录，且大小写不敏感；返回的仍是用户名而不是邮箱
	for _, identifier := range []string{"eve@example.com", "EVE@Example.COM"} {
		token, name, err = env.svc.Login(ctx, identifier, "secret123", secret, ttl)
		if err != nil || token == "" {
			t.Fatalf("邮箱登录 %q 应成功, err=%v token=%q", identifier, err, token)
		}
		if name != "eve" {
			t.Fatalf("邮箱登录应返回用户名 eve, 实际 %q", name)
		}
	}

	// 密码错误 → 统一 ErrInvalidCredentials
	if _, _, err := env.svc.Login(ctx, "eve", "wrong-pass", secret, ttl); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("密码错误应返回 ErrInvalidCredentials, 实际 %v", err)
	}

	// 账号不存在 → 同样 ErrInvalidCredentials（防枚举）
	if _, _, err := env.svc.Login(ctx, "nobody", "secret123", secret, ttl); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("用户不存在应返回 ErrInvalidCredentials, 实际 %v", err)
	}
}

func TestResetPassword(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	env.registerUser(t, "grace", "grace@example.com", "old-pass-1")
	// 拿到该用户 ID：上面只注册了一个人，ID 必为 1。
	const userID = 1

	env.seedCode(t, cache.PurposeResetPassword, "grace@example.com", "888888")

	// 错误验证码：会被 GetDel 消费掉，所以后面要重新发
	if err := env.svc.ResetPassword(ctx, "grace@example.com", "000000", "new-pass-1"); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("错误验证码应返回 ErrEmailCodeInvalid, 实际 %v", err)
	}

	env.seedCode(t, cache.PurposeResetPassword, "grace@example.com", "777777")
	if err := env.svc.ResetPassword(ctx, "grace@example.com", "777777", "new-pass-1"); err != nil {
		t.Fatalf("重置密码应成功: %v", err)
	}

	// 旧密码失效、新密码可用
	if _, _, err := env.svc.Login(ctx, "grace", "old-pass-1", "s", time.Minute); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("旧密码应失效, 实际 %v", err)
	}
	if _, _, err := env.svc.Login(ctx, "grace", "new-pass-1", "s", time.Minute); err != nil {
		t.Fatalf("新密码应可登录, 实际 %v", err)
	}

	// 改密后签发了令牌作废标记
	revokedAt, err := env.revoker.RevokedAt(ctx, userID)
	if err != nil {
		t.Fatalf("查询作废标记: %v", err)
	}
	if revokedAt.IsZero() {
		t.Fatal("重置密码后应写入令牌作废标记")
	}
}

// 关键安全用例：注册码绝不能用来重置密码。
// 否则"诱导用户注册（邮箱已注册会失败但码已下发）→ 用这个码改密码"就能越权。
func TestRegisterCodeNotUsableForReset(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	env.registerUser(t, "heidi", "heidi@example.com", "old-pass-1")

	// 伪造一枚"注册用途"的码
	env.seedCode(t, cache.PurposeRegister, "heidi@example.com", "999999")

	// 拿它去重置密码必须失败：用途不同，键不同
	if err := env.svc.ResetPassword(ctx, "heidi@example.com", "999999", "new-pass-1"); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("注册码不应能重置密码, 实际 %v", err)
	}

	// 原密码仍然可用
	if _, _, err := env.svc.Login(ctx, "heidi", "old-pass-1", "s", time.Minute); err != nil {
		t.Fatalf("越权尝试失败后原密码应仍可用, 实际 %v", err)
	}
}

func TestResetPasswordUnregisteredEmail(t *testing.T) {
	env := newTestEnv(t)
	// 未注册邮箱即使带了码也应报"未注册"，不泄露验证码是否存在
	if err := env.svc.ResetPassword(context.Background(), "ghost@example.com", "123456", "new-pass-1"); !errors.Is(err, ErrEmailNotRegistered) {
		t.Fatalf("未注册邮箱应返回 ErrEmailNotRegistered, 实际 %v", err)
	}
}

func TestChangePassword(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	env.registerUser(t, "ivan", "ivan@example.com", "old-pass-1")
	const userID = 1

	// 当前密码错误 → 必须是 ErrOldPasswordWrong（映射 400），不能是 ErrInvalidCredentials（401）
	if err := env.svc.ChangePassword(ctx, userID, "wrong-pass", "new-pass-1"); !errors.Is(err, ErrOldPasswordWrong) {
		t.Fatalf("当前密码错误应返回 ErrOldPasswordWrong, 实际 %v", err)
	}

	// 新旧相同 → 拒绝
	if err := env.svc.ChangePassword(ctx, userID, "old-pass-1", "old-pass-1"); !errors.Is(err, ErrSamePassword) {
		t.Fatalf("新旧密码相同应返回 ErrSamePassword, 实际 %v", err)
	}

	// 新密码长度不合法
	if err := env.svc.ChangePassword(ctx, userID, "old-pass-1", "123"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("新密码过短应返回 ErrWeakPassword, 实际 %v", err)
	}

	// 正常修改
	if err := env.svc.ChangePassword(ctx, userID, "old-pass-1", "new-pass-1"); err != nil {
		t.Fatalf("修改密码应成功: %v", err)
	}
	if _, _, err := env.svc.Login(ctx, "ivan", "new-pass-1", "s", time.Minute); err != nil {
		t.Fatalf("新密码应可登录, 实际 %v", err)
	}

	// 已登录改密同样要作废旧令牌
	revokedAt, err := env.revoker.RevokedAt(ctx, userID)
	if err != nil || revokedAt.IsZero() {
		t.Fatalf("修改密码后应写入令牌作废标记, revokedAt=%v err=%v", revokedAt, err)
	}
}

var _ mail.Mailer = (*fakeMailer)(nil)
