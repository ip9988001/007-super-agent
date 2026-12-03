package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"007-super-agent/internal/agent"
	"007-super-agent/internal/gateway"
)

// fakeAgentCall 记下每轮尾巴，第一轮直接交活。
type fakeAgentCall struct {
	tails []string
	calls int
}

func (f *fakeAgentCall) call(taskID, frozen, tail string) (string, int64, int64, error) {
	f.calls++
	f.tails = append(f.tails, tail)
	return `{"action":"answer","text":"你好，我是 007"}`, 100, 20, nil
}

// testDirectDaemon 在 testDaemon 基础上关掉影子模式、接好主循环桩。
// 第三步后分诊已拆，不再接分诊桩。
func testDirectDaemon(t *testing.T) (*daemon, *fakeAgentCall, string) {
	t.Helper()
	d, _, dir := testDaemon(t)
	d.shadow = false // 影子模式下 runAgent 只记账不跑，须关掉
	fc := &fakeAgentCall{}
	d.ag = agent.New(fc.call, d.reg, d.led, d.ex, dir, d.session)
	return d, fc, dir
}

// TestHandleInnerDirectRunsAgent：第三步后分诊已拆，任务直接进 runAgent、
// 返回 done，不再是 no_tool；任务文本原样进 Run，不再拼“直接回答”前缀。
func TestHandleInnerDirectRunsAgent(t *testing.T) {
	d, fc, dir := testDirectDaemon(t)
	_, _, status := d.handleInner(gateway.Envelope{TaskID: "direct-t1", Text: "你好，你是谁"})
	if status != "done" {
		t.Fatalf("status=%q，want done（应进 runAgent 交活，不再是 no_tool）", status)
	}
	if fc.calls != 1 {
		t.Fatalf("主循环应恰好调 1 次，实为 %d", fc.calls)
	}
	if len(fc.tails) == 0 || !strings.Contains(fc.tails[0], "你好，你是谁") {
		t.Fatalf("Run 收到的任务文本应是原话，实为 %q", fc.tails)
	}
	if strings.Contains(fc.tails[0], "直接回答，不用调工具、不写报告。") {
		t.Fatalf("第三步后任务文本前不应再拼直接回答前缀，实为 %q", fc.tails)
	}
	if n := countTriageRows(t, dir, "direct-t1"); n != 0 {
		t.Fatalf("triage_metrics 里该任务应为 0 行，实为 %d（分诊已拆）", n)
	}
	reply, err := os.ReadFile(filepath.Join(dir, "artifacts", "direct-t1", "reply.md"))
	if err != nil {
		t.Fatalf("reply.md 应存在（任务进 Run 后有答案）：%v", err)
	}
	if strings.TrimSpace(string(reply)) == "" {
		t.Fatal("reply.md 为空，任务没有答案")
	}
}

// TestHandleInnerDirectEmptyText：空文本（空串与纯空白）的任务
// 不进 Run、返回 empty_text。
func TestHandleInnerDirectEmptyText(t *testing.T) {
	d, fc, _ := testDirectDaemon(t)
	for _, text := range []string{"", "   "} {
		_, _, status := d.handleInner(gateway.Envelope{TaskID: "direct-t2", Text: text})
		if status != "empty_text" {
			t.Fatalf("text=%q 时 status=%q，want empty_text", text, status)
		}
	}
	if fc.calls != 0 {
		t.Fatalf("空文本不应进 Run，主循环调用次数应为 0，实为 %d", fc.calls)
	}
}
