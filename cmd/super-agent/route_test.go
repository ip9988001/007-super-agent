package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestNormalizeRoute 是别名归一的判定表：只认「句首触发词」与
// 「动词 + 触发词」，句中出现一律不动（不猜）。
func TestNormalizeRoute(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"rea --version", "/rea --version", true},
		{"用 rea 分析这个二进制", "/rea 分析这个二进制", true},
		{"用rea 分析这个二进制", "/rea 分析这个二进制", true},
		{"帮我跑 audit /tmp", "/audit /tmp", true},
		{"审计一下这个目录", "/audit 一下这个目录", true},
		{"seo 体检 https://example.com", "/seo 体检 https://example.com", true},
		{"ui 检查这个页面", "/ui 检查这个页面", true},
		{"design 出个方向", "/design 出个方向", true},
		{"codegraph status .", "/graph status .", true},

		{"这个 seo 报告不错", "这个 seo 报告不错", false},       // 句中出现不动
		{"/rea --version", "/rea --version", false}, // 已经是前缀，不重复归一
		{"用 rea", "用 rea", false},                   // 没有剩余内容
		{"帮我看看这个二进制", "帮我看看这个二进制", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := normalizeRoute(c.in)
		if ok != c.wantOK || got != c.want {
			t.Errorf("normalizeRoute(%q) = (%q,%v)，want (%q,%v)", c.in, got, ok, c.want, c.wantOK)
		}
	}
}

// TestCapabilityHint 是指名能力外壳：三个需要判断的前缀要带
// 能力文件路径 + 三号旧路径的替换硬约束；其它前缀不命中。
func TestCapabilityHint(t *testing.T) {
	root := t.TempDir()
	got, ok := capabilityHint("/seo https://example.com", root)
	if !ok {
		t.Fatal("/seo 应命中指名能力")
	}
	for _, want := range []string{
		filepath.Join(root, "tools", "capabilities", "03-SEO与内容", "S-seo-gateway.md"),
		filepath.Join(root, "tools", "capabilities", "03-SEO与内容", "G-geo-seo-aeo.md"),
		"任务：https://example.com",
		"能力 md 里的路径已按本机校准",
		"curl --compressed",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("指名能力外壳缺 %q：\n%s", want, got)
		}
	}

	for _, c := range []struct {
		in     string
		wantOK bool
	}{
		{"/ui https://example.com", true},
		{"/design brand /tmp/x", true},
		{"/rea --version", false},
		{"/audit /tmp", false},
		{"/seo", false},
		{"/seo-x something", false},
		{"seo 体检", false},
	} {
		if _, ok := capabilityHint(c.in, root); ok != c.wantOK {
			t.Errorf("capabilityHint(%q) ok=%v，want %v", c.in, ok, c.wantOK)
		}
	}
}

// TestRouteAliasFeedsTier0：别名归一 + 直出闸门串起来要能通
// （"用 rea --version" → /rea --version → 直出）。
func TestRouteAliasFeedsTier0(t *testing.T) {
	norm, ok := normalizeRoute("用 rea --version")
	if !ok || norm != "/rea --version" {
		t.Fatalf("归一失败：%q %v", norm, ok)
	}
}
