package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"007-super-agent/internal/config"
)

// F2 前置核查的单测：只验「查得对、不乱报、有上限」三条，不测网络外部站点。

func TestPrecheckFactsFromLocalState(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	trash := filepath.Join(dataDir, "trash")
	if err := os.MkdirAll(trash, 0o755); err != nil {
		t.Fatalf("建 trash: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := os.WriteFile(filepath.Join(trash, fmt.Sprintf("f%d.txt", i)), []byte("x\n"), 0o600); err != nil {
			t.Fatalf("写 trash 文件: %v", err)
		}
	}
	doc := filepath.Join(root, "report.md")
	if err := os.WriteFile(doc, []byte("a\nb\nc\n"), 0o600); err != nil {
		t.Fatalf("写 report.md: %v", err)
	}

	d := &daemon{cfg: &config.Config{DataDir: dataDir}}
	// 用短相对路径 ./report.md：Windows 的 t.TempDir() 绝对路径很长，
	// 单条事实会被 80 字上限截断，测不到「3 行」这段。
	oldwd, wdErr := os.Getwd()
	if wdErr != nil {
		t.Fatalf("getwd: %v", wdErr)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(oldwd) }()
	// doc 仍在 root 下，确认它会落到这个相对路径上。
	if _, err := os.Stat(doc); err != nil {
		t.Fatalf("report.md 不存在: %v", err)
	}
	facts := d.precheck("先看下 ./report.md，再看 trash 里还剩多少")
	joined := strings.Join(facts, " | ")

	if !strings.Contains(joined, "report.md 存在（3 行") {
		t.Fatalf("应报出文件真实行数，得到：%s", joined)
	}
	if !strings.Contains(joined, "data/trash 现有 3 个条目") {
		t.Fatalf("应报出 trash 真实条目数，得到：%s", joined)
	}
}

func TestPrecheckSkipsRoutePrefix(t *testing.T) {
	d := &daemon{}
	for _, f := range d.precheck("/audit /root/super-agent-007") {
		if strings.Contains(f, "/audit") {
			t.Fatalf("路由前缀不该当成路径查：%s", f)
		}
	}
}

func TestPrecheckReportsMissingFile(t *testing.T) {
	d := &daemon{}
	// 用短的不存在绝对路径：Windows 的 t.TempDir() 绝对路径太长，
	// 事实会被 80 字上限截断，「不存在」三个字会丢。
	missing := missingAbsPathForTest()
	facts := d.precheck("读一下 " + missing)
	if len(facts) == 0 || !strings.Contains(facts[0], "不存在") {
		t.Fatalf("绝对路径不存在应报一声，得到：%v", facts)
	}
}

func TestPrecheckCapsFactCount(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := 0; i < 10; i++ {
		p := filepath.Join(root, fmt.Sprintf("f%d.txt", i))
		if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
			t.Fatalf("写文件: %v", err)
		}
		b.WriteString(p + " ")
	}
	facts := (&daemon{}).precheck(b.String())
	if len(facts) > precheckMaxFacts {
		t.Fatalf("事实条数应 ≤%d，得到 %d", precheckMaxFacts, len(facts))
	}
	total := 0
	for _, f := range facts {
		total += len([]rune(f))
	}
	if total > precheckMaxTotal+precheckMaxFacts {
		t.Fatalf("合计字数失控：%d", total)
	}
}

func TestPrecheckOpenPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("本机不支持建监听：%v", err)
	}
	defer func() { _ = ln.Close() }()
	addr := ln.Addr().String()
	facts := (&daemon{}).precheck("连 " + addr + " 看看")
	joined := strings.Join(facts, " | ")
	if !strings.Contains(joined, "可连通") {
		t.Fatalf("开的端口应报可连通，得到：%s", joined)
	}
}

func TestPrecheckEmptyAndNoDataDir(t *testing.T) {
	d := &daemon{}
	if got := d.precheck("   "); len(got) != 0 {
		t.Fatalf("空原话不该产出事实：%v", got)
	}
	// 没有 data 目录时不能 panic，也不能编出「0 个条目」。
	if got := d.precheck("看下 trash 和 artifacts"); len(got) != 0 {
		t.Fatalf("无数据目录时不该编事实：%v", got)
	}
}

func TestLooksHostPort(t *testing.T) {
	yes := []string{"127.0.0.1:6262", "localhost:8080", "007.waimaoka.com:443", "db.internal:5432"}
	no := []string{"10:30", "3:1", "http://x", "abc", "192.168.1.1:999999", "a:b"}
	for _, s := range yes {
		if !looksHostPort(s) {
			t.Fatalf("%q 应判为 host:port", s)
		}
	}
	for _, s := range no {
		if looksHostPort(s) {
			t.Fatalf("%q 不该判为 host:port", s)
		}
	}
}
