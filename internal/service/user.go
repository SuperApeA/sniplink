package service

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"math/big"
	netmail "net/mail" // 标准库的邮箱格式解析，别名避免与 internal/mail 包名冲突
	"strings"
	"time"

	"gorm.io/gorm"

	"sniplink/internal/cache"
	"sniplink/internal/mail"
	"sniplink/internal/model"
	"sniplink/internal/repository"
	"sniplink/internal/utils"
)

const (
	// emailCodeDigits 验证码位数。6 位 + 10 分钟有效期 + 一次性消费（GetDel），
	// 足以抵御在线枚举：攻击者每秒试 10 次，10 分钟也只覆盖百万组合中的极小比例。
	emailCodeDigits = 6
	// maxUsernameLen 与 handler 层 binding 校验保持一致。service 层再兜一次，
	// 避免绕过 HTTP 层直接调用（单测、未来的内部调用）时写入超长用户名。
	maxUsernameLen = 20
	// sendMailTimeout 单次 SMTP 投递的协程级超时（独立于请求 ctx）。
	sendMailTimeout = 30 * time.Second
)

// AuthService 注册/登录业务逻辑。
// 数据访问全部在 repository 层，本层负责：规范化、查重、验证码校验、
// 密码哈希校验、统一"凭证无效"语义（防枚举）与 JWT 签发。
type AuthService struct {
	repo   *repository.UserRepo
	codes  *cache.EmailCodeStore
	mailer mail.Mailer
}

func NewAuthService(repo *repository.UserRepo, codes *cache.EmailCodeStore, mailer mail.Mailer) *AuthService {
	return &AuthService{repo: repo, codes: codes, mailer: mailer}
}

// normalizeEmail 统一邮箱形态：去首尾空白 + 转小写。
//
// 必须统一到代码层而不是依赖数据库排序规则：生产 MySQL 用 utf8mb4_unicode_ci
// 不区分大小写，而单测用的 SQLite 区分。若不在代码里归一，会出现
// "测试通过、线上大小写不同的邮箱被静默当成两个账号"这类最难排查的偏差。
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// validateEmail 校验邮箱格式。
// 用 net/mail.ParseAddress 而非正则：能正确处理带引号的本地部分与注释，
// 且要求 ParseAddress 回读的地址与原串完全一致（拒绝 "Name <a@b.com>" 这类带显示名的输入）。
// 额外要求域名含 '.' 且不以点开头/结尾，排除 a@b 这类对内网投递无意义的形式。
func validateEmail(email string) error {
	if email == "" || len(email) > 254 {
		return ErrInvalidEmail
	}
	addr, err := netmail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return ErrInvalidEmail
	}
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 {
		return ErrInvalidEmail
	}
	domain := email[at+1:]
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return ErrInvalidEmail
	}
	return nil
}

// generateCode 生成指定长度的数字验证码。
// 必须用 crypto/rand：math/rand 的序列可预测，攻击者能推算出即将发出的验证码。
func generateCode(digits int) (string, error) {
	var b strings.Builder
	b.Grow(digits)
	for i := 0; i < digits; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		b.WriteByte(byte('0' + n.Int64()))
	}
	return b.String(), nil
}

// SendEmailCode 向指定邮箱发送注册验证码。
//
// 步骤：格式校验 → 邮箱是否已注册 → 冷却/配额占用 → 生成码 → 入 Redis → 异步投递。
//
// 三个刻意的取舍：
//  1. 先查重再发信：邮箱已注册时立即返回 ErrEmailTaken，既省 SMTP 配额，
//     也让用户尽早知道该邮箱不能再用。代价是泄露"该邮箱已注册"这一信息——
//     对短链服务而言，账号枚举的危害远低于被当成免费发信网关刷别人的邮箱。
//  2. 异步投递：SMTP 往返通常 1–3 秒，同步等待会拖垮接口响应时间。
//     验证码在投递前已落 Redis，即使投递失败，用户点"重发"也能补上。
//  3. 投递失败只记日志、不向客户端报错：发信失败对用户而言与"没收到"等价，
//     暴露具体 SMTP 错误只会给探测者提供额外信号。
func (s *AuthService) SendEmailCode(ctx context.Context, rawEmail string) error {
	email := normalizeEmail(rawEmail)
	if err := validateEmail(email); err != nil {
		return err
	}

	// 先判发信能力再判邮箱是否已注册：没有发信器时，任何请求都应得到同一个
	// "服务未配置"答复，不因邮箱存量不同而呈现出可探测的差异。
	if s.mailer == nil {
		return ErrMailNotConfigured
	}

	exists, err := s.repo.ExistsByEmail(ctx, email)
	if err != nil {
		return ErrQueryDBFailed
	}
	if exists {
		return ErrEmailTaken
	}

	code, err := generateCode(emailCodeDigits)
	if err != nil {
		return ErrQueryDBFailed
	}

	if err := s.codes.Save(ctx, email, code, time.Now()); err != nil {
		switch {
		case errors.Is(err, cache.ErrEmailCooldown):
			return ErrEmailTooFrequent
		case errors.Is(err, cache.ErrEmailDailyLimitExceeded):
			return ErrEmailDailyLimit
		default:
			return ErrQueryDBFailed
		}
	}

	ttl := s.codes.TTL()
	// 异步投递。刻意不继承请求 ctx：请求返回后 ctx 会被取消，
	// 若投递仍依赖它会在启动瞬间失败。改用独立 ctx + 超时。
	go func(to, code string) {
		defer func() {
			// 协程内未捕获的 panic 会直接终止整个进程，必须兜住。
			if r := recover(); r != nil {
				log.Printf("[mail] panic while sending code to %s: %v", to, r)
			}
		}()
		sendCtx, cancel := context.WithTimeout(context.Background(), sendMailTimeout)
		defer cancel()

		if err := s.mailer.SendVerifyCode(sendCtx, to, code, ttl); err != nil {
			log.Printf("[mail] send verify code to %s failed: %v", to, err)
		}
	}(email, code)

	return nil
}

