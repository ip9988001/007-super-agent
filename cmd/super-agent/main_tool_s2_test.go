package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"007-super-agent/internal/agent"
	"007-super-agent/internal/gateway"
)

// fakeToolThenAnswerCall 是第二步 TOOL 进 Run 的桩模型：第一轮调一个
// 不存在的工具（触发 Run 内的 resolve_error，模型下一轮看得到），
// 第二轮直接答。不真跑任何工具。
type fakeToolThenAnswerCall struct {
	tails []string
	calls int
}

func (f *fakeToolThenAnswerCall) call(taskID, frozen, tail string) (string, int64, int64, error) {
	f.calls++
	f.tails = append(f.tails, tail)
	if f.calls == 1 {
		return `{"action":"tool","tool_id":"cap-code-nope","inputs":[]}`, 100, 20, nil
	}
	return `{"action":"answer","text":"逆向结果：这是一个测试二进制"}`, 100, 20, nil
}

// TestHandleInnerToolRunsAgent：第三步后 TOOL 不再分诊（无 Tier-0 前缀命中、
// 无 tool_id），直接进 runAgent：模型走一轮工具调用
// （解析失败记 resolve_error、下一轮看得到）再答，任务 done、reply.md 非空。
func TestHandleInnerToolRunsAgent(t *testing.T) {
	d, _, dir := testDirectDaemon(t)
	fc := &fakeToolThenAnswerCall{}
	d.ag = agent.New(fc.call, d.reg, d.led, d.ex, dir, d.session)
	_, _, status := d.handleInner(gateway.Envelope{TaskID: "tool-t1", Text: "/rea 逆向这个二进制"})
	if status != "done" {
		t.Fatalf("status=%q，want done（TOOL 应进 Run 交活，不再是无 reply 的死胡同）", status)
	}
	if fc.calls != 2 {
		t.Fatalf("主循环应恰好调 2 次（1 轮工具 + 1 轮回答），实为 %d", fc.calls)
	}
	// 任务文本必须原样到达 Run，但允许过 REWRITE=auto 的机械改写：
	// 第一期加的机械映射会把「逆向」改成「逆向工程分析」，所以只断言
	// 前缀 /rea 与尾部词还在，不逐字比对整句（那会把改写机制判成回归）。
	if len(fc.tails) == 0 || !strings.Contains(fc.tails[0], "/rea ") || !strings.Contains(fc.tails[0], "这个二进制") {
		t.Fatalf("Run 收到的任务文本应是原话（允许机械改写），实为 %q", fc.tails)
	}
	if len(fc.tails) < 2 || !strings.Contains(fc.tails[1], "工具不可用") {
		t.Fatalf("第二轮尾巴里应有上一轮的 resolve_error（工具不可用），实为 %q", fc.tails)
	}
	if n := countTriageRows(t, dir, "tool-t1"); n != 0 {
		t.Fatalf("triage_metrics 里该任务应为 0 行，实为 %d（分诊已拆）", n)
	}
	reply, err := os.ReadFile(filepath.Join(dir, "artifacts", "tool-t1", "reply.md"))
	if err != nil {
		t.Fatalf("reply.md 应存在（TOOL 进 Run 后有答案）：%v", err)
	}
	if strings.TrimSpace(string(reply)) == "" {
		t.Fatal("reply.md 为空，TOOL 任务没有答案")
	}
	if string(reply) != "逆向结果：这是一个测试二进制" {
		t.Fatalf("reply.md = %q，want 第二轮的直接答案", string(reply))
	}
}

// TestHandleInnerToolEmptySessionKeyNoState：空 SessionKey（Worker 信道）
// 的 TOOL 任务进 Run 也不读写会话 state：接上 SessionStore 跑完后，
// state 表仍为空、state 文件不存在（第一步的空 key 行为）。
func TestHandleInnerToolEmptySessionKeyNoState(t *testing.T) {
	d, _, dir := testDirectDaemon(t)
	store := agent.NewSessionStore(dir)
	d.ag.Sessions = store
	_, _, status := d.handleInner(gateway.Envelope{TaskID: "tool-t2", Text: "/rea 逆向这个二进制", SessionKey: ""})
	if status != "done" {
		t.Fatalf("status=%q，want done", status)
	}
	if store.Len() != 0 {
		t.Fatalf("空 key 不应写会话 state，store 里有 %d 条", store.Len())
	}
	if _, err := os.Stat(store.StatePath()); !os.IsNotExist(err) {
		t.Fatalf("空 key 不应落 state 文件，StatePath 检查 err=%v", err)
	}
}
