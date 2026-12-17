package cache

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// 邮箱验证码相关的 Redis 键前缀。三类键职责不同，互不复用：
//   - code:     验证码本身，有效期内可校验，校验成功即删除（防重放）
//   - cooldown: 单邮箱发送冷却，防"连点重发"压垮 SMTP 与骚扰收件人
//   - daily:    单邮箱每日发送上限，防把服务当免费发信网关刷别人的邮箱
const (
	emailCodePrefix     = "sniplink:email:code:"
	emailCooldownPrefix = "sniplink:email:cooldown:"
	emailDailyPrefix    = "sniplink:email:daily:"
)

// Purpose 验证码用途。
//
// 为什么必须区分：注册码和重置密码码是两种不同权限的凭证。
// 若共用一个键，攻击者只要诱导用户"注册"（实际邮箱已注册会失败，但码已下发），
// 就能拿这个码去重置该邮箱账号的密码——等于把注册流程变成越权入口。
// 键名带 purpose 后，两类码在物理上互不通用。
type Purpose string

const (
	PurposeRegister      Purpose = "register"
	PurposeResetPassword Purpose = "reset"
)

// ErrEmailCooldown 冷却期内重复请求发送验证码。
var ErrEmailCooldown = errors.New("email code cooldown")

// ErrEmailDailyLimitExceeded 该邮箱今日发码次数已达上限。
var ErrEmailDailyLimitExceeded = errors.New("email daily limit exceeded")

// EmailCodeStore 邮箱验证码的存取。
// 沿用 GuestQuota 的范式：键名自带过期语义，靠 Redis TTL 自清理，不依赖任何后台任务。
type EmailCodeStore struct {
	rdb        *redis.Client
	codeTTL    time.Duration
	cooldown   time.Duration
	dailyLimit int
}

// NewEmailCodeStore 构造验证码存储。
// ttl 为验证码有效期，cooldown 为同一邮箱两次发送的最小间隔，dailyLimit 为单邮箱每日上限。
func NewEmailCodeStore(rdb *redis.Client, ttl, cooldown time.Duration, dailyLimit int) *EmailCodeStore {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if cooldown <= 0 {
		cooldown = 60 * time.Second
	}
	if dailyLimit <= 0 {
		dailyLimit = 10
	}
	return &EmailCodeStore{
		rdb:        rdb,
		codeTTL:    ttl,
		cooldown:   cooldown,
		dailyLimit: dailyLimit,
	}
}

// TTL 返回验证码有效期，供调用方在邮件正文里展示"几分钟内有效"。
func (s *EmailCodeStore) TTL() time.Duration { return s.codeTTL }

// codeKey 拼出某用途的验证码键。
func codeKey(p Purpose, email string) string {
	return emailCodePrefix + string(p) + ":" + email
}

// Save 保存验证码并占用一次"发送额度"。
//
// 顺序有意为之：先检查冷却 → 再自增当日计数 → 最后写码。
// 冷却键用 SETNX 实现原子占位，若两个请求同时到达，只有一个能拿到，
// 另一个立即返回 ErrEmailCooldown，不会出现"两次都发出去"。
// 计数超限时回滚冷却键，避免用户因一次配额耗尽而被额外锁 60 秒。
//
// 冷却与日配额**不区分用途**：它们约束的是"这个邮箱被发信的频率"，
// 注册码和重置码共用一份额度，否则攻击者可以借两种用途把上限翻倍。
func (s *EmailCodeStore) Save(ctx context.Context, p Purpose, email, code string, now time.Time) error {
	cooldownKey := emailCooldownPrefix + email
	ok, err := s.rdb.SetNX(ctx, cooldownKey, "1", s.cooldown).Result()
	if err != nil {
		return err
	}
	if !ok {
		return ErrEmailCooldown
	}

	dailyKey := emailDailyPrefix + email + ":" + now.Format("20060102")
	count, err := s.rdb.Incr(ctx, dailyKey).Result()
	if err != nil {
		s.releaseCooldown(ctx, cooldownKey)
		return err
	}
	if count == 1 {
		// 仅在首次自增时设置 TTL。取 48h 而非 24h，理由与 GuestQuota 相同：
		// "一天"由键名中的日期保证，TTL 只是给过气键安排内存清理时间，
		// 多留一天缓冲以容忍多实例时钟偏差。
		if err := s.rdb.Expire(ctx, dailyKey, 48*time.Hour).Err(); err != nil {
			s.releaseCooldown(ctx, cooldownKey)
			return err
		}
	}
	if count > int64(s.dailyLimit) {
		s.releaseCooldown(ctx, cooldownKey)
		return ErrEmailDailyLimitExceeded
	}

	if err := s.rdb.Set(ctx, codeKey(p, email), code, s.codeTTL).Err(); err != nil {
		s.releaseCooldown(ctx, cooldownKey)
		return err
	}
	return nil
}

// releaseCooldown 尽力释放冷却键，失败不影响主流程错误返回。
func (s *EmailCodeStore) releaseCooldown(ctx context.Context, key string) {
	_ = s.rdb.Del(ctx, key).Err()
}

// Verify 校验并消费验证码。
//
// 用 GetDel 原子取值删除：无论校验成功还是失败，验证码都只能被尝试一次。
// 这是刻意的取舍——防止攻击者对同一个六位码做暴力枚举（若不删，攻击者可在
// 10 分钟内试 100 万种组合）；代价是用户输错一次就要重新获取，属于可接受体验。
func (s *EmailCodeStore) Verify(ctx context.Context, p Purpose, email, code string) (bool, error) {
	stored, err := s.rdb.GetDel(ctx, codeKey(p, email)).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			// 键不存在 = 未发送过或已过期，统一视为校验失败。
			return false, nil
		}
		return false, err
	}
	return stored == code, nil
}

// PeekCooldown 返回剩余冷却秒数，0 表示已可再次发送。
// 仅用于给前端展示"xx 秒后可重发"，不参与发送决策（决策由 Save 的 SETNX 保证）。
func (s *EmailCodeStore) PeekCooldown(ctx context.Context, email string) (int64, error) {
	ttl, err := s.rdb.TTL(ctx, emailCooldownPrefix+email).Result()
	if err != nil {
		return 0, err
	}
	if ttl < 0 {
		return 0, nil
	}
	return int64(ttl.Seconds()), nil
}
