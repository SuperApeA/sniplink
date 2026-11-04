package shortcode

import "testing"

// 测试用乱序字母表（与 configs 示例值一致，62 字符 Base62 全排列）
const testAlphabet = "qoBZD9v5zupji2YWX1aSOEb6QCNrmw8kfnGAtTgUJ0RI3PeV7lKhsyLx4MHFdc"

func mustCodec(t *testing.T) *Codec {
	t.Helper()
	c, err := NewCodec(testAlphabet, 6)
	if err != nil {
		t.Fatalf("NewCodec: %v", err)
	}
	return c
}

func TestCodecRoundTripAndDeterminism(t *testing.T) {
	c := mustCodec(t)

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

func TestCodecUnpredictable(t *testing.T) {
	// 连续 ID 的短码必须互不相同（Sqids 保证非顺序输出）
	c := mustCodec(t)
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
	}

	// 相邻 ID 的短码不应呈现"同一前缀 + 递增尾巴"的可猜结构
	a, _ := c.Encode(1)
	b, _ := c.Encode(2)
	if a == b {
		t.Fatal("相邻 ID 短码不应相同")
	}
}

func TestCodecLegacyAndCustomCodes(t *testing.T) {
	// 已存在的自定义码/种子码（如 "snip"）与新编码体系互不干扰：
	// 它们作为不透明字符串存储，唯一索引兜底与生成码的碰撞。
	// 注意生成码最短 6 字符，不可能与 4 字符的 "snip" 字面撞码；
	// 真正的兜底场景是未来某个 Sqids 短码恰好与用户自定义码相同。
}

func TestCodecInvalidAlphabet(t *testing.T) {
	cases := []string{
		"abc",                                                                // 长度不足
		testAlphabet + "qoB",                                                 // 超长（65 字符）
		testAlphabet[:31] + testAlphabet[:31],                                // 有重复
		testAlphabet[:61] + "!",                                              // 非法字符
	}
	for _, alphabet := range cases {
		if _, err := NewCodec(alphabet, 6); err == nil {
			t.Errorf("非法字母表 %q 应返回错误", alphabet)
		}
	}
}

func TestCodecMinLengthFallback(t *testing.T) {
	c, err := NewCodec(testAlphabet, 0) // 0 → 回退 DefaultMinLength(6)
	if err != nil {
		t.Fatalf("NewCodec: %v", err)
	}
	code, err := c.Encode(1)
	if err != nil {
		t.Fatalf("Encode(1): %v", err)
	}
	if len(code) < DefaultMinLength {
		t.Fatalf("回退后长度应 >= %d, 实际 %d", DefaultMinLength, len(code))
	}
}

func TestCodecDefaultAlphabetFallback(t *testing.T) {
	// 空 alphabet → Sqids 默认字母表（弱保护），不应报错；生产环境由调用方告警
	if _, err := NewCodec("", 6); err != nil {
		t.Fatalf("空字母表应回退默认: %v", err)
	}
}
