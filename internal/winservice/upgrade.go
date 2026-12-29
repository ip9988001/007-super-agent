package winservice

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// UpgradeDecision 是一次升级健康门的结论。
type UpgradeDecision string

const (
	// DecisionCommit：新版本健康（或回滚后旧版本健康），保留新状态。
	DecisionCommit UpgradeDecision = "commit"
	// DecisionRollback：新版本不健康，需要回滚到旧版本 exe。
	DecisionRollback UpgradeDecision = "rollback"
)

// HealthFunc 检查一次服务是否健康：返回 nil 表示健康。
type HealthFunc func(ctx context.Context) error

// HTTPHealth 返回对 baseURL 的健康检查：GET <base>/sessions 与 GET <base>/
// 都返回 200 才算健康。baseURL 形如 http://127.0.0.1:6262；client 为 nil 时
// 用 5 秒超时的默认客户端。
func HTTPHealth(baseURL string, client *http.Client) HealthFunc {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	return func(ctx context.Context) error {
		if base == "" {
			return errors.New("health: empty base url")
		}
		for _, path := range []string{"/sessions", "/"} {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
			if err != nil {
				return fmt.Errorf("health %s: %w", path, err)
			}
			resp, err := client.Do(req)
			if err != nil {
				return fmt.Errorf("health %s: %w", path, err)
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("health %s: HTTP %d", path, resp.StatusCode)
			}
		}
		return nil
	}
}

// DecideUpgrade 在 timeout 内按 interval 轮询 healthy：
//   - 任一次 healthy 返回 nil → DecisionCommit, nil
//   - timeout 内始终不健康 / ctx 取消 → DecisionRollback, 最后一次错误
//
// timeout <= 0 时按 30s；interval <= 0 时按 1s。
func DecideUpgrade(ctx context.Context, timeout, interval time.Duration, healthy HealthFunc) (UpgradeDecision, error) {
	if healthy == nil {
		return DecisionRollback, errors.New("upgrade: nil health func")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if interval <= 0 {
		interval = time.Second
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		if err := ctx.Err(); err != nil {
			if lastErr != nil {
				return DecisionRollback, lastErr
			}
			return DecisionRollback, err
		}
		probeCtx, cancel := context.WithTimeout(ctx, interval)
		err := healthy(probeCtx)
		cancel()
		if err == nil {
			return DecisionCommit, nil
		}
		lastErr = err
		if !time.Now().Before(deadline) {
			return DecisionRollback, lastErr
		}
		wait := interval
		if rem := time.Until(deadline); rem < wait {
			wait = rem
		}
		if wait <= 0 {
			return DecisionRollback, lastErr
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return DecisionRollback, lastErr
		case <-t.C:
		}
	}
}