// RegisterParams 注册入参。
type RegisterParams struct {
	Username string
	Email    string
	Password string
	Code     string
}

// Register 注册新用户：校验并消费验证码 → 查重 → 密码哈希 → 落库。
//
// 用户名不允许包含 '@'：登录接口按"用户名或邮箱"两个通道查找，
// 若允许用户名中出现 '@'，A 的用户名可能与 B 的邮箱字符串相同，
// 造成登录时取错账号（详见 repository.FindByIdentifier 的注释）。
func (s *AuthService) Register(ctx context.Context, p RegisterParams) (*model.User, error) {
	username := strings.TrimSpace(p.Username)
	email := normalizeEmail(p.Email)

	if username == "" || len(username) > maxUsernameLen {
		return nil, ErrInvalidParams
	}
	if strings.ContainsRune(username, '@') {
		return nil, ErrInvalidParams
	}
	if err := validateEmail(email); err != nil {
		return nil, err
	}
	if p.Code == "" {
		return nil, ErrEmailCodeInvalid
	}

	// 先校验并消费验证码。GetDel 语义：无论成功与否，这个码都不再可用。
	ok, err := s.codes.Verify(ctx, email, p.Code)
	if err != nil {
		return nil, ErrQueryDBFailed
	}
	if !ok {
		return nil, ErrEmailCodeInvalid
	}

	exists, err := s.repo.ExistsByUsername(ctx, username)
	if err != nil {
		return nil, ErrQueryDBFailed
	}
	if exists {
		return nil, ErrUserExists
	}
	exists, err = s.repo.ExistsByEmail(ctx, email)
	if err != nil {
		return nil, ErrQueryDBFailed
	}
	if exists {
		return nil, ErrEmailTaken
	}

	hash, err := utils.HashPassword(p.Password)
	if err != nil {
		return nil, ErrPasswordHash
	}

	now := time.Now()
	user := &model.User{
		Username:        username,
		Email:           &email,
		EmailVerifiedAt: &now,
		PasswordHash:    hash,
	}
	if err := s.repo.Create(ctx, user); err != nil {
		// 并发注册会在唯一索引上撞车。包装成"已存在"而不是 500，
		// 避免把正常的竞态暴露成服务故障让客户端重试。
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, ErrUserExists
		}
		return nil, ErrQueryDBFailed
	}
	return user, nil
}

// Login 校验凭证并签发 JWT。
// identifier 支持用户名或邮箱两种形态，由 repository 统一查找。
// 用户不存在与密码错误统一返回 ErrInvalidCredentials，不泄露账号是否注册。
// 第二个返回值是用户的真实用户名：调用方用邮箱登录时，前端顶栏应展示用户名
// 而不是用户输入的那串邮箱。jwtSecret / jwtTTL 由调用方从配置注入。
func (s *AuthService) Login(ctx context.Context, identifier, password, jwtSecret string, jwtTTL time.Duration) (string, string, error) {
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return "", "", ErrInvalidCredentials
	}
	// 邮箱形态统一小写；用户名保持原样（大小写语义由数据库排序规则决定）。
	if strings.ContainsRune(identifier, '@') {
		identifier = strings.ToLower(identifier)
	}

	user, err := s.repo.FindByIdentifier(ctx, identifier)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", "", ErrInvalidCredentials
		}
		return "", "", err
	}

	if !utils.CheckPasswordHash(password, user.PasswordHash) {
		return "", "", ErrInvalidCredentials
	}

	token, err := utils.GenerateToken(user.ID, jwtSecret, jwtTTL)
	if err != nil {
		return "", "", ErrTokenGeneration
	}
	return token, user.Username, nil
}
