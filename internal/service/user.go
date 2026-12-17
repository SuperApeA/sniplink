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
	// minPasswordLen / maxPasswordLen 与注册校验一致。
	// 上限 72 是 bcrypt 的硬限制：超出部分被静默丢弃，等于用户设了 80 位密码
	// 只有前 72 位生效而他本人不知道——必须前置拒绝，不能依赖底层报错。
	minPasswordLen = 6
	maxPasswordLen = 72
	// sendMailTimeout 投递协程的兜底超时，必须**大于** smtp.timeout 配置。
	//
	// 真实超时由 mail.Sender 按 smtp.timeout 控制（它会为连接设 deadline，
	// 读写与握手都受其约束）；这里只是防止意外情况下协程永久挂住。
	// 曾经取 30s，结果把配置里更大的值截断了——用户把 timeout 调到 60s 却不生效。
	// 兜底值就该宽到不参与决策。
	sendMailTimeout = 2 * time.Minute
	// revokeTimeout 写入"令牌作废时刻"的超时。这是改密的收尾动作，
	// 不该因为 Redis 抖动把整个请求挂住。
	revokeTimeout = 3 * time.Second
)

// TokenRevoker 令牌吊销能力，由 cache.TokenRevoker 实现。
//
// 定义成接口而不是直接依赖具体类型，理由和 mail.Mailer 一致：
// service 只表达"作废这个用户的令牌"，不关心标记存在 Redis 还是别处。
type TokenRevoker interface {
	Revoke(ctx context.Context, userID uint64) error
}

// AuthService 注册/登录/改密业务逻辑。
// 数据访问全部在 repository 层，本层负责：规范化、查重、验证码校验、
// 密码哈希校验、统一"凭证无效"语义（防枚举）、JWT 签发与令牌作废。
type AuthService struct {
	repo    *repository.UserRepo
	codes   *cache.EmailCodeStore
	mailer  mail.Mailer
	revoker TokenRevoker
	// allowedDomains 允许注册的邮箱域名白名单，构造时已规范化为小写。
	// 空切片表示不限制——这是默认行为，与加白名单之前一致。
	allowedDomains []string
}

// NewAuthService 构造认证服务。
// allowedDomains 为空表示允许任意邮箱域名注册；非空时只放行精确匹配的域名。
func NewAuthService(repo *repository.UserRepo, codes *cache.EmailCodeStore, mailer mail.Mailer, revoker TokenRevoker, allowedDomains []string) *AuthService {
	return &AuthService{
		repo:           repo,
		codes:          codes,
		mailer:         mailer,
		revoker:        revoker,
		allowedDomains: normalizeDomains(allowedDomains),
	}
}

// normalizeDomains 统一域名写法：去空白、去掉可能手误写上的前导 '@'、转小写。
// 配置里写成 " @QQ.com " 与 "qq.com" 应当等价。
func normalizeDomains(domains []string) []string {
	if len(domains) == 0 {
		return nil
	}
	out := make([]string, 0, len(domains))
	for _, d := range domains {
		d = strings.TrimSpace(d)
		d = strings.TrimPrefix(d, "@")
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		out = append(out, d)
	}
	return out
}

// isDomainAllowed 判断该邮箱的域名是否允许注册。白名单为空表示不限制。
//
// 用精确相等而不是 strings.HasSuffix：后缀匹配会让 "eviqq.com" 命中 "qq.com"，
// 那份名单就等于没写。邮箱已在调用前规范化（小写 + 去空白），这里再兜一次小写，
// 防止将来有人漏了规范化。
func (s *AuthService) isDomainAllowed(email string) bool {
	if len(s.allowedDomains) == 0 {
		return true
	}
	at := strings.LastIndexByte(email, '@')
	if at < 0 || at == len(email)-1 {
		return false
	}
	domain := strings.ToLower(email[at+1:])
	for _, allowed := range s.allowedDomains {
		if domain == allowed {
			return true
		}
	}
	return false
}

