package winservice

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestDecideUpgradeCommitsFirstTry(t *testing.T) {
	d, err := DecideUpgrade(context.Background(), time.Second, 10*time.Millisecond, func(ctx context.Context) error {
		return nil
	})
	if d != DecisionCommit || err != nil {
		t.Fatalf("got (%s, %v), want (commit, nil)", d, err)
	}
}

func TestDecideUpgradeCommitsAfterRetries(t *testing.T) {
	var calls int32
	d, err := DecideUpgrade(context.Background(), 2*time.Second, 10*time.Millisecond, func(ctx context.Context) error {
		if atomic.AddInt32(&calls, 1) < 3 {
			return errors.New("still starting")
		}
		return nil
	})
	if d != DecisionCommit || err != nil {
		t.Fatalf("got (%s, %v), want (commit, nil)", d, err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
}

func TestDecideUpgradeRollsBackOnHealthFailure(t *testing.T) {
	var calls int32
	d, err := DecideUpgrade(context.Background(), 40*time.Millisecond, 5*time.Millisecond, func(ctx context.Context) error {
		atomic.AddInt32(&calls, 1)
		return errors.New("HTTP 502")
	})
	if d != DecisionRollback {
		t.Fatalf("decision = %s, want rollback", d)
	}
	if err == nil || err.Error() != "HTTP 502" {
		t.Fatalf("err = %v, want last health error", err)
	}
	if calls < 2 {
		t.Fatalf("calls = %d, want retries before giving up", calls)
	}
}

func TestDecideUpgradeRollsBackOnCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	d, err := DecideUpgrade(ctx, time.Second, 10*time.Millisecond, func(ctx context.Context) error {
		return errors.New("should not be called")
	})
	if d != DecisionRollback || err == nil {
		t.Fatalf("got (%s, %v), want (rollback, error)", d, err)
	}
}

func TestDecideUpgradeNilHealthRollsBack(t *testing.T) {
	d, err := DecideUpgrade(context.Background(), time.Second, time.Millisecond, nil)
	if d != DecisionRollback || err == nil {
		t.Fatalf("got (%s, %v), want (rollback, error)", d, err)
	}
}

func TestHTTPHealthMockGateway(t *testing.T) {
	var sessionsStatus int32 = http.StatusOK
	var rootStatus int32 = http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sessions":
			w.WriteHeader(int(atomic.LoadInt32(&sessionsStatus)))
			_, _ = w.Write([]byte("[]"))
		case "/":
			w.WriteHeader(int(atomic.LoadInt32(&rootStatus)))
			_, _ = w.Write([]byte("<html>ui</html>"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	h := HTTPHealth(srv.URL+"/", srv.Client())
	if err := h(context.Background()); err != nil {
		t.Fatalf("healthy gateway reported error: %v", err)
	}
	atomic.StoreInt32(&sessionsStatus, http.StatusServiceUnavailable)
	if err := h(context.Background()); err == nil {
		t.Fatal("expected error when /sessions is 503")
	}
	atomic.StoreInt32(&sessionsStatus, http.StatusOK)
	atomic.StoreInt32(&rootStatus, http.StatusInternalServerError)
	if err := h(context.Background()); err == nil {
		t.Fatal("expected error when / is 500")
	}
	atomic.StoreInt32(&rootStatus, http.StatusOK)
	// HTTPHealth 挂进 DecideUpgrade：坏网关 → 回滚。
	atomic.StoreInt32(&sessionsStatus, http.StatusServiceUnavailable)
	d, _ := DecideUpgrade(context.Background(), 20*time.Millisecond, 5*time.Millisecond, h)
	if d != DecisionRollback {
		t.Fatalf("decision = %s, want rollback for unhealthy gateway", d)
	}
	atomic.StoreInt32(&sessionsStatus, http.StatusOK)
	d, err := DecideUpgrade(context.Background(), time.Second, 10*time.Millisecond, h)
	if d != DecisionCommit || err != nil {
		t.Fatalf("got (%s, %v), want (commit, nil)", d, err)
	}
}
