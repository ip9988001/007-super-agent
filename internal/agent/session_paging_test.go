package agent

import (
	"strings"
	"testing"
)

// 翻新（rollover）后，SessionDetail / SessionDetailPage 应把 prev_sessions 的旧段与
// 当前段按时间顺序合并：默认取合并后的最近 n 轮；before 游标向前翻页。
func TestSessionDetailMergesRolloverSegments(t *testing.T) {
	s := NewSessionStore(t.TempDir())
	key := "k-merge"
	for _, txt := range []string{"轮1", "轮2", "轮3"} {
		if err := s.RecordRound(key, SessionRound{TaskID: "a-" + txt, TaskText: txt, Status: "done"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Rollover(key, NewSessionID(), "摘要", "LLM 摘要", 300000); err != nil {
		t.Fatalf("Rollover: %v", err)
	}
	for _, txt := range []string{"轮4", "轮5"} {
		if err := s.RecordRound(key, SessionRound{TaskID: "b-" + txt, TaskText: txt, Status: "done"}); err != nil {
			t.Fatal(err)
		}
	}

	// 全量：旧段 3 轮 + 当前段 2 轮，按时间顺序。
	d := s.SessionDetail(key, 50).(SessionDetailView)
	if len(d.Rounds) != 5 || d.Total != 5 || d.HasMore {
		t.Fatalf("合并后应为 5 轮 total=5 has_more=false，实为 rounds=%d total=%d has_more=%v", len(d.Rounds), d.Total, d.HasMore)
	}
	for i, want := range []string{"轮1", "轮2", "轮3", "轮4", "轮5"} {
		if d.Rounds[i].TaskText != want {
			t.Fatalf("第 %d 轮=%q，want %q", i, d.Rounds[i].TaskText, want)
		}
	}

	// 默认 n=2：取合并后的最近 2 轮（跨段），并标出还有更早的。
	d2 := s.SessionDetail(key, 2).(SessionDetailView)
	if len(d2.Rounds) != 2 || d2.Rounds[0].TaskText != "轮4" || d2.Rounds[1].TaskText != "轮5" {
		t.Fatalf("最近 2 轮不对：%+v", d2.Rounds)
	}
	if !d2.HasMore || d2.Total != 5 {
		t.Fatalf("应当还有更早轮次：has_more=%v total=%d", d2.HasMore, d2.Total)
	}
	// 简报取最新一轮（不是本页最后一条）
	if d2.Brief.Status != "done" || !strings.Contains(d2.Brief.LastTask, "轮5") {
		t.Fatalf("brief 应取最新一轮：%+v", d2.Brief)
	}

	// before=2 向前翻页 → 轮2、轮3
	p := s.SessionDetailPage(key, 2, 2).(SessionDetailView)
	if len(p.Rounds) != 2 || p.Rounds[0].TaskText != "轮2" || p.Rounds[1].TaskText != "轮3" {
		t.Fatalf("before=2 页不对：%+v", p.Rounds)
	}
	if !p.HasMore || p.Before != 2 || p.Total != 5 {
		t.Fatalf("第 2 页分页信息不对：%+v", p)
	}
	// before=4 → 轮1，已到底
	p2 := s.SessionDetailPage(key, 2, 4).(SessionDetailView)
	if len(p2.Rounds) != 1 || p2.Rounds[0].TaskText != "轮1" || p2.HasMore {
		t.Fatalf("before=4 页不对：%+v", p2)
	}
	// before 超过总数 → 空页，不 panic
	p3 := s.SessionDetailPage(key, 2, 99).(SessionDetailView)
	if len(p3.Rounds) != 0 || p3.Before != 99 {
		t.Fatalf("before 越界页不对：%+v", p3)
	}
}
