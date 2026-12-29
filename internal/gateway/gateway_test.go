package gateway

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"007-super-agent/internal/config"
	"007-super-agent/internal/ledger"

	_ "modernc.org/sqlite"
)

type recorder struct {
	mu  sync.Mutex
	got []string
}

func (r *recorder) handle(e Envelope) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = append(r.got, e.TaskID)
	return "done"
}

func (r *recorder) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.got...)
}

func newTestGateway(t *testing.T, merge, forced time.Duration, maxPend int) (*Gateway, *recorder, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = merge
	cfg.ForcedWake = forced
	cfg.MaxPending = maxPend
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close(l) })
	rec := &recorder{}
	gw := New(cfg, l, rec.handle)
	gw.Start()
	t.Cleanup(gw.Stop)
	return gw, rec, dir
}

func postEnvelope(t *testing.T, srv *httptest.Server, task, text string) (int, Receipt) {
	t.Helper()
	b, _ := json.Marshal(Envelope{TaskID: task, Text: text, Source: "test", TS: time.Now().UTC().Format(time.RFC3339)})
	resp, err := http.Post(srv.URL+"/wake", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	var rec Receipt
	_ = json.NewDecoder(resp.Body).Decode(&rec)
	return resp.StatusCode, rec
}

func TestValidation(t *testing.T) {
	gw, _, _ := newTestGateway(t, time.Minute, 3*time.Minute, 100)
	srv := httptest.NewServer(gw)
	defer srv.Close()

	if code, _ := postEnvelope(t, srv, "", "hi"); code != http.StatusBadRequest {
		t.Fatalf("empty task_id: got %d, want 400", code)
	}
	if code, _ := postEnvelope(t, srv, "t1", ""); code != http.StatusBadRequest {
		t.Fatalf("empty text: got %d, want 400", code)
	}
	resp, err := http.Post(srv.URL+"/wake", "application/json", bytes.NewReader([]byte("{bad json")))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad json: got %d, want 400", resp.StatusCode)
	}
	resp, err = http.Get(srv.URL + "/wake")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET: got %d, want 405", resp.StatusCode)
	}
}

