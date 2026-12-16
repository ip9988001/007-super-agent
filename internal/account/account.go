// Package account 查询 DeepSeek 账户余额（官方 GET /user/balance），带短缓存。
package account

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// DefaultTTL 是余额缓存的存活时间：官方接口没有文档化的频率限制，
// 60 秒足够 UI 刷新，又不会把接口打爆。
const DefaultTTL = 60 * time.Second

// Balance 是给 UI 的余额快照。
type Balance struct {
	Available bool      `json:"available"`
	Currency  string    `json:"currency"`
	Total     string    `json:"total"`
	Granted   string    `json:"granted"`
	ToppedUp  string    `json:"topped_up"`
	FetchedAt time.Time `json:"fetched_at"`
	Stale     bool      `json:"stale"`           // true = 本次拉取失败，返回的是上次缓存
	Error     string    `json:"error,omitempty"` // 拉取失败原因（UI 可显示「余额 --」）
}

// Client 是带缓存的余额查询器。
type Client struct {
	APIKey  string
	BaseURL string
	TTL     time.Duration
	HTTP    *http.Client

	mu       sync.Mutex
	cache    *Balance
	cachedAt time.Time
}

// New 建查询器；baseURL 为空用 https://api.deepseek.com。
func New(apiKey, baseURL string) *Client {
	return &Client{
		APIKey:  apiKey,
		BaseURL: strings.TrimRight(baseURL, "/"),
		TTL:     DefaultTTL,
		HTTP:    &http.Client{Timeout: 10 * time.Second},
	}
}

// Get 返回余额：缓存有效直接返回；过期则拉取，失败时返回上次缓存并标 stale。
func (c *Client) Get() Balance {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.cache != nil && now.Sub(c.cachedAt) < c.ttl() {
		return *c.cache
	}
	b, err := c.fetch()
	if err != nil {
		if c.cache != nil {
			stale := *c.cache
			stale.Stale = true
			stale.Error = err.Error()
			return stale
		}
		return Balance{FetchedAt: now, Stale: true, Error: err.Error()}
	}
	b.FetchedAt = now
	c.cache = &b
	c.cachedAt = now
	return b
}

func (c *Client) ttl() time.Duration {
	if c.TTL > 0 {
		return c.TTL
	}
	return DefaultTTL
}

type balanceResponse struct {
	IsAvailable  bool `json:"is_available"`
	BalanceInfos []struct {
		Currency     string `json:"currency"`
		TotalBalance string `json:"total_balance"`
		GrantedBal   string `json:"granted_balance"`
		ToppedUpBal  string `json:"topped_up_balance"`
	} `json:"balance_infos"`
}

func (c *Client) fetch() (Balance, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return Balance{}, fmt.Errorf("account: 未配置 DEEPSEEK_API_KEY")
	}
	base := c.BaseURL
	if base == "" {
		base = "https://api.deepseek.com"
	}
	req, err := http.NewRequest(http.MethodGet, base+"/user/balance", nil)
	if err != nil {
		return Balance{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return Balance{}, fmt.Errorf("account: 请求失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Balance{}, fmt.Errorf("account: 读响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(raw))
		if r := []rune(msg); len(r) > 200 {
			msg = string(r[:200])
		}
		return Balance{}, fmt.Errorf("account: API 返回 %d: %s", resp.StatusCode, msg)
	}
	var br balanceResponse
	if err := json.Unmarshal(raw, &br); err != nil {
		return Balance{}, fmt.Errorf("account: 解析失败: %w", err)
	}
	out := Balance{Available: br.IsAvailable, Currency: "CNY"}
	// 优先取 CNY；没有则取第一条。
	pick := -1
	for i, b := range br.BalanceInfos {
		if b.Currency == "CNY" {
			pick = i
			break
		}
	}
	if pick < 0 && len(br.BalanceInfos) > 0 {
		pick = 0
	}
	if pick >= 0 {
		b := br.BalanceInfos[pick]
		out.Currency = b.Currency
		out.Total = b.TotalBalance
		out.Granted = b.GrantedBal
		out.ToppedUp = b.ToppedUpBal
	}
	return out, nil
}