// AllowedDomains 返回允许注册的邮箱域名，供前端渲染后缀下拉框。
// 返回副本，避免调用方改动内部状态；空切片表示不限制（前端据此回退为完整邮箱输入）。
func (s *AuthService) AllowedDomains() []string {
	out := make([]string, len(s.allowedDomains))
	copy(out, s.allowedDomains)
	return out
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

// validatePassword 密码长度校验。
// 上限 72 是 bcrypt 的能力边界，不是产品偏好：超过部分会被丢弃，
// 用户以为设了长密码、实际只生效前 72 字节，属静默降级，必须拦住。
func validatePassword(password string) error {
	if len(password) < minPasswordLen || len(password) > maxPasswordLen {
		return ErrWeakPassword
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

// issueCode 生成验证码、占用额度、落 Redis，并异步投递。
// 调用方负责此前的格式校验与"该不该给这个邮箱发信"的业务判断。
func (s *AuthService) issueCode(ctx context.Context, p cache.Purpose, scene mail.Scene, email string) error {
	code, err := generateCode(emailCodeDigits)
	if err != nil {
		return ErrQueryDBFailed
	}

	if err := s.codes.Save(ctx, p, email, code, time.Now()); err != nil {
		switch {
		case errors.Is(err, cache.ErrEmailCooldown):
			return ErrEmailTooFrequent
		case errors.Is(err, cache.ErrEmailDailyLimitExceeded):
			return ErrEmailDailyLimit
		default:
			return ErrQueryDBFailed
		}
	}

	s.deliverCode(email, code, scene)
	return nil
}

// deliverCode 异步投递验证码。
//
// 刻意不继承请求 ctx：请求返回后 ctx 会被取消，投递若依赖它会在启动瞬间失败。
// 改用独立 ctx + 超时。投递失败只记日志——验证码已在 Redis 里，
// 用户点"重发"即可补偿；"没收到"与"发信失败"对用户是同一件事。
func (s *AuthService) deliverCode(to, code string, scene mail.Scene) {
	mailer := s.mailer
	ttl := s.codes.TTL()

	go func() {
		defer func() {
			// 协程内未捕获的 panic 会直接终止整个进程，必须兜住。
			if r := recover(); r != nil {
				log.Printf("[mail] panic while sending code to %s: %v", to, r)
			}
		}()
		sendCtx, cancel := context.WithTimeout(context.Background(), sendMailTimeout)
		defer cancel()

		if err := mailer.SendVerifyCode(sendCtx, to, code, scene, ttl); err != nil {
			log.Printf("[mail] send %s code to %s failed: %v", scene, to, err)
		}
	}()
}

// SendRegisterCode 向指定邮箱发送注册验证码。
//
// 取舍：邮箱已注册时立即返回 ErrEmailTaken，既省 SMTP 配额，
// 也让用户尽早知道该邮箱不能再用。代价是泄露"该邮箱已注册"——
// 对短链服务而言，这个信息泄露的危害远低于被当成免费发信网关刷别人的邮箱。
func (s *AuthService) SendRegisterCode(ctx context.Context, rawEmail string) error {
	email := normalizeEmail(rawEmail)
	if err := validateEmail(email); err != nil {
		return err
	}
	// 域名校验放在发信之前：不在名单内就根本不发，省一次 SMTP 往返，
	// 也让用户在等待邮件之前就知道这个邮箱不能用。
	if !s.isDomainAllowed(email) {
		return ErrEmailDomainNotAllowed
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

	return s.issueCode(ctx, cache.PurposeRegister, mail.SceneRegister, email)
}

// SendResetPasswordCode 向已注册邮箱发送重置密码验证码。
//
// 与注册发码相反：这次必须确认邮箱**存在**，否则任意邮箱都能触发发信，
// 服务就成了免费的邮件发送器。因此"邮箱未注册"要明确告诉用户——
// 口径与注册发码对称（那边"已存在"报错，这边"不存在"报错），
// 两个接口合起来看，攻击者无法通过它们学到比注册页更多的东西。
func (s *AuthService) SendResetPasswordCode(ctx context.Context, rawEmail string) error {
	email := normalizeEmail(rawEmail)
	if err := validateEmail(email); err != nil {
		return err
	}
	if s.mailer == nil {
		return ErrMailNotConfigured
	}

	if _, err := s.repo.FindByEmail(ctx, email); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrEmailNotRegistered
		}
		return ErrQueryDBFailed
	}

	return s.issueCode(ctx, cache.PurposeResetPassword, mail.SceneResetPassword, email)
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
	// 发码时已拦过一次，这里是最终防线：绕过发码直接提交注册同样会被拒绝。
	if !s.isDomainAllowed(email) {
		return nil, ErrEmailDomainNotAllowed
	}
	if err := validatePassword(p.Password); err != nil {
		return nil, err
	}
	if p.Code == "" {
		return nil, ErrEmailCodeInvalid
	}

	// 先校验并消费验证码。GetDel 语义：无论成功与否，这个码都不再可用。
	ok, err := s.codes.Verify(ctx, cache.PurposeRegister, email, p.Code)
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

// ResetPassword 通过邮箱验证码重置密码（忘记密码，无需登录）。
//
// 顺序：格式校验 → 查账号 → 消费验证码 → 改密 → 作废旧令牌。
// 验证码用 reset 用途的键，注册码在这里无效——这是防止
// "拿到注册码就能改别人密码"的关键隔离。
func (s *AuthService) ResetPassword(ctx context.Context, rawEmail, code, newPassword string) error {
	email := normalizeEmail(rawEmail)
	if err := validateEmail(email); err != nil {
		return err
	}
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	if code == "" {
		return ErrEmailCodeInvalid
	}

	user, err := s.repo.FindByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrEmailNotRegistered
		}
		return ErrQueryDBFailed
	}

	ok, err := s.codes.Verify(ctx, cache.PurposeResetPassword, email, code)
	if err != nil {
		return ErrQueryDBFailed
	}
	if !ok {
		return ErrEmailCodeInvalid
	}

	return s.applyNewPassword(ctx, user.ID, newPassword)
}

// ChangePassword 已登录用户修改密码（需要提供当前密码）。
//
// 当前密码错误返回 ErrOldPasswordWrong（映射 400），**绝不能返回 401**：
// 前端把受保护接口的 401 统一当作"会话过期"，会清凭证跳登录页；
// 用户只是输错当前密码，不该因此被踢出去重新登录。
func (s *AuthService) ChangePassword(ctx context.Context, userID uint64, oldPassword, newPassword string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	if oldPassword == "" {
		return ErrOldPasswordWrong
	}

	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// 令牌合法但用户已不存在（被删号）。按凭证无效处理，
			// 让前端走"重新登录"流程，而不是暴露内部状态。
			return ErrInvalidCredentials
		}
		return ErrQueryDBFailed
	}

	if !utils.CheckPasswordHash(oldPassword, user.PasswordHash) {
		return ErrOldPasswordWrong
	}
	// 新旧密码相同：直接拒绝，避免用户以为改了、实际没变。
	if utils.CheckPasswordHash(newPassword, user.PasswordHash) {
		return ErrSamePassword
	}

	return s.applyNewPassword(ctx, userID, newPassword)
}

// applyNewPassword 落库新密码并作废该用户的全部旧令牌。
func (s *AuthService) applyNewPassword(ctx context.Context, userID uint64, newPassword string) error {
	hash, err := utils.HashPassword(newPassword)
	if err != nil {
		return ErrPasswordHash
	}
	if err := s.repo.UpdatePassword(ctx, userID, hash); err != nil {
		return ErrQueryDBFailed
	}
	s.revokeTokens(userID)
	return nil
}

// revokeTokens 作废该用户已签发的令牌。
//
// 失败不回滚密码：密码已经改成功了，回滚会让用户以为没改成。
// 代价是 Redis 故障期间旧令牌能活到自然过期——这需要靠日志发现，
// 属于"可用性优先"的取舍，已记录在文档的已知限制里。
func (s *AuthService) revokeTokens(userID uint64) {
	if s.revoker == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), revokeTimeout)
	defer cancel()

	if err := s.revoker.Revoke(ctx, userID); err != nil {
		log.Printf("[auth] revoke tokens for user %d failed: %v", userID, err)
	}
}
