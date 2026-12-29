package subagent

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRunner 是可编程的 Runner：记录每轮请求，按 fn 返回。
type fakeRunner struct {
	mu   sync.Mutex
	reqs []TurnRequest
	fn   func(ctx context.Context, req TurnRequest) (TurnResult, error)
}

func (f *fakeRunner) run(ctx context.Context, req TurnRequest) (TurnResult, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	return f.fn(ctx, req)
}

func (f *fakeRunner) requests() []TurnRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]TurnRequest, len(f.reqs))
	copy(out, f.reqs)
	return out
}

func (f *fakeRunner) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

type harness struct {
	t        *testing.T
	mgr      *Manager
	store    *Store
	runner   *fakeRunner
	mu       sync.Mutex
	notifies []string
	events   []Event
}

func newHarness(t *testing.T, maxDepth, maxActive int, fn func(ctx context.Context, req TurnRequest) (TurnResult, error)) *harness {
	t.Helper()
	h := &harness{t: t}
	if fn == nil {
		fn = func(ctx context.Context, req TurnRequest) (TurnResult, error) {
			return TurnResult{Reply: "ok:" + req.Prompt, Status: "done"}, nil
		}
	}
	h.runner = &fakeRunner{fn: fn}
	mgr, err := NewManager(Config{
		DataDir:   t.TempDir(),
		MaxDepth:  maxDepth,
		MaxActive: maxActive,
		ChildSem:  maxActive,
		Runner:    h.runner.run,
		ParentNotify: func(parentID, rootID, sessionKey, text string) error {
			h.mu.Lock()
			h.notifies = append(h.notifies, text)
			h.mu.Unlock()
			return nil
		},
		Events: func(ev Event) {
			h.mu.Lock()
			h.events = append(h.events, ev)
			h.mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	h.mgr = mgr
	h.store = mgr.Store()
	t.Cleanup(func() { mgr.Close() })
	mgr.RegisterTask("main-1", ParentCtx{
		TaskID: "main-1", LogicalID: "main-1", RootTaskID: "main-1",
		SessionKey: "sess-main", Depth: 0, Label: "主智能体",
		ModelRoute: "deepseek-flash", WorkspaceRoot: filepath.Join(t.TempDir(), "ws"), Main: true,
	})
	return h
}

func (h *harness) notifications() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, len(h.notifies))
	copy(out, h.notifies)
	return out
}

func (h *harness) allEvents(root string) []Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Event
	for _, ev := range h.events {
		if ev.GroupID == root {
			out = append(out, ev)
		}
	}
	return out
}

func TestSpawnDepthAndList(t *testing.T) {
	h := newHarness(t, 1, 8, nil)
	// 主智能体调 subagent 工具：创建 1 层子智能体。
	out, code, handled := h.mgr.HandleTool(context.Background(), "main-1", "subagent", []string{"调研", "查一下资料"})
	if !handled || code != 0 || !strings.HasPrefix(out, "started subagent ") || len(strings.TrimPrefix(out, "started subagent ")) < 8 {
		t.Fatalf("subagent tool: handled=%v code=%d out=%q", handled, code, out)
	}
	childID := strings.TrimPrefix(out, "started subagent ")
	eventually(t, "child runs", func() bool { return h.runner.count() >= 1 })
	req := h.runner.requests()[0]
	if req.Prompt != "查一下资料" || req.Depth != 1 || req.Source != "spawn" {
		t.Fatalf("unexpected turn req: %+v", req)
	}
	if req.ParentTaskID != "main-1" || req.RootTaskID != "main-1" {
		t.Fatalf("unexpected parent/root: %+v", req)
	}
	if !strings.Contains(req.WorkspaceDir, "subagents") {
		t.Fatalf("child workspace not under subagents: %q", req.WorkspaceDir)
	}

	// list_agents（children）
	out, code, _ = h.mgr.HandleTool(context.Background(), "main-1", "list_agents", nil)
	if code != 0 || !strings.Contains(out, childID+" [") || !strings.Contains(out, "— 调研") {
		t.Fatalf("list_agents = %q (code=%d)", out, code)
	}
	eventually(t, "child settles", func() bool { return h.store.GetTask(childID).Settled() })
	out, code, _ = h.mgr.HandleTool(context.Background(), "main-1", "list_agents", []string{"children"})
	if code != 0 || !strings.Contains(out, "[inactive]") {
		t.Fatalf("list_agents after settle = %q", out)
	}

	// 子智能体再调 subagent：depth 2 超过 maxDepth 1 → 报错。
	out, code, handled = h.mgr.HandleTool(context.Background(), childID, "subagent", []string{"孙", "再拆一层"})
	if !handled || code == 0 || !strings.Contains(out, "subagent depth 2 exceeds maxDepth 1") {
		t.Fatalf("depth limit: handled=%v code=%d out=%q", handled, code, out)
	}
}

