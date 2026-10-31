package shortcode

import "testing"

func TestEncode(t *testing.T) {
	cases := map[uint64]string{
		0:   "0",
		1:   "1",
		10:  "A",
		61:  "z",
		62:  "10",
		3844: "100",
	}
	for in, want := range cases {
		if got := Encode(in); got != want {
			t.Errorf("Encode(%d) = %q, 期望 %q", in, got, want)
		}
	}
}

func TestDecode(t *testing.T) {
	cases := map[string]uint64{
		"0":   0,
		"1":   1,
		"A":   10,
		"z":   61,
		"10":  62,
		"100": 3844,
	}
	for in, want := range cases {
		if got, err := Decode(in); err != nil || got != want {
			t.Errorf("Decode(%q) = (%d,%v), 期望 %d", in, got, err, want)
		}
	}
	if _, err := Decode("!!"); err == nil {
		t.Error("非法字符应返回错误")
	}
}

func TestRoundTrip(t *testing.T) {
	for _, n := range []uint64{1, 62, 123456, 999999999, 18446744073709551615} {
		if got, _ := Decode(Encode(n)); got != n {
			t.Errorf("往返失败: %d -> %d", n, got)
		}
	}
}
