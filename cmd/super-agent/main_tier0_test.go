package main

import (
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"007-super-agent/internal/agent"
	"007-super-agent/internal/gateway"
	"007-super-agent/internal/prompt"

	_ "modernc.org/sqlite"
)

// 本文件是第二期 P0-1（确定性前缀直出）的入口级验收：
// 命中就裸跑、0 token；不命中/不安全/非全功能档就回落主循环。

// tier0TestDaemon 搭一个「全功能档 + 开关全开」的 daemon，模型桩照旧接上，
// 这样既能验证直出真跑了工具（模型 0 调用），也能验证回落时模型被调到。
func tier0TestDaemon(t *testing.T) (*daemon, *fakeAgentCall, string) {
	t.Helper()
	d, _, dir := testDaemon(t)
	d.shadow = false
	fc := &fakeAgentCall{}
	d.ag = agent.New(fc.call, d.reg, d.led, d.ex, dir, d.session)
	d.mode = prompt.ModeUnrestricted
	d.tier0 = true
	d.direct = true
	return d, fc, dir
}

// TestTier0DirectExecutes：/rea --version 唯一命中 → 直接裸跑 rea，
// 模型 0 调用，回信落盘，分诊账记 tier=0。
func TestTier0DirectExecutes(t *testing.T) {
	if _, err := exec.LookPath("rea"); err != nil {
		t.Skip("本机没有 rea，跳过直出实跑验收")
	}
	d, fc, dir := tier0TestDaemon(t)
	route, toolID, status := d.handleInner(gateway.Envelope{TaskID: "t0-hit", Text: "/rea --version"})
	if route != "TOOL" {
		t.Fatalf("route = %q，want TOOL（直出应标成 TOOL 而不是 AGENT）", route)
	}
	if toolID != "cap-code-rea" {
		t.Fatalf("toolID = %q，want cap-code-rea", toolID)
	}
	if status != "done" {
		t.Fatalf("status = %q，want done", status)
	}
	if fc.calls != 0 {
		t.Fatalf("直出不应调模型，实际调了 %d 次", fc.calls)
	}
	reply, err := os.ReadFile(filepath.Join(dir, "artifacts", "t0-hit", "reply.md"))
	if err != nil {
		t.Fatalf("reply.md 应落盘: %v", err)
	}
	if !strings.Contains(string(reply), "6.8.0") {
		t.Fatalf("回信应含 rea 版本号：\n%s", string(reply))
	}
	for _, want := range []string{"干了什么", "结果是什么", "成果在哪里", "用了哪些工具"} {
		if !strings.Contains(string(reply), want) {
			t.Fatalf("回信缺四栏之一 %q：\n%s", want, string(reply))
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "artifacts", "t0-hit", "step-1.txt")); err != nil {
		t.Fatalf("step-1.txt 应落盘: %v", err)
	}
	if n := countTriageRows(t, dir, "t0-hit"); n != 1 {
		t.Fatalf("分诊账应有 1 行（tier=0），实际 %d 行", n)
	}
	if n := countTier0Rows(t, dir, "t0-hit"); n != 1 {
		t.Fatalf("分诊账里 tier=0 应有 1 行，实际 %d 行", n)
	}
}

// TestTier0GatedBySafeMode：safe 档即使开关全开也必须走主循环——
// 这是「普通模式逐字节等同改造前」的门禁证明。
func TestTier0GatedBySafeMode(t *testing.T) {
	d, fc, dir := tier0TestDaemon(t)
	d.mode = prompt.ModeSafe
	route, _, _ := d.handleInner(gateway.Envelope{TaskID: "t0-safe", Text: "/rea --version"})
	if route != "AGENT" {
		t.Fatalf("safe 档 route = %q，want AGENT（不得直出）", route)
	}
	if fc.calls != 1 {
		t.Fatalf("safe 档应进主循环调模型 1 次，实际 %d 次", fc.calls)
	}
	if n := countTier0Rows(t, dir, "t0-safe"); n != 0 {
		t.Fatalf("safe 档不应产生 tier=0 分诊账，实际 %d 行", n)
	}
}

// TestTier0SwitchOff：开关关了同样走主循环（TIER0=off 的回退路径）。
func TestTier0SwitchOff(t *testing.T) {
	d, fc, _ := tier0TestDaemon(t)
	d.tier0 = false
	if route, _, _ := d.handleInner(gateway.Envelope{TaskID: "t0-off", Text: "/rea --version"}); route != "AGENT" {
		t.Fatalf("开关关闭时 route = %q，want AGENT", route)
	}
	if fc.calls != 1 {
		t.Fatalf("开关关闭时应进主循环，实际调模型 %d 次", fc.calls)
	}
}

// TestTier0FallsBackOnNaturalLanguage：/rea 后面跟中文自然语言，
// 形状闸门必须挡住（否则会拿中文当子命令，得到 exit=0 的假成功）。
func TestTier0FallsBackOnNaturalLanguage(t *testing.T) {
	d, fc, dir := tier0TestDaemon(t)
	route, _, status := d.handleInner(gateway.Envelope{TaskID: "t0-zh", Text: "/rea 逆向这个二进制"})
	if route != "AGENT" {
		t.Fatalf("中文参数应回落主循环，route = %q", route)
	}
	if fc.calls == 0 {
		t.Fatal("回落时应调模型")
	}
	if status != "done" {
		t.Fatalf("status = %q，want done", status)
	}
	if n := countTier0Rows(t, dir, "t0-zh"); n != 0 {
		t.Fatalf("回落路径不应产生 tier=0 分诊账，实际 %d 行", n)
	}
}

// TestTier0IgnoresContextBlock：企微桥拼的上下文块不能挡住前缀直出，
// 路由必须用切出来的「用户新消息：」那一段。
func TestTier0IgnoresContextBlock(t *testing.T) {
	if _, err := exec.LookPath("rea"); err != nil {
		t.Skip("本机没有 rea，跳过直出实跑验收")
	}
	d, fc, _ := tier0TestDaemon(t)
	text := "【会话上下文 · 桥侧注入】\n最近上文：\n- 你试试 6260 端口\n---\n用户新消息：/rea --version"
	route, toolID, _ := d.handleInner(gateway.Envelope{TaskID: "t0-ctx", Text: text})
	if route != "TOOL" || toolID != "cap-code-rea" {
		t.Fatalf("带上下文块也应命中直出，得到 route=%q tool=%q（模型调用 %d 次）", route, toolID, fc.calls)
	}
	if fc.calls != 0 {
		t.Fatalf("直出不应调模型，实际 %d 次", fc.calls)
	}
}

// countTier0Rows 数某任务在 triage_metrics 里 tier=0 的行数。
func countTier0Rows(t *testing.T, dir, taskID string) int {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("打开账本: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		t.Fatalf("账本 busy_timeout: %v", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM triage_metrics WHERE task_id = ? AND tier = 0`, taskID).Scan(&n); err != nil {
		t.Fatalf("查 tier=0：%v", err)
	}
	return n
}