func TestMaxActivePoolRejectsAndSharedAcrossTree(t *testing.T) {
	release := make(chan struct{})
	gate := make(chan struct{}, 8)
	fn := func(ctx context.Context, req TurnRequest) (TurnResult, error) {
		select {
		case gate <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-ctx.Done():
			return TurnResult{Status: "aborted"}, nil
		}
		return TurnResult{Reply: "done", Status: "done"}, nil
	}
	h := newHarness(t, 2, 2, fn)
	mgr := h.mgr
	ctx := context.Background()

	// 第一个子智能体（占 1 个名额）。
	out, code, _ := mgr.HandleTool(ctx, "main-1", "subagent", []string{"A", "做 A"})
	if code != 0 {
		t.Fatalf("spawn A: %s", out)
	}
	childA := strings.TrimPrefix(out, "started subagent ")
	<-gate
	// 第二个。
	out, code, _ = mgr.HandleTool(ctx, "main-1", "subagent", []string{"B", "做 B"})
	if code != 0 {
		t.Fatalf("spawn B: %s", out)
	}
	<-gate
	// 第三个：满，直接拒绝不排队。
	out, code, _ = mgr.HandleTool(ctx, "main-1", "subagent", []string{"C", "做 C"})
	if code == 0 || !strings.Contains(out, "ACTIVATION_LIMIT_REACHED") || !strings.Contains(out, "active child limit: 2") {
		t.Fatalf("want limit error, got code=%d out=%q", code, out)
	}
	if got := mgr.ActiveCount("main-1"); got != 2 {
		t.Fatalf("ActiveCount=%d want 2", got)
	}
	// 放行：两个都完成后名额释放。
	close(release)
	eventually(t, "settle A", func() bool { return h.store.GetTask(childA).Settled() })
	eventually(t, "pool freed", func() bool { return mgr.ActiveCount("main-1") == 0 })
	// 名额释放后可再创建。
	release2 := make(chan struct{})
	close(release2)
	h.runner.fn = func(ctx context.Context, req TurnRequest) (TurnResult, error) {
		return TurnResult{Reply: "again", Status: "done"}, nil
	}
	out, code, _ = mgr.HandleTool(ctx, "main-1", "subagent", []string{"D", "做 D"})
	if code != 0 {
		t.Fatalf("spawn after release: %s", out)
	}
	eventually(t, "D settles", func() bool {
		rec := h.store.GetTask(strings.TrimPrefix(out, "started subagent "))
		return rec != nil && rec.Settled()
	})
}

