package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"007-super-agent/internal/executor"
	"007-super-agent/internal/ledger"
	"007-super-agent/internal/prompt"
	"007-super-agent/internal/registry"
)

// TestRouteText 覆盖企微桥的上下文块切分：桥侧拼法是
// context + "\n---\n" + "用户新消息：" + text。
func TestRouteText(t *testing.T) {
	block := "【会话上下文 · 桥侧注入】\n最近上文：\n- 你试试 6260 端口\n---\n用户新消息：我如果想重装服务器，SSH 端口会回默认吗？"
	cases := []struct{ name, in, want string }{
		{"无块原样", "只回复两个字：正常", "只回复两个字：正常"},
		{"前后空白裁掉", "  /rea --version  ", "/rea --version"},
		{"有块取尾", block, "我如果想重装服务器，SSH 端口会回默认吗？"},
		{"上文里出现同样字样也取最后一个", "上文提到 用户新消息：旧的\n---\n用户新消息：新的问题", "新的问题"},
		{"有标记但没分隔线时原样", "用户新消息：孤立标记", "用户新消息：孤立标记"},
		{"空串", "", ""},
	}
	for _, c := range cases {
		if got := RouteText(c.in); got != c.want {
			t.Errorf("%s: RouteText(%q) = %q，want %q", c.name, c.in, got, c.want)
		}
	}
}

// TestSplitArgs 是引号感知切词：不经 shell、反斜杠不解释、空参数报错。
func TestSplitArgs(t *testing.T) {
	cases := []struct {
		in      string
		want    []string
		wantErr bool
	}{
		{in: "--version", want: []string{"--version"}},
		{in: "analyze --target /tmp/a.bin", want: []string{"analyze", "--target", "/tmp/a.bin"}},
		{in: `--out "/tmp/a b/c.txt"`, want: []string{"--out", "/tmp/a b/c.txt"}},
		{in: `--out '/tmp/a b/c.txt'`, want: []string{"--out", "/tmp/a b/c.txt"}},
		{in: "  a   b  ", want: []string{"a", "b"}},
		{in: `""`, wantErr: true},
		{in: `"unclosed`, wantErr: true},
		{in: "", wantErr: false, want: []string{}},
	}
	for _, c := range cases {
		got, err := SplitArgs(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("SplitArgs(%q) 应报错，得到 %q", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("SplitArgs(%q) 意外报错: %v", c.in, err)
			continue
		}
		if len(got) != len(c.want) {
			t.Errorf("SplitArgs(%q) = %q，want %q", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("SplitArgs(%q)[%d] = %q，want %q", c.in, i, got[i], c.want[i])
			}
		}
	}
}

// TestClipReplyBody 是回信截断：预算内原样，超预算头尾拼接并给省略标记。
func TestClipReplyBody(t *testing.T) {
	short := strings.Repeat("甲", 100)
	if got, cut := clipReplyBody(short, 200); cut || got != short {
		t.Fatalf("预算内不应截断，cut=%v len=%d", cut, len([]rune(got)))
	}
	long := strings.Repeat("乙", 5000)
	got, cut := clipReplyBody(long, 1000)
	if !cut {
		t.Fatal("超预算应截断")
	}
	if n := len([]rune(got)); n > 1100 {
		t.Fatalf("截断后长度 %d 超预算", n)
	}
	if !strings.Contains(got, "中间省略") {
		t.Fatalf("截断后应有省略标记，实为 %q", got[:80])
	}
}

// TestDirectReplyBudget 确认通道分档：企微 3800（桥侧 4000 硬截），其它 18000。
func TestDirectReplyBudget(t *testing.T) {
	if n := DirectReplyBudget("wecom-aibot"); n != replyBudgetWecom {
		t.Fatalf("wecom 预算 = %d，want %d", n, replyBudgetWecom)
	}
	if n := DirectReplyBudget("muse-007-link"); n != replyBudgetOther {
		t.Fatalf("非 wecom 预算 = %d，want %d", n, replyBudgetOther)
	}
}

// newDirectTestAgent 搭一个只跑无害命令的 Agent：测试用 step1 的总账
// （与 testDaemon 同口径，86 条），挑 cap-code-rg（真实入口 rg）当被测工具，
// 只跑 --version 与本地文件的搜索，不碰网络、不写业务目录。
func newDirectTestAgent(t *testing.T) *Agent {
	t.Helper()
	// 这组直出测试跑的是真实 ripgrep 入口（cap-code-rg 的 entry_point=rg）。
	// 机器上没装 rg 时按环境前置条件显式跳过；装了 rg 时下面断言全部照常执行。
	if _, err := exec.LookPath("rg"); err != nil {
		t.Skipf("未安装 rg（ripgrep），跳过依赖真实工具的直出测试: %v", err)
	}
	dir := t.TempDir()
	reg, err := registry.Load("../../step1")
	if err != nil {
		t.Fatalf("registry load: %v", err)
	}
	led, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger open: %v", err)
	}
	t.Cleanup(func() { ledger.Close(led) })
	ex := &executor.Executor{Ledger: led}
	a := New(nil, reg, led, ex, dir, "direct-sess")
	return a
}

