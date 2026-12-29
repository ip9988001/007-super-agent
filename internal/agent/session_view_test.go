package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 会话列表：按最后活跃倒序、标题取首轮任务首行、状态取最近一轮。
func TestListSessions(t *testing.T) {
	s := NewSessionStore(t.TempDir())
	base := time.Now().UTC()
	if err := s.RecordRound("k1", SessionRound{TS: base.Add(-time.Hour), TaskID: "t1", TaskText: "写 5 行代码", Status: "done"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordRound("k2", SessionRound{TS: base, TaskID: "t2", TaskText: "查端口", Status: "partial"}); err != nil {
		t.Fatal(err)
	}
	v := s.ListSessions()
	list, ok := v.([]SessionBrief)
	if !ok || len(list) != 2 {
		t.Fatalf("ListSessions 类型/条数不对：%T %v", v, v)
	}
	if list[0].Key != "k2" {
		t.Fatalf("应按最后活跃倒序，首条=%s", list[0].Key)
	}
	if list[0].Title != "查端口" || list[0].Status != "partial" {
		t.Fatalf("标题/状态不对：%+v", list[0])
	}
	if list[1].Title != "写 5 行代码" {
		t.Fatalf("标题不对：%+v", list[1])
	}
}

// 会话详情：最近 n 轮；不存在的 key 返回 nil。
func TestSessionDetail(t *testing.T) {
	s := NewSessionStore(t.TempDir())
	for _, txt := range []string{"第一轮", "第二轮", "第三轮"} {
		if err := s.RecordRound("k", SessionRound{TaskID: "t", TaskText: txt, Status: "done"}); err != nil {
			t.Fatal(err)
		}
	}
	v := s.SessionDetail("k", 2)
	d, ok := v.(SessionDetailView)
	if !ok {
		t.Fatalf("类型不对：%T", v)
	}
	if len(d.Rounds) != 2 {
		t.Fatalf("应返回 2 轮，实际 %d", len(d.Rounds))
	}
	if !strings.Contains(d.Rounds[len(d.Rounds)-1].TaskText, "第三轮") {
		t.Fatalf("最后一轮不对：%+v", d.Rounds)
	}
	if s.SessionDetail("nope", 5) != nil {
		t.Fatal("不存在的 key 应返回 nil")
	}
}

// TestSessionDetailLegacyReplyFromArtifact（阶段 23）：旧会话落库被截到 2000 字，
// 但 artifacts/<taskID>/reply.md 保留全文时，SessionDetail 直接展示全文；
// 存盘历史本身不被改写，模型上下文仍按 2000 字截断。
func TestSessionDetailLegacyReplyFromArtifact(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "k-legacy"
	id := s.Ensure(key)
	stored := strings.Repeat("旧", 2000)
	if err := s.RecordRound(key, SessionRound{TaskID: "old-task", TaskText: "旧任务", Reply: stored, Status: "done"}); err != nil {
		t.Fatal(err)
	}
	full := strings.Repeat("新", 3000) + "\n| 53 | Pinealon | 10mg*10vials | 430 |"
	artDir := filepath.Join(dir, "artifacts", "old-task")
	if err := os.MkdirAll(artDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artDir, "reply.md"), []byte(full), 0o600); err != nil {
		t.Fatal(err)
	}
	d, ok := s.SessionDetail(key, 5).(SessionDetailView)
	if !ok || len(d.Rounds) != 1 {
		t.Fatalf("SessionDetail 类型/条数不对：%T", s.SessionDetail(key, 5))
	}
	if d.Rounds[0].Reply != strings.TrimSpace(full) {
		t.Fatalf("旧会话应展示 reply.md 全文，得到长度 %d（期望 %d）", len([]rune(d.Rounds[0].Reply)), len([]rune(strings.TrimSpace(full))))
	}
	// 存盘历史不被改写；模型上下文仍按 2000 字截断。
	rounds := s.Rounds(id, 5)
	if len([]rune(rounds[0].Reply)) != 2000 {
		t.Fatalf("旧历史存盘不应被改写，得到 %d 字", len([]rune(rounds[0].Reply)))
	}
	if ctx := FormatRounds(rounds); strings.Contains(ctx, "Pinealon") {
		t.Fatal("模型上下文应只保留前 2000 字，不应包含全文尾部")
	}
}

// 标题：普通任务取首行；桥格式（上下文块在前）取最后一个非空行。
func TestTitleText(t *testing.T) {
	if got := titleText("写 5 行代码\n只回代码"); got != "写 5 行代码" {
		t.Fatalf("普通任务=%q", got)
	}
	bridge := "【会话上下文 · 桥侧注入】\n门牌号=x\n最近上文：\n- [2026-11-28 15:24:35] 什么意思？\n---\n你试试 9701 这个端口"
	if got := titleText(bridge); got != "你试试 9701 这个端口" {
		t.Fatalf("桥格式=%q", got)
	}
}