func TestSettlementNotifyAndGroupEvents(t *testing.T) {
	h := newHarness(t, 1, 8, func(ctx context.Context, req TurnRequest) (TurnResult, error) {
		return TurnResult{Reply: "子任务结论：42", Status: "done", TokensIn: 11, TokensOut: 7}, nil
	})
	out, code, _ := h.mgr.HandleTool(context.Background(), "main-1", "subagent", []string{"算数", "回答终极问题"})
	if code != 0 {
		t.Fatalf("spawn: %s", out)
	}
	childID := strings.TrimPrefix(out, "started subagent ")
	eventually(t, "settlement notify", func() bool { return len(h.notifications()) == 1 })
	msg := h.notifications()[0]
	if !strings.Contains(msg, "Background subagent "+childID+" finished and will do no further work unless you send it more.") {
		t.Fatalf("settle summary wrong: %q", msg)
	}
	if !strings.Contains(msg, "Its closing message:\n子任务结论：42") {
		t.Fatalf("closing message missing: %q", msg)
	}
	rec := h.store.GetTask(childID)
	if rec == nil || !rec.Settled() || rec.StopReason != StopCompleted || rec.TokensIn != 11 || rec.TokensOut != 7 {
		t.Fatalf("record after settle: %+v", rec)
	}
	// 群聊事件：system(started) / text / settle。
	evs := h.allEvents("main-1")
	kinds := map[string]int{}
	for _, ev := range evs {
		kinds[ev.Kind]++
		if ev.GroupID != "main-1" {
			t.Fatalf("wrong group: %+v", ev)
		}
	}
	if kinds[EventSystem] < 1 || kinds[EventText] != 1 || kinds[EventSettle] != 1 {
		t.Fatalf("event kinds = %v (%+v)", kinds, evs)
	}
	// GroupDetail 能重建持久事件流与成员。
	h.mgr.GroupDetail("main-1", 100)
	detail := h.mgr.GroupDetail("main-1", 100)
	if len(detail.Members) != 2 || len(detail.Events) < 3 {
		t.Fatalf("group detail members=%d events=%d", len(detail.Members), len(detail.Events))
	}
}

func TestSendMessageSteerWhileRunningThenQueueWhenIdle(t *testing.T) {
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	var mu sync.Mutex
	var steered []string
	var hh *harness
	hh = newHarness(t, 1, 8, func(ctx context.Context, req TurnRequest) (TurnResult, error) {
		started <- struct{}{}
		if req.Source == "spawn" {
			select {
			case <-release:
			case <-ctx.Done():
				return TurnResult{Status: "aborted"}, nil
			}
			mu.Lock()
			steered = append(steered, hh.mgr.TakeSteer(req.ChildID)...)
			mu.Unlock()
		}
		return TurnResult{Reply: "turn done", Status: "done"}, nil
	})
	out, code, _ := hh.mgr.HandleTool(context.Background(), "main-1", "subagent", []string{"C", "第一轮任务"})
	if code != 0 {
		t.Fatalf("spawn: %s", out)
	}
	childID := strings.TrimPrefix(out, "started subagent ")
	<-started
	// 运行中 send_message → steer，不等待、返回投递确认。
	msgOut, code, _ := hh.mgr.HandleTool(context.Background(), "main-1", "send_message", []string{childID, "中途补充：改用方案 B"})
	if code != 0 || msgOut != "message delivered to agent "+childID {
		t.Fatalf("send_message running: code=%d out=%q", code, msgOut)
	}
	close(release)
	// 运行中投递的消息应作为 steer 被 TakeSteer 取走（前缀对齐 DSH）。
	eventually(t, "steer recorded", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(steered) == 1
	})
	mu.Lock()
	if steered[0] != "Agent main-1 sent a message:\n中途补充：改用方案 B" {
		t.Fatalf("steer text = %q", steered[0])
	}
	mu.Unlock()
	eventually(t, "child settled after turn", func() bool { return hh.store.GetTask(childID).Settled() })

	// 空闲/已结算后 send_message：冷恢复并开启新一轮（queue 生效）。
	before := hh.runner.count()
	msgOut, code, _ = hh.mgr.HandleTool(context.Background(), "main-1", "send_message", []string{childID, "空闲后的新消息"})
	if code != 0 || msgOut != "message delivered to agent "+childID {
		t.Fatalf("send_message idle: code=%d out=%q", code, msgOut)
	}
	eventually(t, "new turn after idle message", func() bool { return hh.runner.count() > before })
	last := hh.runner.requests()[hh.runner.count()-1]
	if !strings.Contains(last.Prompt, "空闲后的新消息") || last.Source != "cold-resume" {
		t.Fatalf("idle message turn: %+v", last)
	}
	eventually(t, "settled again", func() bool { return hh.store.GetTask(childID).Settled() })
}