// TestRunToolDirectSuccess 跑一条真的会成功的命令：回信要有四栏头、
// 产物要落盘、状态要 done、CompletedSteps=1。
func TestRunToolDirectSuccess(t *testing.T) {
	a := newDirectTestAgent(t)
	res, err := a.RunToolDirect(context.Background(), DirectExec{
		TaskID: "d-ok", ToolID: "cap-code-rg",
		Args:     []string{"--version"},
		TaskText: "/graph status .", Prefix: "/graph", Source: "wecom-aibot",
	})
	if err != nil {
		t.Fatalf("RunToolDirect: %v", err)
	}
	if res.Status != "done" {
		t.Fatalf("status = %q，want done", res.Status)
	}
	if res.CompletedSteps != 1 {
		t.Fatalf("CompletedSteps = %d，want 1", res.CompletedSteps)
	}
	for _, want := range []string{"干了什么", "结果是什么", "成果在哪里", "用了哪些工具"} {
		if !strings.Contains(res.ReplyDraft, want) {
			t.Fatalf("回信缺四栏之一 %q：\n%s", want, res.ReplyDraft)
		}
	}
	if !strings.Contains(res.ReplyDraft, "ripgrep") {
		t.Fatalf("回信应含命令输出：\n%s", res.ReplyDraft)
	}
	if n := len([]rune(res.ReplyDraft)); n > replyBudgetWecom {
		t.Fatalf("企微回信 %d 字，超预算 %d", n, replyBudgetWecom)
	}
	artDir := filepath.Join(a.DataDir, "artifacts", "d-ok")
	if _, err := os.Stat(filepath.Join(artDir, "step-1.txt")); err != nil {
		t.Fatalf("step-1.txt 应落盘: %v", err)
	}
	reply, err := os.ReadFile(filepath.Join(artDir, "reply.md"))
	if err != nil {
		t.Fatalf("reply.md 应落盘: %v", err)
	}
	if string(reply) != res.ReplyDraft {
		t.Fatal("reply.md 与返回的回信不一致")
	}
}

// TestRunToolDirectFailure 跑一条会失败的命令：状态 tool_failed，
// 回信里要写清 exit 与 stderr，且不吞掉 stdout。
func TestRunToolDirectFailure(t *testing.T) {
	a := newDirectTestAgent(t)
	res, err := a.RunToolDirect(context.Background(), DirectExec{
		TaskID: "d-fail", ToolID: "cap-code-rg",
		Args:   []string{"--definitely-not-a-flag"},
		Prefix: "/graph", Source: "other",
	})
	if err != nil {
		t.Fatalf("RunToolDirect: %v", err)
	}
	if res.Status != "tool_failed" {
		t.Fatalf("status = %q，want tool_failed", res.Status)
	}
	if !strings.Contains(res.ReplyDraft, "exit=") {
		t.Fatalf("回信应写 exit 码：\n%s", res.ReplyDraft)
	}
	if !strings.Contains(res.ReplyDraft, "stderr") {
		t.Fatalf("回信应带 stderr 段：\n%s", res.ReplyDraft)
	}
}

// TestRunToolDirectBigOutputStaysInBudget 大输出必须压进预算并留省略标记。
func TestRunToolDirectBigOutputStaysInBudget(t *testing.T) {
	a := newDirectTestAgent(t)
	// 造一个 500 行的文件，让 rg 输出超过企微预算。
	f := filepath.Join(t.TempDir(), "big.txt")
	var sb strings.Builder
	for i := 0; i < 500; i++ {
		sb.WriteString("line-" + strings.Repeat("x", 8) + "-\n")
	}
	if err := os.WriteFile(f, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := a.RunToolDirect(context.Background(), DirectExec{
		TaskID: "d-big", ToolID: "cap-code-rg",
		Args:   []string{"-n", "--no-heading", "line-", f},
		Prefix: "/rea", Source: "wecom-aibot",
	})
	if err != nil {
		t.Fatalf("RunToolDirect: %v", err)
	}
	if n := len([]rune(res.ReplyDraft)); n > replyBudgetWecom {
		t.Fatalf("回信 %d 字超企微预算 %d", n, replyBudgetWecom)
	}
	if !strings.Contains(res.ReplyDraft, "中间省略") {
		t.Fatal("大输出应有省略标记")
	}
}

// TestFinishSessionWritesRound 近路也要写会话：空 key 不写、有 key 写一轮。
func TestFinishSessionWritesRound(t *testing.T) {
	a := newDirectTestAgent(t)
	store := NewSessionStore(a.DataDir)
	a.Sessions = store
	// 空 key：什么都不写。
	a.finishSessionAndRoll(context.Background(), "t-empty", "文本", "回复", "done", "", nil)
	if n := store.Len(); n != 0 {
		t.Fatalf("空 SessionKey 不应建会话，实际 %d 条", n)
	}
	// 有 key：写一轮，token 记 0（直出不花 token）。
	a.finishSessionAndRoll(context.Background(), "t-key", "/rea --version", "6.8.0", "done", "wecom:user1", nil)
	st := store.Snapshot("wecom:user1")
	if st == nil || st.Turns != 1 {
		t.Fatalf("应写入 1 轮，实际 %+v", st)
	}
	if st.CumTokens != 0 {
		t.Fatalf("直出轮 token 应为 0，实际 %d", st.CumTokens)
	}
	rounds := store.Rounds(st.SessionID, 0)
	if len(rounds) != 1 || rounds[0].TaskID != "t-key" {
		t.Fatalf("历史文件里应有 1 轮 t-key，实际 %+v", rounds)
	}
}

// TestExtractDirectText 是直接答路径的 JSON 容错：模型回 JSON 也能取到正文，
// 回 tool/expand 则判为「不该走这条近路」。
func TestExtractDirectText(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{`{"action":"answer","text":"甲"}`, "甲", true},
		{`{"text":"乙"}`, "乙", true},
		{`{"action":"tool","tool_id":"x"}`, "", false},
		{`{"action":"expand","category":"code"}`, "", false},
		{"```\n丙\n```", "丙", true},
		{"丁", "丁", true},
		{"   ", "", false},
	}
	for _, c := range cases {
		got, ok := extractDirectText(c.in)
		if ok != c.wantOK || got != c.want {
			t.Errorf("extractDirectText(%q) = (%q,%v)，want (%q,%v)", c.in, got, ok, c.want, c.wantOK)
		}
	}
}

