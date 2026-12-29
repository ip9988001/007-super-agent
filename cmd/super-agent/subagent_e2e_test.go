package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"007-super-agent/internal/agent"
	"007-super-agent/internal/config"
	"007-super-agent/internal/executor"
	"007-super-agent/internal/gateway"
	"007-super-agent/internal/ledger"
	"007-super-agent/internal/memory"
	"007-super-agent/internal/registry"
	"007-super-agent/internal/subagent"
)

// TestSubagentE2EWithMockLLM 用 mock LLM 跑完整链路：
// 主智能体 spawn 两个后台子任务 → 两个都跑完 → 父收到结算通知；
// list_agents 工具；send_message 续聊（冷恢复）；群聊发言/@；interrupt。
func TestSubagentE2EWithMockLLM(t *testing.T) {
	dir := t.TempDir()
	reg, err := registry.Load("../../step1")
	if err != nil {
		t.Fatalf("registry load: %v", err)
	}
	led, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger open: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close(led) })
	mem, err := memory.Open(filepath.Join(dir, "memory"))
	if err != nil {
		t.Fatalf("memory open: %v", err)
	}
	ex := &executor.Executor{Ledger: led}
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.WorkspaceDir = filepath.Join(dir, "ws")
	cfg.MergeWindow = 20 * time.Millisecond
	cfg.ForcedWake = 80 * time.Millisecond
	cfg.Debounce = 5 * time.Millisecond
	cfg.SubagentMaxDepth = 1
	cfg.SubagentMaxActive = 8
	cfg.WorkerModel = "deepseek-flash"

	var mu sync.Mutex
	callCounts := map[string]int{}
	var mainTails []string
	blockChild := make(chan struct{})
	childBlocked := make(chan struct{}, 1)

	answer := func(text string) string {
		b, _ := json.Marshal(map[string]string{"action": "answer", "text": text})
		return string(b)
	}
	toolAction := func(tool string, inputs ...string) string {
		b, _ := json.Marshal(map[string]any{"action": "tool", "tool_id": tool, "inputs": inputs})
		return string(b)
	}

	scripted := func(taskID, frozen, tail string) (string, int64, int64, error) {
		mu.Lock()
		callCounts[taskID]++
		n := callCounts[taskID]
		mu.Unlock()

		// 子智能体任务：不是初始 root 任务，也不是结算/群聊唤醒的 grp-* 主任务。
		if taskID != "e2e-main" && !strings.HasPrefix(taskID, "grp-") {
			if strings.Contains(tail, "长任务") && n == 1 {
				select {
				case childBlocked <- struct{}{}:
				default:
				}
				<-blockChild
			}
			switch {
			case strings.Contains(tail, "再算一步"):
				return answer("A续聊完成"), 12, 6, nil
			case strings.Contains(tail, "群聊续聊"):
				return answer("B群聊续聊完成"), 12, 6, nil
			case strings.Contains(tail, "子任务A"):
				return answer("A完成"), 12, 6, nil
			case strings.Contains(tail, "子任务B"):
				return answer("B完成"), 12, 6, nil
			case strings.Contains(tail, "长任务"):
				return answer("长任务完成"), 12, 6, nil
			default:
				return answer("child done"), 12, 6, nil
			}
		}
		// 主智能体：结算通知只要出现在任意一轮 tail 里（steer 注入）就算父收到；
		// 初始 root 任务仍按脚本创建两个子任务 + list_agents，唤醒任务直接应答通知。
		hasBg := strings.Contains(tail, "Background subagent")
		if hasBg {
			mu.Lock()
			mainTails = append(mainTails, tail)
			mu.Unlock()
		}
		if taskID == "e2e-main" {
			switch n {
			case 1:
				return toolAction("subagent", "子任务A", "子任务A：算 1+1"), 20, 10, nil
			case 2:
				return toolAction("subagent", "子任务B", "子任务B：算 2+2"), 20, 10, nil
			case 3:
				return toolAction("list_agents", "children"), 20, 10, nil
			}
		}
		if strings.Contains(tail, "群聊发言") {
			return answer("主智能体：收到群聊发言"), 20, 8, nil
		}
		if hasBg {
			return answer("主智能体：已收到结算通知"), 20, 8, nil
		}
		return answer("ok"), 10, 5, nil
	}

	d := &daemon{
		cfg: cfg, led: led, reg: reg, mem: mem, ex: ex,
		session: "test-session", mode: "unrestricted", shadow: false,
	}
	d.ag = agent.New(scripted, reg, led, ex, dir, d.session)
	d.ag.Mode = cfg.Mode
	d.ag.Sessions = agent.NewSessionStore(dir)
	d.ag.TimeBudget = 20 * time.Second
	gw := gateway.New(cfg, led, d.handle)
	gw.SetSessionView(d.ag.Sessions)

	rt, err := newSubRuntime(d, gw, cfg, dir)
	if err != nil {
		t.Fatalf("newSubRuntime: %v", err)
	}
	d.sub = rt
	d.ag.ToolHandler = func(ctx context.Context, taskID, toolID string, inputs []string) (string, int, bool) {
		return rt.mgr.HandleTool(ctx, taskID, toolID, inputs)
	}
	d.ag.IsBuiltinTool = subagent.IsToolName
	d.ag.ToolDocs = subagent.ToolDocs
	d.ag.DelegationHint = true
	d.ag.TakeSteer = rt.TakeSteer
	d.ag.OnToolEvent = func(e agent.AgentToolEvent) {
		rt.mgr.EmitToolEvent(e.TaskID, e.Iter, e.Kind, e.ToolID, e.Command, e.Status, e.ExitCode, e.Output, e.DurationMs)
	}
	gw.SetSubagentView(rt)
	gw.Start()
	t.Cleanup(func() {
		gw.Stop()
		rt.mgr.Close()
	})

	if _, _, err := gw.Submit(gateway.Envelope{
		TaskID: "e2e-main", Text: "e2e 启动两个子任务", SessionKey: "ui-e2e",
	}); err != nil {
		t.Fatalf("Submit main: %v", err)
	}

	// 1) 两个子智能体都被创建、都跑完、都结算。
	eventuallyT(t, "two children settled", 8*time.Second, func() bool {
		recs := rt.mgr.Store().Descendants("e2e-main")
		if len(recs) != 2 {
			return false
		}
		for _, r := range recs {
			if !r.Settled() {
				return false
			}
		}
		return true
	})
	recs := rt.mgr.Store().Descendants("e2e-main")
	ids := map[string]string{} // label -> id
	for _, r := range recs {
		ids[r.Label] = r.ChildID
		if r.DelegationDepth != 1 || r.ParentTaskID != "e2e-main" || r.RootTaskID != "e2e-main" {
			t.Fatalf("child record fields wrong: %+v", r)
		}
	}
	if ids["子任务A"] == "" || ids["子任务B"] == "" {
		t.Fatalf("children labels missing: %+v", recs)
	}
	// 子会话挂在 /sessions（带 parent/origin/mode/label）。
	detailJSON, _ := json.Marshal(d.ag.Sessions.ListSessions())
	for _, want := range []string{"subagent:", `"origin":"subagent"`, `"parent_task_id":"e2e-main"`, `"label":"子任务A"`, `"mode":"continuable"`} {
		if !strings.Contains(string(detailJSON), want) {
			t.Fatalf("sessions missing %q: %s", want, detailJSON)
		}
	}

	// 2) 父收到结算通知（模型尾巴里出现 Background subagent … + closing message）。
	{
		deadline := time.Now().Add(8 * time.Second)
		okNotice := false
		for time.Now().Before(deadline) {
			mu.Lock()
			joinedNow := strings.Join(mainTails, "\n")
			mu.Unlock()
			if strings.Contains(joinedNow, "A完成") && strings.Contains(joinedNow, "B完成") &&
				strings.Contains(joinedNow, "finished and will do no further work unless you send it more") {
				okNotice = true
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if !okNotice {
			mu.Lock()
			joinedNow := strings.Join(mainTails, "\n")
			mu.Unlock()
			var sb strings.Builder
			sb.WriteString("mainTails(" + fmt.Sprint(len(mainTails)) + ")=" + joinedNow + "\n")
			for _, r := range rt.mgr.Store().Descendants("e2e-main") {
				sb.WriteString(fmt.Sprintf("child %s label=%s stop=%s output=%q\n", r.ChildID, r.Label, r.StopReason, r.LastOutput))
			}
			for _, ev := range rt.mgr.GroupDetail("e2e-main", 500).Events {
				sb.WriteString(fmt.Sprintf("ev kind=%s member=%s text=%q\n", ev.Kind, ev.MemberLabel, trunc(ev.Text, 120)))
			}
			t.Fatalf("timeout waiting for parent receives settlement notices:\n%s", sb.String())
		}
	}
	mu.Lock()
	joined := strings.Join(mainTails, "\n")
	mu.Unlock()
	for _, want := range []string{ids["子任务A"], ids["子任务B"], "Its closing message:", "A完成", "B完成"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("settlement notice missing %q:\n%s", want, joined)
		}
	}

	// 3) 群聊事件流：主智能体的 subagent/list_agents 工具卡片 + 子智能体文本气泡 + settle。
	detail := rt.mgr.GroupDetail("e2e-main", 500)
	var sawListTool, sawChildA bool
	for _, ev := range detail.Events {
		if ev.Kind == subagent.EventToolResult && ev.ToolID == "list_agents" &&
			strings.Contains(ev.Output, ids["子任务A"]) && strings.Contains(ev.Output, "子任务A") {
			sawListTool = true
		}
		if ev.Kind == subagent.EventText && ev.MemberID == ids["子任务A"] && strings.Contains(ev.Text, "A完成") {
			sawChildA = true
		}
	}
	if !sawListTool || !sawChildA {
		t.Fatalf("group events missing: listTool=%v childA=%v (n=%d)", sawListTool, sawChildA, len(detail.Events))
	}

	// 4) send_message 续聊：已结算 child 走冷恢复，再跑一轮并再次结算。
	if err := rt.mgr.SendMessage("e2e-main", ids["子任务A"], "再算一步：2+2", "主智能体"); err != nil {
		t.Fatalf("send_message resume: %v", err)
	}
	eventuallyT(t, "cold resume reply", 8*time.Second, func() bool {
		for _, ev := range rt.mgr.GroupDetail("e2e-main", 500).Events {
			if ev.Kind == subagent.EventText && ev.MemberID == ids["子任务A"] && strings.Contains(ev.Text, "A续聊完成") {
				return true
			}
		}
		return false
	})
	eventuallyT(t, "cold resume settle", 8*time.Second, func() bool {
		r := rt.mgr.Store().GetTask(ids["子任务A"])
		return r != nil && r.Settled() && r.Turns >= 2
	})

	// 5) 群聊接口：@不存在成员 → 400 中文；不带 @ → 发给主智能体；@子任务B → 冷恢复续聊。
	h := gw
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/groups/e2e-main/messages", strings.NewReader(`{"text":"@nobody 在吗"}`)))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "找不到子智能体") {
		t.Fatalf("group @nobody = %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/groups/e2e-main/messages", strings.NewReader(`{"text":"群聊发言：继续推进"}`)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"target":"main"`) {
		t.Fatalf("group post main = %d %s", rec.Code, rec.Body.String())
	}
	eventuallyT(t, "group main reply", 8*time.Second, func() bool {
		for _, ev := range rt.mgr.GroupDetail("e2e-main", 500).Events {
			if ev.Kind == subagent.EventText && ev.MemberID == "e2e-main" && strings.Contains(ev.Text, "收到群聊发言") {
				return true
			}
		}
		return false
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/groups/e2e-main/messages",
		strings.NewReader(`{"text":"@子任务B 群聊续聊：继续"}`)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), ids["子任务B"]) {
		t.Fatalf("group post @B = %d %s", rec.Code, rec.Body.String())
	}
	eventuallyT(t, "group @B reply", 8*time.Second, func() bool {
		for _, ev := range rt.mgr.GroupDetail("e2e-main", 500).Events {
			if ev.Kind == subagent.EventText && ev.MemberID == ids["子任务B"] && strings.Contains(ev.Text, "B群聊续聊完成") {
				return true
			}
		}
		return false
	})

	// 6) interrupt：长任务子智能体被停止当前轮（keepInbox，无待办 → 结算 aborted，后代继续）。
	out, code, handled := rt.mgr.HandleTool(context.Background(), "e2e-main", "subagent", []string{"长任务子智能体", "长任务：等待被停止"})
	if !handled || code != 0 {
		t.Fatalf("spawn long child: code=%d out=%s", code, out)
	}
	longID := strings.TrimPrefix(out, "started subagent ")
	select {
	case <-childBlocked:
	case <-time.After(5 * time.Second):
		t.Fatal("long child did not start")
	}
	intOut, intCode, _ := rt.mgr.HandleTool(context.Background(), "e2e-main", "interrupt_agent", []string{longID})
	if intCode != 0 || intOut != "interrupt requested for agent "+longID {
		t.Fatalf("interrupt: code=%d out=%q", intCode, intOut)
	}
	close(blockChild)
	eventuallyT(t, "long child aborted & settled", 8*time.Second, func() bool {
		r := rt.mgr.Store().GetTask(longID)
		return r != nil && r.Settled() && r.StopReason == subagent.StopAborted
	})

	// 7) 账本 parent_task_id 登记（llm/executor 记账时会落到行上；单测见 internal/ledger）。
	if got := led.TaskParent(ids["子任务A"]); got != "e2e-main" {
		t.Fatalf("ledger TaskParent = %q, want e2e-main", got)
	}
	_ = led
}

// TestActiveMainCloseRejectsPush：主任务收尾关闭后 push 必须返回 false（由调用方改走唤醒），
// 避免「取走遗留 steer 之后又塞进来」导致结算通知丢失。
func TestActiveMainCloseRejectsPush(t *testing.T) {
	am := &activeMain{taskID: "t", rootID: "r", sessionKey: "s"}
	if !am.push("one") {
		t.Fatal("push before close should succeed")
	}
	if left := am.closeAndTake(); len(left) != 1 || left[0] != "one" {
		t.Fatalf("closeAndTake = %v", left)
	}
	if am.push("late") {
		t.Fatal("push after close must return false (caller wakes instead)")
	}
	if left := am.take(); len(left) != 0 {
		t.Fatalf("late message must not be queued: %v", left)
	}
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func eventuallyT(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}
