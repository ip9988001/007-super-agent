package triage

import (
	"testing"

	"007-super-agent/internal/registry"
)

// TestTier0Direct 是前缀直出的判定表：只有「白名单前缀 + 可执行候选唯一 +
// 剩余是纯 ASCII 参数」三条同时成立才允许裸跑，其余一律回落主循环。
//
// 关键的反例是 /rea 后面跟中文——实测 `rea 逆向这个二进制` 会返回
// exit=0 但内容是 COMMAND_NOT_FOUND（假成功），拿这种参数裸跑等于骗用户。
func TestTier0Direct(t *testing.T) {
	reg, err := registry.Load("../../step1")
	if err != nil {
		t.Fatalf("registry load: %v", err)
	}
	cases := []struct {
		name   string
		text   string
		wantOK bool
		wantID string
		wantPx string
		wantRs string
	}{
		{"rea 带版本参数", "/rea --version", true, "cap-code-rea", "/rea", "--version"},
		{"rea 带子命令", "/rea analyze --target /tmp/x", true, "cap-code-rea", "/rea", "analyze --target /tmp/x"},
		{"graph 带 status", "/graph status .", true, "cap-code-codegraph", "/graph", "status ."},
		{"前缀后中文路径参数也算参数（ASCII）", "/graph status /data/x", true, "cap-code-codegraph", "/graph", "status /data/x"},

		{"rea 后面是自然语言", "/rea 逆向这个二进制", false, "", "", ""},
		{"rea 只有前缀没有参数", "/rea", false, "", "", ""},
		{"rea 后面只有空白", "/rea   ", false, "", "", ""},
		{"大小写不同不命中", "/Rea --version", false, "", "", ""},
		{"前缀后直接跟字母不命中", "/reaX --version", false, "", "", ""},
		{"非前缀文本", "帮我看下这个二进制", false, "", "", ""},
		{"多候选前缀不进白名单", "/seo https://example.com", false, "", "", ""},
		{"ui 多候选不猜", "/ui https://example.com", false, "", "", ""},
		{"design 多候选不猜", "/design brand /tmp/x", false, "", "", ""},
		{"audit 进白名单", "/audit /tmp", true, "cap-code-run-audit", "/audit", "/tmp"},
		{"audit 只有前缀无参数", "/audit", false, "", "", ""},
		{"全角标点不算参数", "/rea --version，", false, "", "", ""},
	}
	for _, c := range cases {
		px, id, rest, ok := Tier0Direct(reg, c.text)
		if ok != c.wantOK {
			t.Errorf("%s: Tier0Direct(%q) ok=%v，want %v", c.name, c.text, ok, c.wantOK)
			continue
		}
		if !c.wantOK {
			continue
		}
		if id != c.wantID || px != c.wantPx || rest != c.wantRs {
			t.Errorf("%s: 得到 (%q,%q,%q)，want (%q,%q,%q)", c.name, px, id, rest, c.wantPx, c.wantID, c.wantRs)
		}
	}
}

// TestTier0DirectNilRegistry 防 nil 崩：没有总账时一律不命中。
func TestTier0DirectNilRegistry(t *testing.T) {
	if _, _, _, ok := Tier0Direct(nil, "/rea --version"); ok {
		t.Fatal("nil 总账不应命中")
	}
}

// TestArgvShaped 是形状闸门的直接测试。
func TestArgvShaped(t *testing.T) {
	yes := []string{"--version", "status .", "analyze --target /tmp/a.bin", "a b c"}
	no := []string{"", "  ", "逆向这个二进制", "--version，", "分析 /tmp/x", "1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27 28 29 30 31 32 33"}
	for _, s := range yes {
		if !argvShaped(s) {
			t.Errorf("argvShaped(%q) 应为 true", s)
		}
	}
	for _, s := range no {
		if argvShaped(s) {
			t.Errorf("argvShaped(%q) 应为 false", s)
		}
	}
}