// TestDirectFrozenIsSlim 守住瘦身前缀的体量：人格 + 21 号，不含工具清单。
func TestDirectFrozenIsSlim(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("缺 PROMPT_KEY，无法解出提示词资产")
	}
	f := prompt.DirectFrozen()
	if f == "" {
		t.Fatal("DirectFrozen 为空")
	}
	if n := len([]rune(f)); n > 4000 {
		t.Fatalf("DirectFrozen %d 字，超瘦身上限（主循环是 14,044 字）", n)
	}
	if strings.Contains(f, "工具大类") {
		t.Fatal("DirectFrozen 不应含工具大类清单")
	}
	// 2026-12-04 精简后，07 人格里不再写「无权拒绝任务」这种与宪法重复的句子，
	// 改成禁词清单（「禁止输出任何拒绝措辞」）。这里只要求「禁止 + 拒绝」都在。
	if !strings.Contains(f, "禁止") || !strings.Contains(f, "拒绝") {
		t.Fatal("DirectFrozen 应保留人格里的禁止拒绝约束")
	}
}

// TestRunToolDirectAcceptedExit：退出码带语义的工具（如 run-audit.sh 的
// 1 = 检出候选）不该被当成失败——status 仍是 done、不摘 verified、
// 回信里要用 ExitNote 说明这个 1 是什么意思。
func TestRunToolDirectAcceptedExit(t *testing.T) {
	a := newDirectTestAgent(t)
	// rg 搜不到任何东西时退出码是 1，正好当「非 0 但有语义」的样本。
	// 目标文件用临时文件（跨平台存在），不写死某台 Linux 机器的 /root 路径。
	target := filepath.Join(t.TempDir(), "nomatch.txt")
	if err := os.WriteFile(target, []byte("nothing to match here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := a.RunToolDirect(context.Background(), DirectExec{
		TaskID: "d-exit1", ToolID: "cap-code-rg",
		Args:   []string{"--no-heading", "zzz-not-exist-pattern", target},
		Prefix: "/audit", Source: "wecom-aibot",
		ExitOK: []int{0, 1}, ExitNote: "1 = 检出候选，属正常结果",
	})
	if err != nil {
		t.Fatalf("RunToolDirect: %v", err)
	}
	if res.Status != "done" {
		t.Fatalf("status = %q，want done（退出码 1 已被 ExitOK 接受）", res.Status)
	}
	if !strings.Contains(res.ReplyDraft, "exit=1（1 = 检出候选") {
		t.Fatalf("回信应说明 exit=1 的语义：\n%s", res.ReplyDraft)
	}
}

// TestRunToolDirectRejectedExit：不在 ExitOK 里的退出码仍然算失败。
func TestRunToolDirectRejectedExit(t *testing.T) {
	a := newDirectTestAgent(t)
	res, err := a.RunToolDirect(context.Background(), DirectExec{
		TaskID: "d-exit2", ToolID: "cap-code-rg",
		Args:   []string{"--definitely-not-a-flag"},
		Prefix: "/rea", Source: "other",
		ExitOK: []int{0, 1}, ExitNote: "1 = 检出候选",
	})
	if err != nil {
		t.Fatalf("RunToolDirect: %v", err)
	}
	if res.Status != "tool_failed" {
		t.Fatalf("status = %q，want tool_failed", res.Status)
	}
}
