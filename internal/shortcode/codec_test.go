package shortcode

import (
	"strings"
	"testing"
)

func TestCodecRoundTripAndDeterminism(t *testing.T) {
	c := NewCodec()

	for _, n := range []uint64{1, 2, 62, 1000000, 18446744073709551615} {
		code, err := c.Encode(n)
		if err != nil {
			t.Fatalf("Encode(%d): %v", n, err)
		}
		if len(code) < DefaultMinLength {
			t.Fatalf("Encode(%d)=%q 短于最小长度 %d", n, code, DefaultMinLength)
		}
		again, _ := c.Encode(n)
		if again != code {
			t.Fatalf("确定性破坏: Encode(%d) 两次结果不同 %q vs %q", n, code, again)
		}
		back, err := c.Decode(code)
		if err != nil || back != n {
			t.Fatalf("往返失败: %d -> %q -> %d (err=%v)", n, code, back, err)
		}
	}
}

func TestCodecMinLength(t *testing.T) {
	// 小 ID 也必须达到最小长度（62^6 ≈ 568 亿的枚举空间底线）
	c := NewCodec()
	for _, n := range []uint64{1, 2, 62, 3844, 100000} {
		code, err := c.Encode(n)
		if err != nil {
			t.Fatalf("Encode(%d): %v", n, err)
		}
		if len(code) < DefaultMinLength {
			t.Fatalf("Encode(%d)=%q 短于最小长度 %d", n, code, DefaultMinLength)
		}
	}
}

func TestCodecUnpredictable(t *testing.T) {
	// 连续 ID 的短码必须互不相同（Sqids 非顺序输出），且字符集合法
	c := NewCodec()
	seen := make(map[string]bool)
	for n := uint64(1); n <= 1000; n++ {
		code, err := c.Encode(n)
		if err != nil {
			t.Fatalf("Encode(%d): %v", n, err)
		}
		if seen[code] {
			t.Fatalf("连续 ID 出现重复短码 %q", code)
		}
		seen[code] = true
		for i := 0; i < len(code); i++ {
			if strings.IndexByte(base62Chars, code[i]) < 0 {
				t.Fatalf("短码 %q 含 Base62 之外的字符 %q", code, code[i])
			}
		}
	}

	// 相邻 ID 的短码不应相同
	a, _ := c.Encode(1)
	b, _ := c.Encode(2)
	if a == b {
		t.Fatal("相邻 ID 短码不应相同")
	}
}

func TestCodecRandomAlphabetPerInstance(t *testing.T) {
	// 每次启动随机洗牌：两个实例对同一批 ID 的短码应不同
	// （62! 种排列，单码相同的概率 ≈ 1/62^6，20 个码全同的概率为 0）
	a, b := NewCodec(), NewCodec()
	for n := uint64(1); n <= 20; n++ {
		ca, _ := a.Encode(n)
		cb, _ := b.Encode(n)
		if ca == cb {
			t.Fatalf("两个实例对 ID %d 生成了相同短码 %q，随机化失效", n, ca)
		}
	}
}