func TestMergeAndSerial(t *testing.T) {
	gw, rec, dir := newTestGateway(t, 2*time.Second, 5*time.Second, 100)
	srv := httptest.NewServer(gw)
	defer srv.Close()

	if code, r := postEnvelope(t, srv, "t1", "first"); code != 200 || r.Merged {
		t.Fatalf("first t1: code=%d merged=%v", code, r.Merged)
	}
	if code, r := postEnvelope(t, srv, "t1", "second"); code != 200 || !r.Merged {
		t.Fatalf("second t1: code=%d merged=%v, want merged", code, r.Merged)
	}
	if code, r := postEnvelope(t, srv, "t2", "other"); code != 200 || r.Merged {
		t.Fatalf("t2: code=%d merged=%v", code, r.Merged)
	}

	// 合并窗口 2 秒后 worker 串行处理：t1 只处理 1 次，t2 单独 1 次。
	deadline := time.Now().Add(10 * time.Second)
	for {
		if got := rec.list(); len(got) == 2 {
			if got[0] != "t1" || got[1] != "t2" {
				t.Fatalf("processed order = %v, want [t1 t2]", got)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for processing, got %v", rec.list())
		}
		time.Sleep(50 * time.Millisecond)
	}
	// 回执落盘 2 个文件。
	ents, err := os.ReadDir(filepath.Join(dir, "receipts"))
	if err != nil || len(ents) != 2 {
		t.Fatalf("receipt files = %d, err = %v", len(ents), err)
	}
	// handler 返回后网关还要在 finish() 里标 inbox DONE 并更新水位；rec.list() 先于
	// finish 可见，Windows 调度间隙下直接断言会偶发读到位点 acked=1。轮询等水位追平。
	wDeadline := time.Now().Add(5 * time.Second)
	for {
		w := gw.Watermark()
		if w.Seen == 3 && w.Acked == 2 && !w.UnackedAlert {
			break
		}
		if time.Now().After(wDeadline) {
			t.Fatalf("watermark = %+v, want seen=3 acked=2 alert=false", w)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestQueueFull(t *testing.T) {
	// 窗口设 30 分钟，处理来不及发生，队列上限 1：第二条直接 503。
	gw, _, _ := newTestGateway(t, 30*time.Minute, 60*time.Minute, 1)
	srv := httptest.NewServer(gw)
	defer srv.Close()
	if code, _ := postEnvelope(t, srv, "a", "x"); code != 200 {
		t.Fatalf("first: got %d, want 200", code)
	}
	if code, _ := postEnvelope(t, srv, "b", "y"); code != http.StatusServiceUnavailable {
		t.Fatalf("second: got %d, want 503", code)
	}
}

func TestReceiptFileNameFormat(t *testing.T) {
	gw, _, dir := newTestGateway(t, time.Second, 2*time.Second, 100)
	srv := httptest.NewServer(gw)
	defer srv.Close()
	if code, _ := postEnvelope(t, srv, "t9", "x"); code != 200 {
		t.Fatalf("post: got %d", code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		ents, _ := os.ReadDir(filepath.Join(dir, "receipts"))
		if len(ents) == 1 {
			name := ents[0].Name()
			// G2-23 号：<毫秒时间戳>-<task_id>-<随机3字节hex>.json
			if name != "" && len(name) != len("1700000000000-t9-abcdef.json") {
				t.Fatalf("receipt name = %q, want <millis>-t9-<6hex>.json", name)
			}
			if !strings.Contains(name, "-t9-") {
				t.Fatalf("receipt name = %q, want task_id t9 in name", name)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for receipt file")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// postEnvelopeSeq 发带 seq 的信（第 14 步 B-02 去重用）。
func postEnvelopeSeq(t *testing.T, srv *httptest.Server, task, text string, seq int64) (int, Receipt) {
	t.Helper()
	b, _ := json.Marshal(Envelope{TaskID: task, Text: text, Source: "test", Seq: seq, TS: time.Now().UTC().Format(time.RFC3339)})
	resp, err := http.Post(srv.URL+"/wake", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	var rec Receipt
	_ = json.NewDecoder(resp.Body).Decode(&rec)
	return resp.StatusCode, rec
}

// TestDebounceSingle 是 B-01 的回归：孤信只等防抖（默认 3 秒），
// 不再干等 60 秒合并窗口——5 秒内必须处理完。
func TestDebounceSingle(t *testing.T) {
	gw, rec, _ := newTestGateway(t, time.Minute, 3*time.Minute, 100)
	srv := httptest.NewServer(gw)
	defer srv.Close()
	start := time.Now()
	if code, _ := postEnvelope(t, srv, "solo", "hi"); code != 200 {
		t.Fatalf("post: got %d", code)
	}
	deadline := start.Add(5 * time.Second)
	for {
		if got := rec.list(); len(got) == 1 && got[0] == "solo" {
			if d := time.Since(start); d > 5*time.Second {
				t.Fatalf("solo processed after %v, want < 5s", d)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for solo, got %v", rec.list())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestSequentialThree 是 fastSem 泄漏的回归测试（2026-11-17 实测）：
// processLane 的 Fast 完成路径曾漏放 fastSem，两个槽位被前两条任务
// 永久占满后，第三条起 tryDispatch 永远走 putBack，队列彻底堵死。
// 三条顺序任务必须全部完成，且 inbox 里三行都是 DONE。
func TestSequentialThree(t *testing.T) {
	gw, rec, _ := newTestGateway(t, 100*time.Millisecond, time.Minute, 100)
	srv := httptest.NewServer(gw)
	defer srv.Close()
	for _, task := range []string{"seq1", "seq2", "seq3"} {
		if code, _ := postEnvelope(t, srv, task, "hello "+task); code != 200 {
			t.Fatalf("post %s: code=%d", task, code)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if got := rec.list(); len(got) == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout: only %v completed, fast lane likely leaked", rec.list())
		}
		time.Sleep(20 * time.Millisecond)
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		rows, err := gw.led.ListInboxByStatus(ledger.InboxDone)
		if err != nil {
			t.Fatalf("list done: %v", err)
		}
		if len(rows) == 3 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for 3 DONE rows, got %+v", rows)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestInboxDedup 是 B-02 的去重：同 (task_id, seq) 重复投递只处理一次。
// 注意：第二次投递在内存里合并（mergeOpen），所以合并窗口只设 2 秒，
// 合并后 2 秒即处理，不用等满 60 秒。
func TestInboxDedup(t *testing.T) {
	gw, rec, _ := newTestGateway(t, 2*time.Second, 5*time.Second, 100)
	srv := httptest.NewServer(gw)
	defer srv.Close()
	if code, r := postEnvelopeSeq(t, srv, "dup", "first", 7); code != 200 || r.Merged {
		t.Fatalf("first: code=%d merged=%v", code, r.Merged)
	}
	if code, r := postEnvelopeSeq(t, srv, "dup", "first again", 7); code != 200 || !r.Merged {
		t.Fatalf("second: code=%d merged=%v, want merged", code, r.Merged)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if got := rec.list(); len(got) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout, got %v", rec.list())
		}
		time.Sleep(20 * time.Millisecond)
	}
	// inbox_queue 里同 (task_id, seq) 只有一行；收尾（DONE 标记）在
	// handler 返回后才跑，等它落袋再断言（防竞态）。
	deadline = time.Now().Add(5 * time.Second)
	var rows []ledger.InboxRow
	for {
		var err error
		rows, err = gw.led.ListInboxByStatus(ledger.InboxDone)
		if err != nil {
			t.Fatalf("list done: %v", err)
		}
		if len(rows) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for DONE row, got %+v", rows)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if rows[0].TaskID != "dup" || rows[0].Seq != 7 {
		t.Fatalf("done rows = %+v, want exactly one (dup, seq 7)", rows)
	}
}

// TestInboxReplay 是 B-02 的崩溃重放：处理前停掉进程，
// 重启后任务仍被处理且只处理一次。
func TestInboxReplay(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = time.Minute
	cfg.ForcedWake = 3 * time.Minute
	cfg.Debounce = 30 * time.Second // 防抖 30 秒：停掉时还没取走
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)

	rec1 := &recorder{}
	gw1 := New(cfg, l, rec1.handle)
	gw1.Start()
	srv := httptest.NewServer(gw1)
	if code, _ := postEnvelope(t, srv, "crash", "before kill"); code != 200 {
		t.Fatalf("post: got %d", code)
	}
	srv.Close()
	gw1.Stop() // 处理前停掉：行还是 PENDING
	if got := rec1.list(); len(got) != 0 {
		t.Fatalf("gw1 processed %v before stop, want none", got)
	}

	// 新进程：重放后立即处理（跳过剩余防抖），只处理一次。
	rec2 := &recorder{}
	gw2 := New(cfg, l, rec2.handle)
	n, err := gw2.ReplayInbox()
	if err != nil {
		t.Fatalf("ReplayInbox: %v", err)
	}
	if n != 1 {
		t.Fatalf("replayed = %d, want 1", n)
	}
	gw2.Start()
	defer gw2.Stop()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if got := rec2.list(); len(got) == 1 && got[0] == "crash" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for replay, got %v", rec2.list())
		}
		time.Sleep(20 * time.Millisecond)
	}
	// 收尾（DONE 标记）在 handler 返回后才跑，等它落袋再断言（防竞态）。
	deadline = time.Now().Add(5 * time.Second)
	var rows []ledger.InboxRow
	for {
		var err error
		rows, err = l.ListInboxByStatus(ledger.InboxDone)
		if err != nil {
			t.Fatalf("list done: %v", err)
		}
		if len(rows) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for DONE row, got %+v", rows)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestDualLane 是 B-08 的核心：长活堵住时短任务照样跑，不被堵住。
func TestDualLane(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = time.Minute
	cfg.ForcedWake = 3 * time.Minute
	cfg.Debounce = 100 * time.Millisecond
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var mu sync.Mutex
	var order []string
	handler := func(e Envelope) string {
		if e.TaskID == "long" {
			select {
			case started <- struct{}{}:
			default:
			}
			<-release // 长活一直堵着，直到测试放行
			return "done"
		}
		mu.Lock()
		order = append(order, e.TaskID)
		mu.Unlock()
		return "done"
	}
	gw := New(cfg, l, handler)
	gw.Start()
	defer gw.Stop()
	srv := httptest.NewServer(gw)
	defer srv.Close()

	if code, _ := postEnvelope(t, srv, "long", "sleep"); code != 200 {
		t.Fatalf("post long: got %d", code)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("long handler never started")
	}
	if code, _ := postEnvelope(t, srv, "short", "quick"); code != 200 {
		t.Fatalf("post short: got %d", code)
	}
	// 短任务必须在长活放行前就完成。
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		done := len(order) == 1 && order[0] == "short"
		mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("short not done while long blocked, order=%v", order)
		}
		time.Sleep(20 * time.Millisecond)
	}
	close(release)
}

// TestDualLaneMigration 是 B-08 的迁移：Fast 车道满了之后，
// 长活跑超迁移阈值就释放 Fast 槽位，后来的短任务不再干等。
func TestDualLaneMigration(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = time.Minute
	cfg.ForcedWake = 3 * time.Minute
	cfg.Debounce = 50 * time.Millisecond
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)

	started := make(chan string, 10)
	release := make(chan struct{})
	var mu sync.Mutex
	var done []string
	handler := func(e Envelope) string {
		if e.TaskID == "short3" {
			mu.Lock()
			done = append(done, e.TaskID)
			mu.Unlock()
			return "done"
		}
		started <- e.TaskID
		<-release
		return "done"
	}
	gw := New(cfg, l, handler)
	gw.SetLaneMigration(200 * time.Millisecond) // 测试用小阈值
	gw.Start()
	defer gw.Stop()
	srv := httptest.NewServer(gw)
	defer srv.Close()

	for _, task := range []string{"long1", "long2"} {
		if code, _ := postEnvelope(t, srv, task, "sleep"); code != 200 {
			t.Fatalf("post %s: got %d", task, code)
		}
	}
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("long handlers never started")
		}
	}
	// Fast 车道已满（2/2），第三个短任务进来。
	if code, _ := postEnvelope(t, srv, "short3", "quick"); code != 200 {
		t.Fatalf("post short3: got %d", code)
	}
	// 迁移阈值 200ms 后 Fast 槽位释放，short3 必须在长活放行前完成。
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		ok := len(done) == 1 && done[0] == "short3"
		mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("short3 not done after migration, done=%v", done)
		}
		time.Sleep(20 * time.Millisecond)
	}
	close(release)
}

// TestSweepStale 是 B-06 的重排：超 1800 秒未确认的 RUNNING 行自动重排 1 次，
// 且只重排 1 次（第二次扫荡不再动它）。
func TestSweepStale(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = time.Minute
	cfg.ForcedWake = 3 * time.Minute
	cfg.Debounce = 50 * time.Millisecond
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var mu sync.Mutex
	calls := 0
	handler := func(e Envelope) string {
		mu.Lock()
		calls++
		first := calls == 1
		mu.Unlock()
		if first {
			select {
			case started <- struct{}{}:
			default:
			}
			<-release // 第一次执行一直堵着，模拟超期未确认
		}
		return "done"
	}
	gw := New(cfg, l, handler)
	gw.Start()
	defer gw.Stop()
	var releaseOnce sync.Once
	releaseHandler := func() { releaseOnce.Do(func() { close(release) }) }
	// defer 是 LIFO：这里后注册 → 先于 gw.Stop() 执行。断言失败提前返回时也要放开 handler，
	// 否则 inflight.Wait() 会一直卡到包级 10 分钟超时（CI 上出现过）。
	defer releaseHandler()
	srv := httptest.NewServer(gw)
	defer srv.Close()

	if code, _ := postEnvelope(t, srv, "stale1", "wedged"); code != 200 {
		t.Fatalf("post: got %d", code)
	}
	select {
	case <-started:
	case <-time.After(20 * time.Second):
		t.Fatal("handler never started")
	}
	// 把 RUNNING 行的 updated_ts 拨到 3 小时前，模拟超期。
	running, err := l.ListInboxByStatus(ledger.InboxRunning)
	if err != nil || len(running) != 1 {
		t.Fatalf("running rows = %+v, err = %v, want exactly one", running, err)
	}
	if err := backdateInboxRow(t, filepath.Join(dir, "ledger.db"), running[0].ID, 3*time.Hour); err != nil {
		t.Fatalf("backdate: %v", err)
	}
	gw.sweepStale()
	// 重排后行回到 PENDING 且 retry_count=1，副本立即被取走执行（第二次调用）。
	deadline := time.Now().Add(20 * time.Second)
	for {
		mu.Lock()
		n := calls
		mu.Unlock()
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("requeued copy never ran, calls=%d", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
	pending, err := l.ListInboxByStatus(ledger.InboxPending)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending rows after requeue = %+v, err = %v, want none", pending, err)
	}
	// 收尾（DONE 标记）在 handler 返回后才跑，等它落袋再断言（防竞态）。
	deadline = time.Now().Add(20 * time.Second)
	var done []ledger.InboxRow
	for {
		var err error
		done, err = l.ListInboxByStatus(ledger.InboxDone)
		if err != nil {
			t.Fatalf("list done: %v", err)
		}
		if len(done) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for DONE row, got %+v", done)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// 第二次扫荡：retry_count 已是 1，不再重排。
	gw.sweepStale()
	mu.Lock()
	n := calls
	mu.Unlock()
	if n != 2 {
		t.Fatalf("second sweep requeued again, calls=%d, want 2", n)
	}
	// 记账行：watchdog-requeue 恰好 1 行。
	rows, err := l.ListExecutions("stale1", 10)
	if err != nil {
		t.Fatalf("ListExecutions: %v", err)
	}
	requeues := 0
	for _, r := range rows {
		if r.ToolID == "watchdog-requeue" {
			requeues++
		}
	}
	if requeues != 1 {
		t.Fatalf("requeue ledger rows = %d, want 1 (rows=%+v)", requeues, rows)
	}
	releaseHandler()
}

// backdateInboxRow 用独立连接把某行的 updated_ts 拨早 d（测试用）。
func backdateInboxRow(t *testing.T, dbPath string, id int64, d time.Duration) error {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	old := time.Now().UTC().Add(-d).Format(time.RFC3339)
	_, err = db.Exec(`UPDATE inbox_queue SET updated_ts = ? WHERE id = ?`, old, id)
	return err
}

// TestEnqueueReplayKeepsSessionKey 是第二步的重放：带 SessionKey 的
// InboxRow 重放后 Envelope 里 SessionKey 还在，Source/Text/Seq 等
// 其他字段也不变。
func TestEnqueueReplayKeepsSessionKey(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = time.Minute
	cfg.ForcedWake = 3 * time.Minute
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)

	rec := &recorder{}
	gw := New(cfg, l, rec.handle) // 不 Start：直接查内存队列，不走 worker
	row := ledger.InboxRow{
		ID: 7, TS: "2026-12-02T00:00:00Z", SessionID: "s",
		SessionKey: "wecom:door-test-s2", TaskID: "replay-key",
		Seq: 9, Source: "wecom", Text: "重放带 key", Status: ledger.InboxPending,
	}
	gw.enqueueReplay(row)
	gw.mu.Lock()
	it, ok := gw.pending["replay-key"]
	gw.mu.Unlock()
	if !ok {
		t.Fatal("enqueueReplay 后内存队列里没有 replay-key")
	}
	env := it.env
	if env.SessionKey != "wecom:door-test-s2" {
		t.Fatalf("重放后 Envelope.SessionKey=%q，want wecom:door-test-s2", env.SessionKey)
	}
	if env.TaskID != "replay-key" || env.Text != "重放带 key" || env.Source != "wecom" || env.Seq != 9 || env.TS != "2026-12-02T00:00:00Z" {
		t.Fatalf("重放后其他字段变了: %+v", env)
	}
	if it.rowID != 7 {
		t.Fatalf("rowID=%d，want 7（重放行 id 应原样带上）", it.rowID)
	}
}

// oldInboxTableNoSessionKey 是第二步之前的 inbox_queue 建表（改前
// schema.sql 原样，无 session_key 列），专用于造旧库测迁移与重放。
const oldInboxTableNoSessionKey = `
CREATE TABLE inbox_queue (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ts          TEXT    NOT NULL,
    session_id  TEXT    NOT NULL,
    task_id     TEXT    NOT NULL,
    inbound_seq INTEGER NOT NULL DEFAULT 0,
    source      TEXT    NOT NULL DEFAULT '',
    text        TEXT    NOT NULL,
    status      TEXT    NOT NULL,
    retry_count INTEGER NOT NULL DEFAULT 0,
    created_ts  TEXT    NOT NULL,
    updated_ts  TEXT    NOT NULL
);
`

// TestReplayOldRowEmptySessionKey 是第二步的旧行重放：没有 session_key
// 列的旧表 + 一行旧信，Open 补列后走 ReplayInbox 全程不报错；
// 读出的旧行与重放出的 Envelope.SessionKey 都是空串（按无 key 跑），
// TaskID/Text/Source/Seq 等其他字段不变。
func TestReplayOldRowEmptySessionKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("sql open: %v", err)
	}
	oldRow := oldInboxTableNoSessionKey + `
INSERT INTO inbox_queue (ts, session_id, task_id, inbound_seq, source, text, status, retry_count, created_ts, updated_ts)
VALUES ('2026-12-01T00:00:00Z', 's-old', 'old-row', 3, 'wecom', '旧信', 'PENDING', 0, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z');
`
	if _, err := db.Exec(oldRow); err != nil {
		db.Close()
		t.Fatalf("build old inbox table: %v", err)
	}
	db.Close()

	l, err := ledger.Open(path) // 触发迁移：补 session_key 列
	if err != nil {
		t.Fatalf("ledger.Open old db: %v", err)
	}
	defer ledger.Close(l)

	rows, err := l.ListInboxByStatus(ledger.InboxPending)
	if err != nil || len(rows) != 1 || rows[0].SessionKey != "" {
		t.Fatalf("旧行读回 rows=%+v err=%v，want 1 行且 SessionKey 为空", rows, err)
	}

	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = time.Minute
	cfg.ForcedWake = 3 * time.Minute
	cfg.MaxPending = 100
	rec := &recorder{}
	gw := New(cfg, l, rec.handle) // 不 Start：直接查内存队列
	n, err := gw.ReplayInbox()
	if err != nil {
		t.Fatalf("ReplayInbox: %v", err)
	}
	if n != 1 {
		t.Fatalf("replayed = %d, want 1", n)
	}
	gw.mu.Lock()
	it, ok := gw.pending["old-row"]
	gw.mu.Unlock()
	if !ok {
		t.Fatal("重放后内存队列里没有 old-row")
	}
	env := it.env
	if env.SessionKey != "" {
		t.Fatalf("旧行重放后 Envelope.SessionKey=%q，want 空串（按无 key 跑）", env.SessionKey)
	}
	if env.TaskID != "old-row" || env.Text != "旧信" || env.Source != "wecom" || env.Seq != 3 {
		t.Fatalf("旧行重放后其他字段变了: %+v", env)
	}
}

// waitInboxStatus 等 inbox 行到指定状态（G1 新测试共用）：
// handler 跑完、finish 标号都是异步的，轮询等落袋再断言，防竞态。
func waitInboxStatus(t *testing.T, l *ledger.Ledger, status, taskID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rows, err := l.ListInboxByStatus(status)
		if err != nil {
			t.Fatalf("ListInboxByStatus(%s): %v", status, err)
		}
		for _, r := range rows {
			if r.TaskID == taskID {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("inbox 行 task=%s 在 5 秒内未到 %s", taskID, status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitFile 轮询等文件落盘（最多 5 秒）并返回内容。finish 先标 inbox 终态、
// 再写失败回执/plan_state，等 inbox 的测试要防两步之间的调度间隙（Windows 上更明显）。
func waitFile(t *testing.T, path, what string) []byte {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, err := os.ReadFile(path)
		if err == nil {
			return b
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s：%v", what, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// readPlanState 读 data/sessions/<task_id>/plan_state.json 的 status 字段。
// finish 先标 inbox 行（MarkInboxDone/FAILED）再写 plan_state，调用方
// 等到 inbox 终态时 plan_state 可能还差一次落盘；这里与 waitInboxStatus
// 同口径轮询等文件出现，防止 Windows 上的调度间隙把正常收尾误判成缺文件。
func readPlanState(t *testing.T, dir, taskID string) string {
	t.Helper()
	path := filepath.Join(dir, "sessions", taskID, "plan_state.json")
	deadline := time.Now().Add(5 * time.Second)
	var b []byte
	for {
		var err error
		b, err = os.ReadFile(path)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("plan_state.json 应存在：%v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("plan_state.json 应为合法 JSON：%v", err)
	}
	return m["status"]
}

// TestFinishAgentErrorMarksFailed 是 G1-1 号：handler 回 agent_error 时 inbox 行标 FAILED，plan_state 写 FAILED。
func TestFinishAgentErrorMarksFailed(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = time.Minute
	cfg.ForcedWake = 3 * time.Minute
	cfg.Debounce = 50 * time.Millisecond
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)
	gw := New(cfg, l, func(e Envelope) string { return "agent_error" })
	gw.Start()
	defer gw.Stop()
	srv := httptest.NewServer(gw)
	defer srv.Close()
	if code, _ := postEnvelope(t, srv, "fail1", "boom"); code != 200 {
		t.Fatalf("post fail1: got %d", code)
	}
	waitInboxStatus(t, l, ledger.InboxFailed, "fail1")
	if st := readPlanState(t, dir, "fail1"); st != "FAILED" {
		t.Fatalf("plan_state status=%q, want FAILED", st)
	}
}

// TestFinishPanickedWritesFailureReply 是 G1-6 号：handler 一 panic 就写失败回执、
// 标 FAILED 且 fail_reason 非空、plan_state 写 FAILED，不重试。
func TestFinishPanickedWritesFailureReply(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = time.Minute
	cfg.ForcedWake = 3 * time.Minute
	cfg.Debounce = 50 * time.Millisecond
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)
	var logBuf bytes.Buffer
	oldLog := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(oldLog)
	gw := New(cfg, l, func(e Envelope) string { panic("测试 panic：模拟崩溃") })
	gw.Start()
	defer gw.Stop()
	srv := httptest.NewServer(gw)
	defer srv.Close()
	if code, _ := postEnvelope(t, srv, "panic1", "boom"); code != 200 {
		t.Fatalf("post panic1: got %d", code)
	}
	waitInboxStatus(t, l, ledger.InboxFailed, "panic1")
	b := waitFile(t, filepath.Join(dir, "artifacts", "panic1", "reply.md"), "panic 失败回执应落盘")
	for _, want := range []string{"测试 panic", "请重发一次"} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("失败回执应含 %q，实为 %q", want, string(b))
		}
	}
	if !strings.Contains(logBuf.String(), "gateway handler panic") {
		t.Fatalf("日志应有 gateway handler panic 行，实为 %q", logBuf.String())
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("sql open: %v", err)
	}
	defer db.Close()
	var reason string
	if err := db.QueryRow(`SELECT fail_reason FROM inbox_queue WHERE task_id = ?`, "panic1").Scan(&reason); err != nil {
		t.Fatalf("查 fail_reason: %v", err)
	}
	if strings.TrimSpace(reason) == "" {
		t.Fatal("fail_reason 应非空")
	}
	if st := readPlanState(t, dir, "panic1"); st != "FAILED" {
		t.Fatalf("plan_state status=%q, want FAILED", st)
	}
}

// TestProcessLanePanicsDirectly 是 G1-6 号的直接打法：包内单测直接调 processLane，
// 传一个必 panic 的 handler → 失败回执落盘、inbox 行 FAILED 且 fail_reason 非空、
// plan_state 写 FAILED，不重试（retry_count 保持 0）。
func TestProcessLanePanicsDirectly(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = time.Minute
	cfg.ForcedWake = 3 * time.Minute
	cfg.Debounce = 50 * time.Millisecond
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)
	gw := New(cfg, l, func(e Envelope) string { panic("直接调 processLane：模拟崩溃") })
	gw.SetSession("test-session")
	id, _, err := l.EnqueueInbox(ledger.InboxRecord{SessionID: "test-session", TaskID: "panic2", Text: "boom"})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if err := l.MarkInboxRunning(id); err != nil {
		t.Fatalf("mark RUNNING: %v", err)
	}
	// 直接调 processLane 须先占 Fast 槽位并 Add(1)：tryDispatch 平时做这两步，
	// processLane 完成时会在 Fast 路径上释放槽位并 Done，缺了就会永远等。
	gw.fastSem <- struct{}{}
	gw.inflight.Add(1)
	gw.processLane(&pendingItem{env: Envelope{TaskID: "panic2", Text: "boom"}, rowID: id, running: true})
	rows, err := l.ListInboxByStatus(ledger.InboxFailed)
	if err != nil || len(rows) != 1 || rows[0].TaskID != "panic2" {
		t.Fatalf("inbox FAILED 行=%+v err=%v, want panic2 一行", rows, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "artifacts", "panic2", "reply.md"))
	if err != nil {
		t.Fatalf("panic 失败回执应落盘：%v", err)
	}
	if !strings.Contains(string(b), "直接调 processLane") || !strings.Contains(string(b), "请重发一次") {
		t.Fatalf("失败回执应含 panic 摘要与重发提示，实为 %q", string(b))
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("sql open: %v", err)
	}
	defer db.Close()
	var reason string
	var retry int
	if err := db.QueryRow(`SELECT fail_reason, retry_count FROM inbox_queue WHERE task_id = ?`, "panic2").Scan(&reason, &retry); err != nil {
		t.Fatalf("查 fail_reason: %v", err)
	}
	if strings.TrimSpace(reason) == "" {
		t.Fatal("fail_reason 应非空")
	}
	if retry != 0 {
		t.Fatalf("panic 不重试，retry_count=%d", retry)
	}
	if st := readPlanState(t, dir, "panic2"); st != "FAILED" {
		t.Fatalf("plan_state status=%q, want FAILED", st)
	}
}

// TestFinishSuccessWritesPlanStateDone 是 G1-7 号：正常任务跑完 inbox 行 DONE，plan_state 写 DONE。
func TestFinishSuccessWritesPlanStateDone(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = time.Minute
	cfg.ForcedWake = 3 * time.Minute
	cfg.Debounce = 50 * time.Millisecond
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)
	gw := New(cfg, l, func(e Envelope) string { return "done" })
	gw.Start()
	defer gw.Stop()
	srv := httptest.NewServer(gw)
	defer srv.Close()
	if code, _ := postEnvelope(t, srv, "ok1", "hi"); code != 200 {
		t.Fatalf("post ok1: got %d", code)
	}
	waitInboxStatus(t, l, ledger.InboxDone, "ok1")
	if st := readPlanState(t, dir, "ok1"); st != "DONE" {
		t.Fatalf("plan_state status=%q, want DONE", st)
	}
}

// TestBlankTextRejected 是 G1-11 号：空白文本回 400，不进账本。
func TestBlankTextRejected(t *testing.T) {
	gw, _, dir := newTestGateway(t, time.Minute, 3*time.Minute, 100)
	srv := httptest.NewServer(gw)
	defer srv.Close()
	if code, _ := postEnvelope(t, srv, "blank1", "   \n"); code != http.StatusBadRequest {
		t.Fatalf("blank text: got %d, want 400", code)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("sql open: %v", err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM inbox_queue`).Scan(&n); err != nil {
		t.Fatalf("count inbox: %v", err)
	}
	if n != 0 {
		t.Fatalf("空白文本不应进账本，inbox 行数=%d", n)
	}
}

// TestStaleThresholdFormula 是 G2-13 号：阈值必须是 3000 秒，
// 算式 = DefaultTimeBudget(900 秒) + MaxTimeout(1800 秒) + 300 秒缓冲。
func TestStaleThresholdFormula(t *testing.T) {
	if staleThreshold != 3000*time.Second {
		t.Fatalf("staleThreshold = %v, want 3000s (900 + 1800 + 300)", staleThreshold)
	}
}

// TestMergeKeepsAppendedText 是 G2-23 号：同 task_id 在合并窗口内追加的信，
// 文本要拼进执行时拿到的 env.Text；回执文件名要带 task_id。
func TestMergeKeepsAppendedText(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = 2 * time.Second
	cfg.ForcedWake = 5 * time.Second
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)
	var mu sync.Mutex
	var got []string
	handler := func(e Envelope) string {
		mu.Lock()
		got = append(got, e.Text)
		mu.Unlock()
		return "done"
	}
	gw := New(cfg, l, handler)
	gw.Start()
	defer gw.Stop()
	srv := httptest.NewServer(gw)
	defer srv.Close()
	if code, r := postEnvelope(t, srv, "t1", "first"); code != 200 || r.Merged {
		t.Fatalf("first t1: code=%d merged=%v", code, r.Merged)
	}
	if code, r := postEnvelope(t, srv, "t1", "second"); code != 200 || !r.Merged {
		t.Fatalf("second t1: code=%d merged=%v, want merged", code, r.Merged)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for handler, got %d calls", n)
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	text := got[0]
	mu.Unlock()
	if !strings.Contains(text, "first") || !strings.Contains(text, "second") {
		t.Fatalf("handler text = %q, want both first and second", text)
	}
	if !strings.Contains(text, "[60 秒内追加的消息]") {
		t.Fatalf("handler text = %q, want append header", text)
	}
	// 回执文件在 handler 返回后的 finish() 里异步落盘：轮询等待（CI 满载时
	// handler 刚被调用就立刻 ReadDir 可能还没写完，曾导致 windows-latest 偶发失败）。
	var ents []os.DirEntry
	rdeadline := time.Now().Add(5 * time.Second)
	for {
		ents, err = os.ReadDir(filepath.Join(dir, "receipts"))
		if err == nil && len(ents) == 1 {
			break
		}
		if time.Now().After(rdeadline) {
			t.Fatalf("receipt files = %d, err = %v", len(ents), err)
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !strings.Contains(ents[0].Name(), "-t1-") {
		t.Fatalf("receipt name = %q, want task_id t1 in name", ents[0].Name())
	}
}

// TestEnqueueRejectsWhileRunning 是 G2-14 号 b：取走后同 task_id 再投，
// 不建新行、不并发，回 merged:true；finish 注销后才能再投。
func TestEnqueueRejectsWhileRunning(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = time.Minute
	cfg.ForcedWake = 3 * time.Minute
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)
	gw := New(cfg, l, func(e Envelope) string { return "done" })
	ts := time.Now().UTC().Format(time.RFC3339)
	merged, full, err := gw.enqueue(Envelope{TaskID: "run1", Text: "first", Source: "test", TS: ts})
	if err != nil || merged || full {
		t.Fatalf("first enqueue: merged=%v full=%v err=%v", merged, full, err)
	}
	gw.mu.Lock()
	it := gw.take("run1")
	gw.mu.Unlock()
	if it == nil {
		t.Fatal("take run1: got nil")
	}
	merged, _, err = gw.enqueue(Envelope{TaskID: "run1", Text: "second", Source: "test", TS: ts})
	if err != nil || !merged {
		t.Fatalf("second enqueue while running: merged=%v err=%v, want merged=true", merged, err)
	}
	running, err := l.ListInboxByStatus(ledger.InboxRunning)
	if err != nil || len(running) != 1 {
		t.Fatalf("running rows = %+v, err = %v, want exactly one (no new row)", running, err)
	}
	pending, err := l.ListInboxByStatus(ledger.InboxPending)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending rows = %+v, err = %v, want none", pending, err)
	}
	gw.finish(it, false)
	merged, _, err = gw.enqueue(Envelope{TaskID: "run1", Text: "third", Source: "test", TS: ts})
	if err != nil || merged {
		t.Fatalf("third enqueue after finish: merged=%v err=%v, want new row", merged, err)
	}
}

// TestRunningDeregisteredOnPanic 是 G2-14 号 b：handler panic 时 finish
// 仍被调到，running 登记必须注销，否则同 task_id 永远投不进来。
func TestRunningDeregisteredOnPanic(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = time.Minute
	cfg.ForcedWake = 3 * time.Minute
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)
	gw := New(cfg, l, func(e Envelope) string { panic("boom-test") })
	ts := time.Now().UTC().Format(time.RFC3339)
	if _, _, err := gw.enqueue(Envelope{TaskID: "p1", Text: "x", Source: "test", TS: ts}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	gw.mu.Lock()
	it := gw.take("p1")
	gw.mu.Unlock()
	if it == nil {
		t.Fatal("take p1: got nil")
	}
	// 直接调 processLane 须先占 Fast 槽位并 Add(1)：tryDispatch 平时做这两步。
	gw.fastSem <- struct{}{}
	gw.inflight.Add(1)
	gw.processLane(it) // 同步跑完：panic → finish
	gw.mu.Lock()
	_, still := gw.running["p1"]
	gw.mu.Unlock()
	if still {
		t.Fatal("running still has p1 after panic finish, want deregistered")
	}
	failed, err := l.ListInboxByStatus(ledger.InboxFailed)
	if err != nil || len(failed) != 1 {
		t.Fatalf("failed rows = %+v, err = %v, want exactly one", failed, err)
	}
}

// TestPutBackMergesOldText 是 G2-14 号 a：putBack 丢旧条之前，旧信原文
// 追加进新项、merged 计数并进新项；旧行标 FAILED 且 fail_reason 写清并入的新行。
func TestPutBackMergesOldText(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)
	gw := New(cfg, l, func(e Envelope) string { return "done" })
	idOld, _, err := l.EnqueueInbox(ledger.InboxRecord{SessionID: "s", TaskID: "t1", Seq: 1, Text: "old"})
	if err != nil {
		t.Fatalf("enqueue old: %v", err)
	}
	idNew, _, err := l.EnqueueInbox(ledger.InboxRecord{SessionID: "s", TaskID: "t1", Seq: 2, Text: "new"})
	if err != nil {
		t.Fatalf("enqueue new: %v", err)
	}
	if err := l.MarkInboxRunning(idOld); err != nil {
		t.Fatalf("mark old RUNNING: %v", err)
	}
	newIt := &pendingItem{env: Envelope{TaskID: "t1", Text: "new"}, firstSeen: time.Now(), seq: 2, rowID: idNew}
	oldIt := &pendingItem{env: Envelope{TaskID: "t1", Text: "old"}, firstSeen: time.Now(), seq: 1, rowID: idOld, merged: 2, running: true}
	gw.mu.Lock()
	gw.pending["t1"] = newIt
	gw.order = []string{"t1"}
	gw.running["t1"] = oldIt
	gw.mu.Unlock()
	gw.putBack(oldIt)
	if len(newIt.appendedTexts) != 1 || newIt.appendedTexts[0] != "old" {
		t.Fatalf("new appendedTexts = %q, want [old]", newIt.appendedTexts)
	}
	if newIt.merged != 2 {
		t.Fatalf("new merged = %d, want 2 (old count carried over)", newIt.merged)
	}
	gw.mu.Lock()
	_, still := gw.running["t1"]
	gw.mu.Unlock()
	if still {
		t.Fatal("running still has t1 after putBack discard, want deregistered")
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("sql open: %v", err)
	}
	defer db.Close()
	var status, reason string
	if err := db.QueryRow(`SELECT status, fail_reason FROM inbox_queue WHERE id = ?`, idOld).Scan(&status, &reason); err != nil {
		t.Fatalf("query old row: %v", err)
	}
	if status != "FAILED" || reason != fmt.Sprintf("putBack merged into %d", idNew) {
		t.Fatalf("old row status=%q fail_reason=%q, want FAILED / putBack merged into %d", status, reason, idNew)
	}
}

// TestTaskIDTooLongRejected 是 050 号：wake 入口对超长 task_id 直接回 400，
// 不建目录、不进账本；上限整字符正常通过。
// 上限走平台 helper：Unix 200 字符（050 号口径）；Windows 120 字符（文件名组件限制）。
func TestTaskIDTooLongRejected(t *testing.T) {
	gw, _, dir := newTestGateway(t, 2*time.Second, 5*time.Second, 100)
	srv := httptest.NewServer(gw)
	defer srv.Close()
	maxLen := taskIDHardLimitForTest()
	long282 := strings.Repeat("x", 282)
	if code, _ := postEnvelope(t, srv, long282, "hi"); code != http.StatusBadRequest {
		t.Fatalf("282-char task_id: got %d, want 400", code)
	}
	if code, _ := postEnvelope(t, srv, strings.Repeat("x", maxLen+1), "hi"); code != http.StatusBadRequest {
		t.Fatalf("%d-char task_id: got %d, want 400", maxLen+1, code)
	}
	if maxLen < 200 {
		// Windows 上限更严：200 字符（原口径下合法）在 Windows 也要 400。
		if code, _ := postEnvelope(t, srv, strings.Repeat("x", 200), "hi"); code != http.StatusBadRequest {
			t.Fatalf("200-char task_id: got %d, want 400", code)
		}
	}
	// 超长 id 不进账本、不建目录。
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("sql open: %v", err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM inbox_queue WHERE task_id = ?`, long282).Scan(&n); err != nil || n != 0 {
		t.Fatalf("long task rows = %d, err = %v, want 0", n, err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "sessions", long282)); err == nil {
		t.Fatalf("sessions dir for long task_id exists: %v", fi)
	}
	// 上限整字符：正常通过并最终 DONE。
	taskOK := strings.Repeat("y", maxLen)
	if code, r := postEnvelope(t, srv, taskOK, "hi"); code != 200 || r.Merged {
		t.Fatalf("%d-char task_id: code=%d merged=%v, want 200/new", maxLen, code, r.Merged)
	}
	waitInboxStatus(t, gw.led, ledger.InboxDone, taskOK)
}

// TestPutBackSpinResendCreatesNewRow 是 G2-14 号 a 的真实路径：X1+X2 合并停放，
// 取走后 Fast 满走 putBack 自旋；窗口过期后 X3 重发必须建新行、旧文本并进
// 新项、旧行标 FAILED，不再回 merged:true 丢文本。旧单测 TestPutBackMergesOldText
// 只靠伪造状态覆盖 putBack 合并分支，本用例走 enqueue/take/putBack 真实函数。
func TestPutBackSpinResendCreatesNewRow(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.MergeWindow = 200 * time.Millisecond
	cfg.ForcedWake = 3 * time.Minute
	cfg.MaxPending = 100
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)
	gw := New(cfg, l, func(e Envelope) string { return "done" })
	ts := time.Now().UTC().Format(time.RFC3339)
	// X1 入队，X2 在窗口内合并。
	if _, _, err := gw.enqueue(Envelope{TaskID: "spin1", Text: "OLD-SPIN", Source: "test", TS: ts}); err != nil {
		t.Fatalf("enqueue X1: %v", err)
	}
	if merged, _, err := gw.enqueue(Envelope{TaskID: "spin1", Text: "PARK-SPIN", Source: "test", TS: ts}); err != nil || !merged {
		t.Fatalf("enqueue X2: merged=%v err=%v, want merged", merged, err)
	}
	// 窗口过期后取走（模拟 Fast 满 → putBack 自旋）。
	time.Sleep(300 * time.Millisecond)
	gw.mu.Lock()
	it := gw.take("spin1")
	gw.mu.Unlock()
	if it == nil {
		t.Fatal("take spin1: got nil")
	}
	if !strings.Contains(it.env.Text, "OLD-SPIN") || !strings.Contains(it.env.Text, "PARK-SPIN") {
		t.Fatalf("taken text = %q, want OLD-SPIN and PARK-SPIN", it.env.Text)
	}
	gw.putBack(it)
	gw.mu.Lock()
	_, still := gw.running["spin1"]
	gw.mu.Unlock()
	if still {
		t.Fatal("running still has spin1 during putBack spin, want deregistered")
	}
	// X3 重发（窗口已过期）：必须建新行，不回 merged。
	merged, _, err := gw.enqueue(Envelope{TaskID: "spin1", Text: "NEW-SPIN", Source: "test", TS: ts})
	if err != nil || merged {
		t.Fatalf("enqueue X3 during spin: merged=%v err=%v, want new row", merged, err)
	}
	// 新项里有旧文本与 merged 计数；order 里 task_id 只出现一次。
	gw.mu.Lock()
	newIt := gw.pending["spin1"]
	count := 0
	for _, oid := range gw.order {
		if oid == "spin1" {
			count++
		}
	}
	gw.mu.Unlock()
	if newIt == nil {
		t.Fatal("pending spin1: got nil after X3")
	}
	if len(newIt.appendedTexts) != 1 || !strings.Contains(newIt.appendedTexts[0], "OLD-SPIN") || !strings.Contains(newIt.appendedTexts[0], "PARK-SPIN") {
		t.Fatalf("new appendedTexts = %q, want old text with both markers", newIt.appendedTexts)
	}
	if newIt.merged != 1 {
		t.Fatalf("new merged = %d, want 1 (X2 count carried over)", newIt.merged)
	}
	if count != 1 {
		t.Fatalf("order has spin1 %d times, want 1", count)
	}
	// 账本：旧行 FAILED + fail_reason 指新行；新行 PENDING。
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("sql open: %v", err)
	}
	defer db.Close()
	var oldStatus, reason string
	if err := db.QueryRow(`SELECT status, fail_reason FROM inbox_queue WHERE task_id = ? ORDER BY id ASC LIMIT 1`, "spin1").Scan(&oldStatus, &reason); err != nil {
		t.Fatalf("query old row: %v", err)
	}
	var newID int64
	var newStatus string
	if err := db.QueryRow(`SELECT id, status FROM inbox_queue WHERE task_id = ? ORDER BY id DESC LIMIT 1`, "spin1").Scan(&newID, &newStatus); err != nil {
		t.Fatalf("query new row: %v", err)
	}
	if oldStatus != "FAILED" || reason != fmt.Sprintf("putBack merged into %d", newID) {
		t.Fatalf("old row status=%q fail_reason=%q, want FAILED / putBack merged into %d", oldStatus, reason, newID)
	}
	if newStatus != "PENDING" {
		t.Fatalf("new row status=%q, want PENDING", newStatus)
	}
	// 新项取走跑完：三段文本都在，行变 DONE。
	gw.mu.Lock()
	it2 := gw.take("spin1")
	gw.mu.Unlock()
	if it2 == nil {
		t.Fatal("take new spin1: got nil")
	}
	if !strings.Contains(it2.env.Text, "OLD-SPIN") || !strings.Contains(it2.env.Text, "PARK-SPIN") || !strings.Contains(it2.env.Text, "NEW-SPIN") {
		t.Fatalf("final text = %q, want OLD/PARK/NEW markers", it2.env.Text)
	}
	gw.finish(it2, false)
	waitInboxStatus(t, l, ledger.InboxDone, "spin1")
}

// TestInboxDedupAfterDone 是 G2-24 号附带发现：DONE 之后再投同一 (task_id, seq)
// 应回 200 merged:true、不建新行、不报 500；PENDING 期重投行为不变；
// 不同 seq 的新信正常建行。
func TestInboxDedupAfterDone(t *testing.T) {
	gw, _, _ := newTestGateway(t, 2*time.Second, 5*time.Second, 100)
	srv := httptest.NewServer(gw)
	defer srv.Close()
	if code, r := postEnvelopeSeq(t, srv, "dupdone", "first", 7); code != 200 || r.Merged {
		t.Fatalf("first: code=%d merged=%v", code, r.Merged)
	}
	// PENDING 期重投：仍 merged:true。
	if code, r := postEnvelopeSeq(t, srv, "dupdone", "again pending", 7); code != 200 || !r.Merged {
		t.Fatalf("pending resend: code=%d merged=%v, want merged", code, r.Merged)
	}
	// 等 DONE 再重投同一 seq：200 merged:true，不建新行。
	waitInboxStatus(t, gw.led, ledger.InboxDone, "dupdone")
	if code, r := postEnvelopeSeq(t, srv, "dupdone", "again done", 7); code != 200 || !r.Merged {
		t.Fatalf("done resend: code=%d merged=%v, want 200 merged", code, r.Merged)
	}
	// 不同 seq 正常建行。
	if code, r := postEnvelopeSeq(t, srv, "dupdone", "next seq", 8); code != 200 || r.Merged {
		t.Fatalf("seq 8: code=%d merged=%v, want 200/new", code, r.Merged)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(gw.cfg.ResolveDataDir(), "ledger.db"))
	if err != nil {
		t.Fatalf("sql open: %v", err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM inbox_queue WHERE task_id = ?`, "dupdone").Scan(&n); err != nil || n != 2 {
		t.Fatalf("dupdone rows = %d, err = %v, want 2 (seq 7 + seq 8)", n, err)
	}
}
