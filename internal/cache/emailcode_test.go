package cache

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newTestEmailCodeStore(t *testing.T, dailyLimit int) (*EmailCodeStore, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return NewEmailCodeStore(rdb, 10*time.Minute, 60*time.Second, dailyLimit), mr
}

func TestEmailCodeSaveAndVerify(t *testing.T) {
	store, _ := newTestEmailCodeStore(t, 10)
	ctx := context.Background()

	if err := store.Save(ctx, PurposeRegister, "a@example.com", "123456", time.Now()); err != nil {
		t.Fatalf("Save: %v", err)
	}

	ok, err := store.Verify(ctx, PurposeRegister, "a@example.com", "123456")
	if err != nil || !ok {
		t.Fatalf("校验应通过, ok=%v err=%v", ok, err)
	}

	// GetDel 语义：验证码被消费后不可再用，即使码值正确。
	ok, err = store.Verify(ctx, PurposeRegister, "a@example.com", "123456")
	if err != nil || ok {
		t.Fatalf("验证码应一次性消费, ok=%v err=%v", ok, err)
	}
}

func TestEmailCodeVerifyWrongCodeConsumes(t *testing.T) {
	store, _ := newTestEmailCodeStore(t, 10)
	ctx := context.Background()

	if err := store.Save(ctx, PurposeRegister, "b@example.com", "111111", time.Now()); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// 输错也必须消费掉这个码：否则攻击者可在有效期内暴力枚举六位数。
	if ok, _ := store.Verify(ctx, PurposeRegister, "b@example.com", "999999"); ok {
		t.Fatal("错误验证码不应通过")
	}
	if ok, _ := store.Verify(ctx, PurposeRegister, "b@example.com", "111111"); ok {
		t.Fatal("输错一次后原码应失效，防止枚举")
	}
}

func TestEmailCodeExpires(t *testing.T) {
	store, mr := newTestEmailCodeStore(t, 10)
	ctx := context.Background()

	if err := store.Save(ctx, PurposeRegister, "c@example.com", "222222", time.Now()); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// 快进超过验证码 TTL，键应被 Redis 自动清除，无需任何后台任务。
	mr.FastForward(11 * time.Minute)

	ok, err := store.Verify(ctx, PurposeRegister, "c@example.com", "222222")
	if err != nil || ok {
		t.Fatalf("过期验证码应校验失败, ok=%v err=%v", ok, err)
	}
}

func TestEmailCodeCooldown(t *testing.T) {
	store, mr := newTestEmailCodeStore(t, 10)
	ctx := context.Background()

	if err := store.Save(ctx, PurposeRegister, "d@example.com", "333333", time.Now()); err != nil {
		t.Fatalf("首次发送应成功: %v", err)
	}

	// 冷却期内重复发送必须被拒。
	if err := store.Save(ctx, PurposeRegister, "d@example.com", "444444", time.Now()); !errors.Is(err, ErrEmailCooldown) {
		t.Fatalf("冷却期内应返回 ErrEmailCooldown, 实际 %v", err)
	}

	// 冷却结束后可再次发送。
	mr.FastForward(61 * time.Second)
	if err := store.Save(ctx, PurposeRegister, "d@example.com", "555555", time.Now()); err != nil {
		t.Fatalf("冷却结束后应可重发: %v", err)
	}
}

func TestEmailCodeDailyLimit(t *testing.T) {
	store, mr := newTestEmailCodeStore(t, 2)
	ctx := context.Background()
	now := time.Now()

	// 限额为 2：前两次成功，第三次在冷却解除后仍应被日配额拦住。
	for i := 0; i < 2; i++ {
		if err := store.Save(ctx, PurposeRegister, "e@example.com", "000000", now); err != nil {
			t.Fatalf("第 %d 次应成功: %v", i+1, err)
		}
		mr.FastForward(61 * time.Second)
	}
	if err := store.Save(ctx, PurposeRegister, "e@example.com", "000000", now); !errors.Is(err, ErrEmailDailyLimitExceeded) {
		t.Fatalf("超出日配额应返回 ErrEmailDailyLimitExceeded, 实际 %v", err)
	}
}

