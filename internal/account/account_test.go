package account

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestBalanceParseAndCache(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"is_available": true,
			"balance_infos": []map[string]string{
				{"currency": "USD", "total_balance": "1.00", "granted_balance": "0", "topped_up_balance": "1.00"},
				{"currency": "CNY", "total_balance": "108.88", "granted_balance": "0", "topped_up_balance": "108.88"},
			},
		})
	}))
	defer srv.Close()

	c := New("test-key", srv.URL)
	b := c.Get()
	if !b.Available || b.Currency != "CNY" || b.Total != "108.88" {
		t.Fatalf("余额解析不对：%+v", b)
	}
	// 第二次应命中缓存（不发请求）。
	_ = c.Get()
	if n := atomic.LoadInt32(&hits); n != 1 {
		t.Fatalf("缓存未生效，请求了 %d 次", n)
	}
}

// 拉取失败：有缓存返回上次快照并标 stale；无缓存返回 error 字段。
func TestBalanceFailFallback(t *testing.T) {
	var fail int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.LoadInt32(&fail) == 1 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"is_available":  true,
			"balance_infos": []map[string]string{{"currency": "CNY", "total_balance": "5.00"}},
		})
	}))
	defer srv.Close()
	c := New("k", srv.URL)
	c.TTL = time.Millisecond
	_ = c.Get()
	atomic.StoreInt32(&fail, 1)
	time.Sleep(5 * time.Millisecond)
	b := c.Get()
	if !b.Stale || b.Total != "5.00" || b.Error == "" {
		t.Fatalf("失败降级不对：%+v", b)
	}

	c2 := New("k", srv.URL)
	b2 := c2.Get()
	if !b2.Stale || b2.Error == "" {
		t.Fatalf("无缓存失败应返回 error：%+v", b2)
	}
}
