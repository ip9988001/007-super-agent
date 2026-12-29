package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSessionDetailOriginalText：对话页显示用户原话 —— SessionDetail 从
// artifacts/<taskID>/original.txt 读出原文放进 OriginalText；缺文件时为空（前端回退解析【原话】）。
func TestSessionDetailOriginalText(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	taskID := "t-orig"
	if err := os.MkdirAll(filepath.Join(dir, "artifacts", taskID), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "artifacts", taskID, "original.txt"), []byte("帮我看看这个目录\n第二行"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordRound("ui-x", SessionRound{
		TaskID: taskID, TaskText: "【任务书】\n任务：帮我看目录\n\n【原话】\n帮我看看这个目录\n第二行",
		Reply: "完成", Status: "done",
	}); err != nil {
		t.Fatalf("RecordRound: %v", err)
	}
	d := s.SessionDetail("ui-x", 5).(SessionDetailView)
	if len(d.Rounds) != 1 {
		t.Fatalf("rounds = %d", len(d.Rounds))
	}
	if got := d.Rounds[0].OriginalText; got != "帮我看看这个目录\n第二行" {
		t.Fatalf("OriginalText = %q", got)
	}
	// 没有 original.txt 的任务：字段为空，不报错。
	if err := s.RecordRound("ui-x", SessionRound{TaskID: "t-missing", TaskText: "【任务书】\n任务：旧", Reply: "ok", Status: "done"}); err != nil {
		t.Fatal(err)
	}
	d = s.SessionDetail("ui-x", 5).(SessionDetailView)
	for _, r := range d.Rounds {
		if r.TaskID == "t-missing" && r.OriginalText != "" {
			t.Fatalf("missing original should be empty: %q", r.OriginalText)
		}
	}
	// 路径穿越式 taskID 不读盘。
	if got := s.originalTaskText(`..\..\secret`); got != "" {
		t.Fatalf("traversal taskID should return empty, got %q", got)
	}
}

// TestSessionWorkspaceGroupingFields：会话工作目录字段用于 WebUI 左侧按工作区分组；
// 旧会话没有 workspace 时回落 DefaultWorkspace；子会话保留 origin=subagent。
func TestSessionWorkspaceGroupingFields(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	s.DefaultWorkspace = `X:\000777\workspace`

	// 旧主会话：没有 workspace 字段 → 展示按默认工作区。
	if err := s.RecordRound("ui-old", SessionRound{TaskID: "t-old", TaskText: "旧任务", Reply: "ok", Status: "done"}); err != nil {
		t.Fatalf("RecordRound ui-old: %v", err)
	}
	// 新主会话：显式记录工作区（另一个目录 → 应单独成组）。
	if err := s.SetSessionWorkspace("ui-new", `D:\proj\POJIA`); err != nil {
		t.Fatalf("SetSessionWorkspace: %v", err)
	}
	// 同值幂等。
	if err := s.SetSessionWorkspace("ui-new", `D:\proj\POJIA`); err != nil {
		t.Fatalf("SetSessionWorkspace idempotent: %v", err)
	}
	if err := s.RecordRound("ui-new", SessionRound{TaskID: "t-new", TaskText: "新任务", Reply: "ok", Status: "done"}); err != nil {
		t.Fatalf("RecordRound ui-new: %v", err)
	}
	// 子智能体会话：origin=subagent + 自己的 workspace + label。
	if err := s.SetSessionMeta("subagent:sub-1", SessionMeta{
		ParentTaskID: "main-1", RootTaskID: "main-1", Origin: "subagent",
		Mode: "continuable", Label: "worker A", DelegationDepth: 1, Workspace: `X:\000777\workspace`,
	}); err != nil {
		t.Fatalf("SetSessionMeta: %v", err)
	}
	if err := s.RecordRound("subagent:sub-1", SessionRound{TaskID: "sub-1", TaskText: "子任务", Reply: "完成", Status: "done"}); err != nil {
		t.Fatalf("RecordRound sub: %v", err)
	}

	byKey := map[string]SessionBrief{}
	for _, b := range s.ListSessions().([]SessionBrief) {
		byKey[b.Key] = b
	}
	if got := byKey["ui-old"].Workspace; got != `X:\000777\workspace` {
		t.Fatalf("ui-old workspace = %q, want default workspace", got)
	}
	if got := byKey["ui-new"].Workspace; got != `D:\proj\POJIA` {
		t.Fatalf("ui-new workspace = %q, want D:\\proj\\POJIA", got)
	}
	sub := byKey["subagent:sub-1"]
	if sub.Origin != "subagent" || sub.Label != "worker A" || sub.Workspace != `X:\000777\workspace` {
		t.Fatalf("subagent brief meta wrong: %+v", sub)
	}

	// SessionDetail 的 brief 也带 workspace（刷新页面/直接打开用）。
	d, ok := s.SessionDetail("ui-new", 5).(SessionDetailView)
	if !ok {
		t.Fatalf("SessionDetail type unexpected: %#v", s.SessionDetail("ui-new", 5))
	}
	if d.Brief.Workspace != `D:\proj\POJIA` {
		t.Fatalf("detail brief workspace = %q", d.Brief.Workspace)
	}

	// 重新打开（模拟重启）：workspace 持久化在 state 文件里。
	s2 := NewSessionStore(dir)
	s2.DefaultWorkspace = `X:\000777\workspace`
	found := false
	for _, b := range s2.ListSessions().([]SessionBrief) {
		if b.Key == "ui-new" {
			found = true
			if b.Workspace != `D:\proj\POJIA` {
				t.Fatalf("workspace lost after reload: %q", b.Workspace)
			}
		}
	}
	if !found {
		t.Fatal("ui-new missing after reload")
	}
}