func TestInterruptKeepsInboxAndResident(t *testing.T) {
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	fn := func(ctx context.Context, req TurnRequest) (TurnResult, error) {
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return TurnResult{Status: "aborted"}, nil
		case <-release:
			return TurnResult{Reply: "finished", Status: "done"}, nil
		}
	}
	h := newHarness(t, 1, 8, fn)
	out, code, _ := h.mgr.HandleTool(context.Background(), "main-1", "subagent", []string{"worker", "长任务"})
	if code != 0 {
		t.Fatalf("spawn: %s", out)
	}
	childID := strings.TrimPrefix(out, "started subagent ")
	<-started
	// 运行中投递一条（不取走 → 保留在 inbox）。
	if err := h.mgr.SendMessage("main-1", childID, "保留的消息", "主智能体"); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	// 打断：立即返回、不等待。
	outI, codeI, _ := h.mgr.HandleTool(context.Background(), "main-1", "interrupt_agent", []string{childID})
	if codeI != 0 || outI != "interrupt requested for agent "+childID {
		t.Fatalf("interrupt: code=%d out=%q", codeI, outI)
	}
	eventually(t, "turn aborted", func() bool {
		rec := h.store.GetTask(childID)
		return rec != nil && rec.Status == StatusInactive
	})
	// 只停当前轮、keepInbox：有未投递消息 → 保持 resident，不结算。
	if !h.mgr.IsResident(childID) {
		t.Fatalf("child should stay resident with inbox kept")
	}
	if rec := h.store.GetTask(childID); rec.Settled() {
		t.Fatalf("child should not settle while inbox kept: %+v", rec)
	}
	close(release)
	// 再发一条消息唤醒：下一轮 prompt 里应同时包含保留的消息和新消息。
	before := h.runner.count()
	if err := h.mgr.SendMessage("main-1", childID, "继续吧", "主智能体"); err != nil {
		t.Fatalf("SendMessage resume: %v", err)
	}
	eventually(t, "second turn", func() bool { return h.runner.count() > before })
	reqs := h.runner.requests()
	last := reqs[len(reqs)-1]
	if !strings.Contains(last.Prompt, "保留的消息") || !strings.Contains(last.Prompt, "继续吧") {
		t.Fatalf("resume prompt missing kept messages: %q", last.Prompt)
	}
	eventually(t, "settle after resume", func() bool { return h.store.GetTask(childID).Settled() })
}

func TestColdResumeAndNonParentRejected(t *testing.T) {
	h := newHarness(t, 1, 8, func(ctx context.Context, req TurnRequest) (TurnResult, error) {
		return TurnResult{Reply: "reply to " + req.Prompt, Status: "done"}, nil
	})
	out, code, _ := h.mgr.HandleTool(context.Background(), "main-1", "subagent", []string{"A", "初始任务"})
	if code != 0 {
		t.Fatalf("spawn: %s", out)
	}
	childID := strings.TrimPrefix(out, "started subagent ")
	eventually(t, "settled", func() bool { return h.store.GetTask(childID).Settled() })
	eventually(t, "resident removed", func() bool { return !h.mgr.IsResident(childID) })

	// 非父子关系：另一个主任务发消息应被拒绝。
	h.mgr.RegisterTask("main-2", ParentCtx{TaskID: "main-2", LogicalID: "main-2", RootTaskID: "main-2", Depth: 0, Label: "主智能体", Main: true})
	if err := h.mgr.SendMessage("main-2", childID, "越权", ""); err == nil || !strings.Contains(err.Error(), "direct child or direct parent") {
		t.Fatalf("non-parent send should fail, got %v", err)
	}
	// 父发消息：冷恢复。
	before := h.runner.count()
	if err := h.mgr.SendMessage("main-1", childID, "续聊：继续", "主智能体"); err != nil {
		t.Fatalf("cold resume SendMessage: %v", err)
	}
	eventually(t, "cold resume turn", func() bool { return h.runner.count() > before })
	last := h.runner.requests()[h.runner.count()-1]
	if last.Source != "cold-resume" || !strings.Contains(last.Prompt, "续聊：继续") {
		t.Fatalf("cold resume turn req: %+v", last)
	}
	eventually(t, "settle again", func() bool { return h.store.GetTask(childID).Settled() })
}