func TestEmailCodeDailyResetsNextDay(t *testing.T) {
	store, mr := newTestEmailCodeStore(t, 1)
	ctx := context.Background()

	day1 := time.Date(2026, 12, 1, 23, 0, 0, 0, time.Local)
	day2 := day1.Add(2 * time.Hour) // 跨过午夜，进入新的一天

	if err := store.Save(ctx, PurposeRegister, "f@example.com", "000000", day1); err != nil {
		t.Fatalf("第一天发送应成功: %v", err)
	}

	// 同一天再发一次：日配额已用尽（先越过 60 秒冷却，确保拦截来自配额而非冷却）。
	mr.FastForward(61 * time.Second)
	if err := store.Save(ctx, PurposeRegister, "f@example.com", "000000", day1); !errors.Is(err, ErrEmailDailyLimitExceeded) {
		t.Fatalf("同日超配额应返回 ErrEmailDailyLimitExceeded, 实际 %v", err)
	}

	// 跨到第二天：键名带日期，写入的是新键，配额从 1 重新计数。
	mr.FastForward(60 * time.Second)
	if err := store.Save(ctx, PurposeRegister, "f@example.com", "000000", day2); err != nil {
		t.Fatalf("跨日后应可再次发送: %v", err)
	}
}

func TestEmailCodeDifferentEmailsIndependent(t *testing.T) {
	store, _ := newTestEmailCodeStore(t, 1)
	ctx := context.Background()

	if err := store.Save(ctx, PurposeRegister, "g1@example.com", "111111", time.Now()); err != nil {
		t.Fatalf("第一个邮箱发送应成功: %v", err)
	}
	// 不同邮箱之间不共享冷却与配额，避免一个用户被另一个用户的请求牵连。
	if err := store.Save(ctx, PurposeRegister, "g2@example.com", "222222", time.Now()); err != nil {
		t.Fatalf("第二个邮箱应独立计数: %v", err)
	}
}

func TestPeekCooldown(t *testing.T) {
	store, mr := newTestEmailCodeStore(t, 10)
	ctx := context.Background()

	if sec, err := store.PeekCooldown(ctx, "h@example.com"); err != nil || sec != 0 {
		t.Fatalf("无冷却时应返回 0, 实际 %d err=%v", sec, err)
	}

	if err := store.Save(ctx, PurposeRegister, "h@example.com", "123456", time.Now()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	sec, err := store.PeekCooldown(ctx, "h@example.com")
	if err != nil || sec <= 0 || sec > 60 {
		t.Fatalf("冷却中应返回 1..60 秒, 实际 %d err=%v", sec, err)
	}

	mr.FastForward(61 * time.Second)
	if sec, _ := store.PeekCooldown(ctx, "h@example.com"); sec != 0 {
		t.Fatalf("冷却结束应返回 0, 实际 %d", sec)
	}
}

// 用途隔离：注册码与重置码在物理上互不通用。
// 若共用一个键，"注册下发的码"就能直接拿去改密码，等于越权通道。
func TestEmailCodePurposeIsolation(t *testing.T) {
	store, _ := newTestEmailCodeStore(t, 10)
	ctx := context.Background()

	if err := store.Save(ctx, PurposeRegister, "iso@example.com", "123456", time.Now()); err != nil {
		t.Fatalf("Save 注册码: %v", err)
	}

	// 同一个码，用重置用途去校验必须失败，且不应消费掉注册码
	if ok, err := store.Verify(ctx, PurposeResetPassword, "iso@example.com", "123456"); err != nil || ok {
		t.Fatalf("注册码不应能通过重置用途校验, ok=%v err=%v", ok, err)
	}
	// 注册用途仍可用（重置用途那次查的是另一个键，没消费它）
	if ok, err := store.Verify(ctx, PurposeRegister, "iso@example.com", "123456"); err != nil || !ok {
		t.Fatalf("注册码在注册用途下应仍然有效, ok=%v err=%v", ok, err)
	}
}

// 同邮箱两种用途共享冷却与日配额：否则两条通道各算一份，上限被翻倍。
func TestEmailCodeSharedQuotaAcrossPurposes(t *testing.T) {
	store, _ := newTestEmailCodeStore(t, 10)
	ctx := context.Background()

	if err := store.Save(ctx, PurposeRegister, "share@example.com", "111111", time.Now()); err != nil {
		t.Fatalf("注册发码应成功: %v", err)
	}
	// 立刻用重置用途再发：冷却键不分用途，应该被拦住
	if err := store.Save(ctx, PurposeResetPassword, "share@example.com", "222222", time.Now()); !errors.Is(err, ErrEmailCooldown) {
		t.Fatalf("跨用途应共享冷却, 实际 %v", err)
	}
}
