package agent

import "testing"

// TestSessionUnreadAndRunningState：侧栏状态圆点数据源（阶段 19）：
// 有未查看新消息 → Unread=true；MarkRead 后变 false；再次 RecordRound 又变 true；
// MarkRunning 计数（>0 → Running=true）归零自动清掉。
func TestSessionUnreadAndRunningState(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "ui-unread-1"
	if err := s.RecordRound(key, SessionRound{TaskID: "t1", TaskText: "任务一", Reply: "ok", Status: "done"}); err != nil {
		t.Fatal(err)
	}
	find := func(st *SessionStore) SessionBrief {
		for _, b := range st.ListSessions().([]SessionBrief) {
			if b.Key == key {
				return b
			}
		}
		t.Fatalf("session %s not found", key)
		return SessionBrief{}
	}
	if b := find(s); !b.Unread || b.Running {
		t.Fatalf("after first round want unread=true running=false, got %+v", b)
	}
	// 运行态计数：+2 → Running；-1 仍 Running；-1 清零。
	s.MarkRunning(key, 1)
	s.MarkRunning(key, 1)
	if b := find(s); !b.Running || !b.Unread {
		t.Fatalf("running+2 want running=true unread=true, got %+v", b)
	}
	s.MarkRunning(key, -1)
	if b := find(s); !b.Running {
		t.Fatalf("running-1 should stay running, got %+v", b)
	}
	s.MarkRunning(key, -1)
	if b := find(s); b.Running {
		t.Fatalf("running cleared should be false, got %+v", b)
	}
	// 查看后变已读。
	if err := s.MarkRead(key); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	if b := find(s); b.Unread {
		t.Fatalf("after MarkRead want unread=false, got %+v", b)
	}
	// 新消息（新一轮）又变未读。
	if err := s.RecordRound(key, SessionRound{TaskID: "t2", TaskText: "任务二", Reply: "ok", Status: "done"}); err != nil {
		t.Fatal(err)
	}
	if b := find(s); !b.Unread {
		t.Fatalf("after new round want unread=true, got %+v", b)
	}
	// 持久化：LastViewedAt 落盘；重开 store 后已读状态保留。
	if err := s.MarkRead(key); err != nil {
		t.Fatal(err)
	}
	s2 := NewSessionStore(dir)
	if b := find(s2); b.Unread {
		t.Fatalf("reloaded store should keep read state, got %+v", b)
	}
	if err := s.MarkRead("no-such-session"); err == nil {
		t.Fatal("MarkRead on missing session should error")
	}
}
