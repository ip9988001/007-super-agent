package agent

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestBuiltinToolHandlerAndSteerInjection(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	var tails, frozens []string
	calls := 0
	ag := New(func(taskID, frozen, tail string) (string, int64, int64, error) {
		mu.Lock()
		calls++
		n := calls
		tails = append(tails, tail)
		frozens = append(frozens, frozen)
		mu.Unlock()
		if n == 1 {
			return `{"action":"tool","tool_id":"list_agents","inputs":[]}`, 10, 5, nil
		}
		return `{"action":"answer","text":"全部完成"}`, 10, 5, nil
	}, nil, nil, nil, dir, "sess")
	ag.Mode = "unrestricted"
	ag.ExtraPrompt = "DELEGATION-CTX"
	ag.ToolDocs = "TOOL-DOCS"
	ag.DelegationHint = true
	ag.WorkDirOverride = filepath.Join(dir, "subws")

	var handled []string
	toolDone := false
	ag.IsBuiltinTool = func(name string) bool { return name == "list_agents" }
	ag.ToolHandler = func(ctx context.Context, taskID, toolID string, inputs []string) (string, int, bool) {
		handled = append(handled, taskID+":"+toolID)
		toolDone = true
		return "sub-abc [running] — worker", 0, true
	}
	steered := false
	ag.TakeSteer = func(taskID string) []string {
		// 只有工具跑过之后（运行中到达的消息）才在下一步边界注入。
		if !toolDone || steered {
			return nil
		}
		steered = true
		return []string{"Agent main sent a message:\n来自父的新消息"}
	}
	var evMu sync.Mutex
	var events []AgentToolEvent
	ag.OnToolEvent = func(e AgentToolEvent) {
		evMu.Lock()
		events = append(events, e)
		evMu.Unlock()
	}

	res, err := ag.Run(context.Background(), "t-child", "做点事", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" || res.ReplyDraft != "全部完成" {
		t.Fatalf("result = %+v", res)
	}
	if len(handled) != 1 || handled[0] != "t-child:list_agents" {
		t.Fatalf("builtin handler calls = %v", handled)
	}
	if !strings.Contains(tails[0], "任务：做点事") {
		t.Fatalf("first tail missing task: %q", tails[0])
	}
	if !strings.Contains(tails[1], "Agent main sent a message:\n来自父的新消息") {
		t.Fatalf("steer not injected before second call: %q", tails[1])
	}
	for _, want := range []string{"DELEGATION-CTX", "TOOL-DOCS", "Start independent subagent delegations together"} {
		if !strings.Contains(frozens[0], want) {
			t.Fatalf("frozen prompt missing %q: %q", want, frozens[0])
		}
	}
	kinds := map[string]int{}
	for _, e := range events {
		kinds[e.Kind]++
		if e.ToolID != "list_agents" || e.TaskID != "t-child" {
			t.Fatalf("tool event fields wrong: %+v", e)
		}
	}
	if kinds["tool_call"] != 1 || kinds["tool_result"] != 1 {
		t.Fatalf("tool event kinds = %v", kinds)
	}
	if got := ag.WorkDir("any"); got != filepath.Join(dir, "subws") {
		t.Fatalf("WorkDir override = %q", got)
	}
}

func TestRunAbortedWhenContextCanceled(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	ag := New(func(taskID, frozen, tail string) (string, int64, int64, error) {
		calls++
		return `{"action":"answer","text":"x"}`, 1, 1, nil
	}, nil, nil, nil, dir, "sess")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := ag.Run(ctx, "t-abort", "任务", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "aborted" {
		t.Fatalf("status = %q, want aborted", res.Status)
	}
	if calls != 0 {
		t.Fatalf("model should not be called after cancel, calls=%d", calls)
	}
}

func TestSessionMetaSurfacedInViews(t *testing.T) {
	s := NewSessionStore(t.TempDir())
	key := "subagent:sub-xyz"
	if err := s.SetSessionMeta(key, SessionMeta{
		ParentTaskID: "main-1", RootTaskID: "main-1", Origin: "subagent",
		Mode: "continuable", Label: "worker A", DelegationDepth: 1,
	}); err != nil {
		t.Fatalf("SetSessionMeta: %v", err)
	}
	// 子会话 RecordRound 后元数据仍在。
	if err := s.RecordRound(key, SessionRound{TaskID: "sub-xyz", TaskText: "任务", Reply: "完成", Status: "done"}); err != nil {
		t.Fatalf("RecordRound: %v", err)
	}
	list, ok := s.ListSessions().([]SessionBrief)
	if !ok || len(list) != 1 {
		t.Fatalf("ListSessions = %#v", s.ListSessions())
	}
	b := list[0]
	if b.Origin != "subagent" || b.ParentTaskID != "main-1" || b.RootTaskID != "main-1" || b.Mode != "continuable" || b.Label != "worker A" || b.DelegationDepth != 1 {
		t.Fatalf("brief meta wrong: %+v", b)
	}
	if d := s.SessionDetail(key, 5); d == nil {
		t.Fatal("SessionDetail nil")
	}
}
