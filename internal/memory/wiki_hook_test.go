package memory

import (
	"sync/atomic"
	"testing"
	"time"
)

// Wiki 写入后应触发索引钩子（异步），语义召回不必等次日精炼。
func TestWriteWikiTriggersHook(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var n int32
	s.SetWikiHook(func() { atomic.AddInt32(&n, 1) })
	if err := s.WriteWiki(WikiEntry{Kind: KindConcepts, Title: "hook-test", Summary: "摘要", Body: "正文"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&n) == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("钩子未触发，n=%d", atomic.LoadInt32(&n))
}