func TestGroupMembersResolveTargetAndToolEvents(t *testing.T) {
	h := newHarness(t, 1, 8, func(ctx context.Context, req TurnRequest) (TurnResult, error) {
		return TurnResult{Reply: "ok", Status: "done"}, nil
	})
	// 先创建两个同名 + 一个不同名子智能体。
	var ids []string
	for _, d := range []string{"worker", "worker", "alpha"} {
		out, code, _ := h.mgr.HandleTool(context.Background(), "main-1", "subagent", []string{d, "任务 " + d})
		if code != 0 {
			t.Fatalf("spawn %s: %s", d, out)
		}
		ids = append(ids, strings.TrimPrefix(out, "started subagent "))
	}
	eventually(t, "all settle", func() bool {
		for _, id := range ids {
			if !h.store.GetTask(id).Settled() {
				return false
			}
		}
		return true
	})
	members := h.mgr.Members("main-1")
	if len(members) != 4 {
		t.Fatalf("members = %d", len(members))
	}
	// 重名显示 `worker · 短id`。
	dup := 0
	for _, m := range members {
		if m.Label == "worker" {
			dup++
			if !strings.Contains(m.Display, "worker · ") || !strings.Contains(m.Display, m.ShortID) {
				t.Fatalf("dup display wrong: %+v", m)
			}
		}
	}
	if dup != 2 {
		t.Fatalf("dup count = %d", dup)
	}

	// 不带 @ → 主智能体。
	tg, rest, err := h.mgr.ResolveTarget("main-1", "大家好")
	if err != nil || tg.Kind != "main" || rest != "大家好" {
		t.Fatalf("no @: tg=%+v rest=%q err=%v", tg, rest, err)
	}
	// @alpha → alpha。
	tg, rest, err = h.mgr.ResolveTarget("main-1", "@alpha 帮我看下")
	if err != nil || tg.ID != ids[2] || rest != "帮我看下" {
		t.Fatalf("@alpha: tg=%+v rest=%q err=%v", tg, rest, err)
	}
	// 重名只写 @worker → 中文错误。
	if _, _, err := h.mgr.ResolveTarget("main-1", "@worker 你好"); err == nil || !strings.Contains(err.Error(), "找不到") {
		t.Fatalf("duplicate bare label should fail, err=%v", err)
	}
	// `@worker · 短id` 精确命中。
	want := "worker · " + shortID(ids[0])
	tg, rest, err = h.mgr.ResolveTarget("main-1", "@"+want+" 干活")
	if err != nil || tg.ID != ids[0] || rest != "干活" {
		t.Fatalf("@display: tg=%+v rest=%q err=%v", tg, rest, err)
	}
	// `@<id前6位>` 命中。
	tg, rest, err = h.mgr.ResolveTarget("main-1", "@"+shortID(ids[1])+" 测试")
	if err != nil || tg.ID != ids[1] || rest != "测试" {
		t.Fatalf("@shortid: tg=%+v rest=%q err=%v", tg, rest, err)
	}
	// 找不到 → 中文提示。
	if _, _, err := h.mgr.ResolveTarget("main-1", "@nobody 在吗"); err == nil || !strings.Contains(err.Error(), "找不到子智能体") {
		t.Fatalf("unknown @ should fail with Chinese hint, err=%v", err)
	}

	// 工具事件落到群、带 member_id/member_label。
	h.mgr.EmitToolEvent(ids[0], 1, "tool_call", "cap-ops-bash", "ls", "running", 0, "", 0)
	h.mgr.EmitToolEvent(ids[0], 1, "tool_result", "cap-ops-bash", "ls", "success", 0, "a.txt", 12)
	evs := h.allEvents("main-1")
	var calls, results int
	for _, ev := range evs {
		if ev.Kind == EventToolCall {
			calls++
			if ev.MemberID != ids[0] || ev.MemberLabel != "worker" || ev.GroupID != "main-1" {
				t.Fatalf("tool call event fields wrong: %+v", ev)
			}
		}
		if ev.Kind == EventToolResult {
			results++
			if ev.ToolID != "cap-ops-bash" || ev.Output != "a.txt" || ev.ExitCode != 0 {
				t.Fatalf("tool result event wrong: %+v", ev)
			}
		}
	}
	if calls != 1 || results != 1 {
		t.Fatalf("tool events calls=%d results=%d", calls, results)
	}
	detail := h.mgr.GroupDetail("main-1", 100)
	if detail.SessionKey != "sess-main" || len(detail.Members) != 4 {
		t.Fatalf("detail meta: %+v", detail)
	}
}

// TestResolveTargetAmbiguousShortIDRejected：两个成员短 id 前缀相撞时，
// @短前缀 必须报歧义（中文提示、不发送），不能随便挑第一个。
func TestResolveTargetAmbiguousShortIDRejected(t *testing.T) {
	h := newHarness(t, 1, 8, nil)
	now := time.Now().UTC()
	for i, id := range []string{"sub-aa111111", "sub-aa222222"} {
		rec := TaskRecord{
			ChildID: id, ParentTaskID: "main-1", RootTaskID: "main-1",
			SessionKey: "subagent:" + id, Mode: ModeContinuable, Provider: ProviderSpawn,
			Label: "member-" + string(rune('A'+i)), Status: StatusInactive,
			CreatedAt: now, UpdatedAt: now, StopReason: StopCompleted, CompletedAt: now,
		}
		if err := h.store.SaveTask(rec); err != nil {
			t.Fatalf("SaveTask: %v", err)
		}
	}
	if _, _, err := h.mgr.ResolveTarget("main-1", "@sub-aa 你好"); err == nil || !strings.Contains(err.Error(), "匹配到多个子智能体") {
		t.Fatalf("ambiguous short id should be rejected with Chinese hint, got %v", err)
	}
	// 完整 id 仍可唯一命中。
	tg, rest, err := h.mgr.ResolveTarget("main-1", "@sub-aa111111 你好")
	if err != nil || tg.ID != "sub-aa111111" || rest != "你好" {
		t.Fatalf("full id resolve: tg=%+v rest=%q err=%v", tg, rest, err)
	}
}

func TestPersistenceAcrossManagerRestart(t *testing.T) {
	dir := t.TempDir()
	events := 0
	runner := func(ctx context.Context, req TurnRequest) (TurnResult, error) {
		return TurnResult{Reply: "persisted", Status: "done"}, nil
	}
	mk := func() *Manager {
		m, err := NewManager(Config{
			DataDir: dir, MaxDepth: 1, MaxActive: 4, ChildSem: 2, Runner: runner,
			ParentNotify: func(parentID, rootID, sessionKey, text string) error { return nil },
			Events:       func(ev Event) { events++ },
		})
		if err != nil {
			t.Fatalf("NewManager: %v", err)
		}
		m.RegisterTask("main-1", ParentCtx{TaskID: "main-1", LogicalID: "main-1", RootTaskID: "main-1", SessionKey: "sess", Depth: 0, Label: "主智能体", Main: true})
		return m
	}
	m1 := mk()
	out, code, _ := m1.HandleTool(context.Background(), "main-1", "subagent", []string{"P", "持久化测试"})
	if code != 0 {
		t.Fatalf("spawn: %s", out)
	}
	childID := strings.TrimPrefix(out, "started subagent ")
	eventually(t, "settled before restart", func() bool { return m1.Store().GetTask(childID).Settled() })
	m1.Close()

	// 重启：新 manager 不应自动恢复（没有 resident），持久记录仍在。
	m2 := mk()
	defer m2.Close()
	if m2.IsResident(childID) {
		t.Fatalf("child must not auto-resume after restart")
	}
	rec := m2.Store().GetTask(childID)
	if rec == nil || rec.Label != "P" || rec.Prompt != "持久化测试" || rec.ParentTaskID != "main-1" {
		t.Fatalf("record lost across restart: %+v", rec)
	}
	// 重启后父 send_message → 冷恢复可用。
	if err := m2.SendMessage("main-1", childID, "重启后继续", "主智能体"); err != nil {
		t.Fatalf("cold resume after restart: %v", err)
	}
	eventually(t, "resumed settle", func() bool { return m2.Store().GetTask(childID).Settled() })
}
