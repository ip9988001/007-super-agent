// Package llm 是 007 超级 Agent 的 DeepSeek 模型客户端（接通大脑）。
//
// 设计依据（《超级Agent-全新设计方案》v1.5，第 1、2、4 轮）：
//   - Tier-1 分诊：固定前缀、短 JSON 输出；模型调用由 triage 包注入
//     ModelCallFunc，本包的 TriageCall 就是那个注入函数。
//   - DeepSeek 缓存分区：A 冻结前缀（宪法摘要 + L1 索引 + 分诊提示词头，
//     放最前、内容固定才能命中缓存）/ A2 换页摘要 / B 只追加历史 /
//     C 尾部懒加载。BuildMessages 保证这个顺序，绝不把可变内容插进 A 区。
//   - 费用按官方价算，整数毫分（0.001 元）记进 ledger.db expense_ledger：
//     V4.1 Flash 非高峰：输入缓存命中 ¥0.02/百万 token、缓存未命中 ¥1/百万、
//     输出 ¥4/百万（高峰 2 倍）；命中价是未命中价的 1/50。
//     费率出处：2026-11-17 实测的 DeepSeek 官方定价，见设计方案。
//   - 密钥只从环境变量或 600 权限 .env 读键名 DEEPSEEK_API_KEY，
//     值永远不进日志、不进账本、不进代码与测试数据。
//   - 调用失败返回错误，不伪造回复；参数化调用的参数只做最小校验
//     （空串、NUL 字节拒绝）。argv 经 exec 直接传给进程，不经过
//     /bin/sh，shell 元字符只是普通数据，不拦截（B-04 修复：
//     2026-11-18 ping0 真机测试里，正则参数里的 |() 曾被误杀）。
package llm

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"007-super-agent/internal/config"
	"007-super-agent/internal/executor"
	"007-super-agent/internal/ledger"
	"007-super-agent/internal/memory"
	"007-super-agent/internal/prompt"
	"007-super-agent/internal/registry"
	"007-super-agent/internal/sanitize"
	"007-super-agent/internal/winenv"
)

// DeepSeek 兼容 OpenAI 的地址与默认超时。
const (
	DefaultBaseURL = "https://api.deepseek.com"
	// DefaultBetaBaseURL 是前缀续写（prefix completion）端点，path 不带 /v1。
	DefaultBetaBaseURL = "https://api.deepseek.com/beta"
	DefaultTimeout     = 120 * time.Second
)

// V4.1 Flash 定价（毫分/百万 token，1 毫分 = 0.001 元；2026-11-17 官方价）。
const (
	priceHitMilliPerM  = 20   // 输入缓存命中 ¥0.02/百万
	priceMissMilliPerM = 1000 // 输入缓存未命中 ¥1/百万
	priceOutMilliPerM  = 4000 // 输出 ¥4/百万
	tokensPerMillion   = 1000000
)

// V4 Pro 定价（毫分/百万 token，非高峰；官方价 $0.022/$0.66/$1.98 × 6.67）。
const (
	priceProHitMilliPerM  = 147   // 输入缓存命中 ¥0.147/百万
	priceProMissMilliPerM = 4402  // 输入缓存未命中 ¥4.402/百万
	priceProOutMilliPerM  = 13207 // 输出 ¥13.207/百万
)

// modelPrices 是各模型的非高峰价表（毫分/百万 token）。
// deepseek-reasoner / deepseek-chat 是已退役旧别名：按 DeepSeek 官方
// 定价页（2026-11-17），两者已重定向到 V4.1 Flash（思考/非思考模式），
// 按 Flash 价计费；未知模型名默认按 Flash 价（并在注释里说明，
// 不要静默按旧 R1 价 $0.55/$2.19 算，那是已下架的历史价）。
func modelPrices(model string) (hit, miss, out int64) {
	switch model {
	case "deepseek-v4-pro":
		return priceProHitMilliPerM, priceProMissMilliPerM, priceProOutMilliPerM
	default: // deepseek-flash、deepseek-reasoner、deepseek-chat 及其他
		return priceHitMilliPerM, priceMissMilliPerM, priceOutMilliPerM
	}
}

// CostMilliForModel 按模型名算一次调用的费用（毫分，整数运算，
// 四舍五入到毫分；Peak 为真时高峰价 2 倍）。
func CostMilliForModel(model string, hit, miss, out int64, peak bool) int64 {
	ph, pm, po := modelPrices(model)
	total := hit*ph + miss*pm + out*po
	milli := (total + tokensPerMillion/2) / tokensPerMillion
	if peak {
		milli *= 2
	}
	return milli
}

// CostMilli 算一次调用的费用（毫分，整数运算，四舍五入到毫分；
// Peak 为真时高峰价 2 倍）。命中价是未命中价的 1/50。
// 保留给旧调用方：默认按 deepseek-flash 价。
func CostMilli(hit, miss, out int64, peak bool) int64 {
	return CostMilliForModel("deepseek-flash", hit, miss, out, peak)
}

// Message 是一条聊天消息（OpenAI 兼容格式）。
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	// Prefix 为 true 时是 assistant 预填（对话前缀续写，beta）：模型接着 content 往下写。
	Prefix bool `json:"prefix,omitempty"`
}

// Zones 是缓存分区输入：A 冻结前缀放最前且内容固定；A2 换页摘要；
// B 历史只追加；C 尾部懒加载放最后。BuildMessages 保证这个顺序。
type Zones struct {
	Frozen    string    // A 区：宪法摘要 + L1 索引 + 分诊提示词头
	Carryover string    // A2 区：换页摘要（无则留空）
	History   []Message // B 区：只追加的历史（不得改写、不得插队）
	Tail      string    // C 区：本次用户原话 / 尾部懒加载内容
}

// BuildMessages 按 A → A2 → B → C 拼消息。A 区是 system，
// 换页摘要单独一条 system（内容固定才能命中缓存），历史原样追加，
// 尾部是本次 user。Tail 为空时不拼最后一条。
func BuildMessages(z Zones) []Message {
	msgs := make([]Message, 0, len(z.History)+3)
	if strings.TrimSpace(z.Frozen) != "" {
		msgs = append(msgs, Message{Role: "system", Content: z.Frozen})
	}
	if strings.TrimSpace(z.Carryover) != "" {
		msgs = append(msgs, Message{Role: "system", Content: "换页摘要（上轮会话压缩，300K 换页链）：\n" + z.Carryover})
	}
	msgs = append(msgs, z.History...)
	if strings.TrimSpace(z.Tail) != "" {
		msgs = append(msgs, Message{Role: "user", Content: z.Tail})
	}
	return msgs
}

// Usage 是一次调用的 token 用量（直接取自 API 返回的 usage）。
type Usage struct {
	PromptTokens     int64
	CacheHitTokens   int64
	CacheMissTokens  int64
	CompletionTokens int64
}

// Client 是 DeepSeek 客户端。
type Client struct {
	Model   string
	BaseURL string
	// BetaBaseURL 是对话前缀续写用的 beta 端点（path 不带 /v1）。
	BetaBaseURL string
	APIKey      string
	Timeout     time.Duration
	Peak        bool    // 高峰价 2 倍，默认 false（非高峰价）
	Temperature float64 // 默认 0.2，分诊要确定性
	// OnReasoning 拿到模型思维链（reasoning_content）时的旁路回调；nil 时不产生开销。
	OnReasoning func(taskID, text string)

	Ledger    *ledger.Ledger
	SessionID string
	TaskID    string
	Mode      string       // 运行档位：unrestricted 时给技术类提示词拼授权块
	HTTP      *http.Client // nil 时用默认（带 Timeout）

	// DataDir 是 prompt 留痕的根目录（<DataDir>/prompts/<taskID>/）。
	// main 里接的是配置的 data 目录；空时退回 ./data。留痕只在
	// PROMPT_DUMP != 0 时写，见 dumpPrompt。
	DataDir string
}

// New 建一个客户端。APIKey 为空时 Chat 调用会明确报错，不静默。
func New(model, apiKey string) *Client {
	return &Client{
		Model: model, APIKey: apiKey,
		BaseURL: DefaultBaseURL, Timeout: timeoutFromEnv(),
		Temperature: 0.2,
	}
}

// timeoutFromEnv 读取 TIMEOUT_SEC，与 ResolveAPIKey 同口径先看进程环境再找 .env。
// 修复：此前 main 只打日志称模型调用按 TIMEOUT_SEC，但 New 始终硬编码 120s，
// 导致 .env 的 TIMEOUT_SEC 根本不生效。非法值退回 DefaultTimeout。
func timeoutFromEnv() time.Duration {
	parse := func(v string) (time.Duration, bool) {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 1 || n > 3600 {
			return 0, false
		}
		return time.Duration(n) * time.Second, true
	}
	if d, ok := parse(os.Getenv("TIMEOUT_SEC")); ok {
		return d
	}
	cands := append([]string{os.Getenv("SUPER_AGENT_ENV")}, config.DefaultEnvCandidates()...)
	for _, cand := range cands {
		if cand == "" {
			continue
		}
		kv, err := parseEnvFile(cand)
		if err != nil || kv == nil {
			continue
		}
		if d, ok := parse(kv["TIMEOUT_SEC"]); ok {
			return d
		}
	}
	return DefaultTimeout
}

// ResolveAPIKey 找密钥：先环境变量 DEEPSEEK_API_KEY，再按
// $SUPER_AGENT_ENV → /etc/super-agent/.env → ./.env 的顺序读 .env。
// 只返回“找到与否”，值本身只交给调用方，绝不写日志。
func ResolveAPIKey() (string, bool) {
	if v := os.Getenv("DEEPSEEK_API_KEY"); v != "" {
		return v, true
	}
	cands := append([]string{os.Getenv("SUPER_AGENT_ENV")}, config.DefaultEnvCandidates()...)
	for _, cand := range cands {
		if cand == "" {
			continue
		}
		kv, err := parseEnvFile(cand)
		if err != nil || kv == nil {
			continue
		}
		if v, ok := kv["DEEPSEEK_API_KEY"]; ok && v != "" {
			return v, true
		}
	}
	return "", false
}

// parseEnvFile 读 KEY=VALUE 文件（与 config 包同口径：跳过空行与 # 注释，
// 值两侧引号剥掉）。只给 ResolveAPIKey 用。
func parseEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && v[0] == v[len(v)-1] && (v[0] == '"' || v[0] == '\'') {
			v = v[1 : len(v)-1]
		}
		if k != "" {
			out[k] = v
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

type chatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int64 `json:"prompt_tokens"`
		PromptCacheHit   int64 `json:"prompt_cache_hit_tokens"`
		PromptCacheMiss  int64 `json:"prompt_cache_miss_tokens"`
		CompletionTokens int64 `json:"completion_tokens"`
	} `json:"usage"`
}

// Chat 调一次 /v1/chat/completions，返回模型原文与用量。
// APIKey 为空、非 200、choices 为空都返回错误，不伪造回复。
// 成功后把费用如实记进 expense_ledger（task_id 取 c.TaskID）；
// 记账失败只记日志，不吞掉回复。
// 要按任务归属记账时请用 ChatTask（传本次 taskID），不要共用 c.TaskID。
func (c *Client) Chat(ctx context.Context, msgs []Message) (string, Usage, error) {
	return c.chatWithTask(ctx, msgs, c.TaskID)
}

// ChatTask 与 Chat 相同，但费用行按传入的 taskID 归属。
// 分诊、精炼等每次调用都要带本次 taskID，费用才能按任务查。
func (c *Client) ChatTask(ctx context.Context, msgs []Message, taskID string) (string, Usage, error) {
	return c.chatWithTask(ctx, msgs, taskID)
}

// ensureRedline 是红线的**唯一漏斗**：任何路径只要最终要发一次模型调用，
// 都会经过 chatWithTask，所以在这里兜底就不会漏。
//
// 2026-12-04 查出 4 条路径绕过 CallTask 直接调 chatWithTask：
// Chat / CallWithHistory / SummarizeCarryover（翻新摘要）/ 内部带任务号的调用。
// 只在前置在 CallTask 里会漏掉这 4 条。
func (c *Client) ensureRedline(msgs []Message) []Message {
	if !prompt.Enabled(c.Mode) {
		return msgs
	}
	r := prompt.Redline()
	if r == "" {
		return msgs
	}
	for _, m := range msgs {
		if m.Role == "system" && prompt.HasRedline(m.Content) {
			return msgs
		}
	}
	out := make([]Message, 0, len(msgs)+1)
	out = append(out, Message{Role: "system", Content: r})
	return append(out, msgs...)
}

// chatWithTask 是 Chat 的真实实现。
func (c *Client) chatWithTask(ctx context.Context, msgs []Message, taskID string) (string, Usage, error) {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = DefaultBaseURL
	}
	return c.chat(ctx, msgs, taskID, base+"/v1/chat/completions")
}

// chatWithTaskPrefill 走 beta 端点的对话前缀续写：把 prefill 作为最后一条
// assistant 消息（prefix=true），模型接着往下写。path 是 /beta/chat/completions（无 /v1）。
func (c *Client) chatWithTaskPrefill(ctx context.Context, msgs []Message, taskID, prefill string) (string, Usage, error) {
	prefill = strings.TrimSpace(prefill)
	if prefill == "" {
		return c.chatWithTask(ctx, msgs, taskID)
	}
	msgs = append(msgs, Message{Role: "assistant", Content: prefill, Prefix: true})
	base := strings.TrimRight(c.BetaBaseURL, "/")
	if base == "" {
		base = DefaultBetaBaseURL
	}
	reply, u, err := c.chat(ctx, msgs, taskID, base+"/chat/completions")
	if err != nil {
		return "", u, err
	}
	// API 返回的 content 只有「预填之后」的部分，必须拼回前缀，
	// 否则拿到的是半截 JSON（实测：正文完整、但缺 {"action":...} 外壳）。
	return prefill + reply, u, nil
}

// chat 是统一的请求实现：url 由调用方给（正式 /v1/... 或 beta /beta/...）。
func (c *Client) chat(ctx context.Context, msgs []Message, taskID, url string) (string, Usage, error) {
	msgs = c.ensureRedline(msgs)
	if strings.TrimSpace(c.APIKey) == "" {
		return "", Usage{}, errors.New("llm: 未配置 DEEPSEEK_API_KEY")
	}
	if len(msgs) == 0 {
		return "", Usage{}, errors.New("llm: 消息为空")
	}
	body, err := json.Marshal(chatRequest{Model: c.Model, Messages: msgs, Temperature: c.Temperature})
	if err != nil {
		return "", Usage{}, fmt.Errorf("llm: 组请求失败: %w", err)
	}
	// P0 留痕：把「实际发出去的 messages」落盘（默认开，PROMPT_DUMP=0 关）。
	// 失败只记日志，绝不影响调用。
	c.dumpPrompt(msgs, taskID, url)
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	// 瞬时上游故障（408/429/5xx、空 choices、响应截断、单次超时）重试两次。
	// 每次都重新起一个 timeout 窗口；鉴权/参数错误不重试，避免无意义放大。
	const maxAttempts = 3
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		reply, reasoning, u, retryable, err := c.chatOnce(ctx, body, url, timeout)
		if err == nil {
			c.recordExpense(u, taskID)
			// 思维链旁路：拿到 reasoning_content 时通知（nil 零开销，panic 不连累调用）。
			if c.OnReasoning != nil && reasoning != "" {
				func() {
					defer func() {
						if pv := recover(); pv != nil {
							log.Printf("llm: OnReasoning panic task=%s: %v", taskID, pv)
						}
					}()
					c.OnReasoning(taskID, reasoning)
				}()
			}
			return reply, u, nil
		}
		lastErr = err
		if !retryable || attempt == maxAttempts || ctx.Err() != nil {
			return "", Usage{}, err
		}
		wait := time.Duration(1<<uint(attempt-1)) * time.Second
		log.Printf("llm: 调用重试 task=%s attempt=%d/%d wait=%s err=%v", taskID, attempt, maxAttempts, wait, err)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", Usage{}, lastErr
		case <-timer.C:
		}
	}
	return "", Usage{}, lastErr
}

// chatOnce 执行单次 HTTP 调用，并区分上游瞬时错误（可重试）与永久错误。
func (c *Client) chatOnce(ctx context.Context, body []byte, url string, timeout time.Duration) (reply, reasoning string, u Usage, retryable bool, err error) {
	actx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(actx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", "", Usage{}, false, fmt.Errorf("llm: 建请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: timeout}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", "", Usage{}, ctx.Err() == nil, fmt.Errorf("llm: 调用失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", "", Usage{}, ctx.Err() == nil, fmt.Errorf("llm: 读响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		retryable = resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return "", "", Usage{}, retryable, fmt.Errorf("llm: API 返回 %d: %s", resp.StatusCode, truncateRunes(string(raw), 600))
	}
	var cr chatResponse
	if err := json.Unmarshal(raw, &cr); err != nil {
		return "", "", Usage{}, true, fmt.Errorf("llm: 响应解析失败: %w", err)
	}
	if len(cr.Choices) == 0 {
		return "", "", Usage{}, true, errors.New("llm: 响应无 choices")
	}
	u = Usage{
		PromptTokens:     cr.Usage.PromptTokens,
		CacheHitTokens:   cr.Usage.PromptCacheHit,
		CacheMissTokens:  cr.Usage.PromptCacheMiss,
		CompletionTokens: cr.Usage.CompletionTokens,
	}
	return cr.Choices[0].Message.Content, cr.Choices[0].Message.ReasoningContent, u, false, nil
}

// recordExpense 把一次调用的费用记进 expense_ledger（按 taskID 归属）。
// 失败只记日志，不阻塞、不吞回复（账本坏了不该让一次好回答作废）。
func (c *Client) recordExpense(u Usage, taskID string) {
	if c.Ledger == nil {
		return
	}
	cost := CostMilliForModel(c.Model, u.CacheHitTokens, u.CacheMissTokens, u.CompletionTokens, c.Peak)
	_, err := c.Ledger.RecordExpense(ledger.ExpenseRecord{
		SessionID: c.SessionID, TaskID: taskID, Model: c.Model,
		PromptTokens: u.PromptTokens, CacheHitTokens: u.CacheHitTokens,
		CacheMissTokens: u.CacheMissTokens, CompletionTokens: u.CompletionTokens,
		CostCNYMilli: cost,
	})
	if err != nil {
		log.Printf("llm: record expense failed: %v", err)
	}
}

// CallTask 是通用的带任务归属的模型调用：frozen（冻结提示词 + 清单）
// 放 system 消息最前（缓存分区 A 区），tail 放最后一条 user 消息
// （C 区）。费用按 taskID 归属记账。TriageCall、规划器的 Plan/Verify
// 调用都走这里，不各写一套 HTTP 逻辑。

// withRedline 给 frozen 前置「共同红线」（幂等 + 档位门禁）。
//
// 为什么放在调用层：调模型的地方有 17 处（主循环、DIRECT、综合撰稿、翻新、
// 精炼、自查、入口改写、锻造 8 步、纠偏、前置写任务书），它们读的是不同资产。
// 在各自的提示词里写禁词必然有漏（2026-12-04 查出来综合撰稿和锻造 8 步完全裸奔），
// 只有在这里统一前置，才可能做到「一处不漏」。
func (c *Client) withRedline(frozen string) string {
	if !prompt.Enabled(c.Mode) {
		return frozen
	}
	return prompt.WithRedline(frozen)
}

func (c *Client) CallTask(taskID, frozen, tail string) (string, int64, int64, error) {
	return c.CallTaskCtx(context.Background(), taskID, frozen, tail)
}

// CallTaskCtx 与 CallTask 相同，但接受调用方 ctx：用户点「停止」时取消在途 HTTP 请求。
func (c *Client) CallTaskCtx(ctx context.Context, taskID, frozen, tail string) (string, int64, int64, error) {
	frozen = c.withRedline(frozen)
	msgs := BuildMessages(Zones{Frozen: frozen, Tail: tail})
	reply, u, err := c.chatWithTask(ctx, msgs, taskID)
	if err != nil {
		return "", 0, 0, err
	}
	return reply, u.PromptTokens, u.CompletionTokens, nil
}

// TriageCall 是给 triage.Triage 注入的 ModelCallFunc：
// frozen（分诊提示词头 + 可用工具清单）放 system 消息最前（缓存分区 A 区，
// 跨调用内容固定才能命中缓存），tail（本次用户原话）放最后一条 user
// 消息（C 区）。费用按 taskID 归属记账。非法 JSON 由 triage.ParseTriageReply 校验。
func (c *Client) TriageCall(taskID, frozen, tail string) (string, int64, int64, error) {
	return c.CallTask(taskID, frozen, tail)
}

// TriageCallZones 是带缓存分区的分诊调用：A 区放冻结前缀（分诊提示词头
// 由 BuildTriagePrompt 自带，这里只补宪法摘要 + L1 索引），C 区放用户原话。
// 费用按 c.TaskID 归属；要按任务归属请用 TriageCall。
func (c *Client) TriageCallZones(frozen, carryover string, history []Message, tail string) (string, int64, int64, error) {
	msgs := BuildMessages(Zones{Frozen: frozen, Carryover: carryover, History: history, Tail: tail})
	reply, u, err := c.chatWithTask(context.Background(), msgs, c.TaskID)
	if err != nil {
		return "", 0, 0, err
	}
	return reply, u.PromptTokens, u.CompletionTokens, nil
}

// MaxSummaryMaterialRunes 是翻新摘要素材上限（字符）：已跑步骤拼成的素材
// 超了只取尾部（最近的步骤最值得摘要）；上一段接续摘要不丢，单独留。
const MaxSummaryMaterialRunes = 20000

// prompt.Get("04_rollover") 是翻新摘要的提示词（照旧备份 summaryPromptTemplate 原话，
// 三号的 5 段结构：800–5000 字、禁寒暄/过程/表格）。
// 素材不拼进提示词、放 C 区尾巴——A 区必须内容固定才能命中缓存，
// 这是 RefineL1 的同款做法。

// SummarizeCarryover 调模型（本客户端的模型，生产上是 deepseek-flash）
// 把已跑步骤写成一份接续摘要。提示词放 A 区（冻结）、素材放 C 区。
// 素材为空、回复为空、调用失败都返回错误——调用方按降级策略处理，
// 绝不因此杀任务。费用按 taskID 归属记账。摘要硬顶 6000 字符。
func (c *Client) SummarizeCarryover(ctx context.Context, taskID, material string) (string, error) {
	if strings.TrimSpace(material) == "" {
		return "", errors.New("llm: 摘要素材为空")
	}
	if utf8.RuneCountInString(material) > MaxSummaryMaterialRunes {
		material = string([]rune(material)[utf8.RuneCountInString(material)-MaxSummaryMaterialRunes:])
	}
	msgs := BuildMessages(Zones{Frozen: prompt.WrapFrozen(c.Mode, prompt.KindTechnical, prompt.Get("04_rollover")), Tail: material})
	reply, _, err := c.chatWithTask(ctx, msgs, taskID)
	if err != nil {
		return "", err
	}
	reply = strings.TrimSpace(reply)
	reply = strings.TrimPrefix(reply, "```markdown")
	reply = strings.TrimPrefix(reply, "```")
	reply = strings.TrimSuffix(reply, "```")
	reply = strings.TrimSpace(reply)
	if reply == "" {
		return "", errors.New("llm: 摘要回复为空")
	}
	if utf8.RuneCountInString(reply) > memory.MaxSummaryRunes {
		reply = string([]rune(reply)[:memory.MaxSummaryRunes])
	}
	return reply, nil
}

// CallTaskCarryover 是带换页摘要的模型调用：frozen 放 A 区，
// carryover（接续摘要）放 A2 区，tail 放 C 区。费用按 taskID 归属记账。
// 主循环翻新后用这个调模型，摘要每轮都带上，直到任务结束。
// CallTaskPrefill 与 CallTask 相同，但末尾带 assistant 预填（走 beta）。
// prefill 为空时等价于 CallTask。
func (c *Client) CallTaskPrefill(taskID, frozen, tail, prefill string) (string, int64, int64, error) {
	return c.CallTaskPrefillCtx(context.Background(), taskID, frozen, tail, prefill)
}

// CallTaskPrefillCtx 同 CallTaskPrefill，带可取消 ctx。
func (c *Client) CallTaskPrefillCtx(ctx context.Context, taskID, frozen, tail, prefill string) (string, int64, int64, error) {
	frozen = c.withRedline(frozen)
	msgs := BuildMessages(Zones{Frozen: frozen, Tail: tail})
	reply, u, err := c.chatWithTaskPrefill(ctx, msgs, taskID, prefill)
	if err != nil {
		return "", 0, 0, err
	}
	return reply, u.PromptTokens, u.CompletionTokens, nil
}

func (c *Client) CallTaskCarryover(taskID, frozen, carryover, tail string) (string, int64, int64, error) {
	return c.CallTaskCarryoverCtx(context.Background(), taskID, frozen, carryover, tail)
}

// CallTaskCarryoverCtx 同 CallTaskCarryover，带可取消 ctx。
func (c *Client) CallTaskCarryoverCtx(ctx context.Context, taskID, frozen, carryover, tail string) (string, int64, int64, error) {
	frozen = c.withRedline(frozen)
	msgs := BuildMessages(Zones{Frozen: frozen, Carryover: carryover, Tail: tail})
	reply, u, err := c.chatWithTask(ctx, msgs, taskID)
	if err != nil {
		return "", 0, 0, err
	}
	return reply, u.PromptTokens, u.CompletionTokens, nil
}

var (
	// ErrBadArg 是参数非法：空串或含 NUL 字节（exec 传不进去）。
	// 注意：shell 元字符（; & | ` $ () 与换行）不在此列——argv 经
	// exec.Command 直接传给进程，不经过 /bin/sh，这些字符只是普通
	// 数据。2026-11-18 ping0 真机测试：规划器步骤里的正则参数
	// "(?<=src=\")[^\"]+\\.js..." 含 |() 曾被旧版白名单误杀，
	// 导致整个多步任务 plan_error。不可逆动作不由这里把关。
	ErrBadArg = errors.New("llm: 参数非法，拒绝执行")
	// ErrEmptyEntryPoint 是总账 entry_point 为空。
	ErrEmptyEntryPoint = errors.New("llm: 工具 entry_point 为空")
)

// ValidateArgs 做最小校验：空参数串拒绝（防空串拼出歧义命令）；
// 含 NUL 字节的拒绝（exec 系统调用传不进去）。
// shell 元字符不拦：见 ErrBadArg 上的说明。
func ValidateArgs(args []string) error {
	for _, a := range args {
		if a == "" {
			return fmt.Errorf("%w: 空参数", ErrBadArg)
		}
		if strings.ContainsRune(a, 0) {
			return fmt.Errorf("%w: 参数含 NUL 字节: %q", ErrBadArg, a)
		}
	}
	return nil
}

// BuildArgv 按总账 entry_point + 模型按 L3 拼出的参数拼命令。
// 参数先过白名单；entry_point 为空或工具不可用都报错，不硬凑。
func BuildArgv(reg *registry.Registry, toolID string, args []string) ([]string, error) {
	e, ok := reg.Entry(toolID)
	if !ok {
		return nil, fmt.Errorf("llm: 工具 %q 不在总账里", toolID)
	}
	if !e.Available {
		return nil, fmt.Errorf("llm: 工具 %q 不可调用 (available:false)", toolID)
	}
	// G4-20 号：与 ResolveTool 同口径——知识条目不可执行，堵住绕过
	// ResolveTool 直接调 BuildArgv 的路。
	if !e.Executable() {
		return nil, fmt.Errorf("llm: 工具 %q 不可调用：call_type %q 不可执行", toolID, e.CallType)
	}
	// G4-21 号：走生效入口（内存覆盖层优先），否则自进化修好的路径
	// 探针过了、执行仍跑旧坏路径。
	ep, ok := reg.EffectiveEntryPoint(toolID)
	if !ok {
		return nil, fmt.Errorf("llm: 工具 %q 不在总账里", toolID)
	}
	fields := strings.Fields(ep)
	if len(fields) == 0 {
		return nil, ErrEmptyEntryPoint
	}
	// 平台差异（Windows）：.sh/.py/.js 入口分流到 Git Bash/python/node，
	// Linux 绝对路径映射成 Windows 命令名；Unix 上 winenv.AdaptArgv 是恒等变换。
	argv := winenv.AdaptArgv(fields)
	// 模型常把工具名也写进 inputs（照着 L3 里的整行命令抄），
	// 首参数与命令名重复时直接去掉——argv[0] 已是工具名，
	// 再拼一遍会让它变成传给工具的第一个参数（比如 Chrome 会
	// 把 "chrome-nosandbox" 当 URL 去打开）。只去一个，且只当
	// 首参数与命令名字面相等时才去，别的参数原样保留。
	// （比较用 entry_point 原始首词，Windows 上 argv[0] 可能已被换成解释器。）
	if len(args) > 0 && args[0] == fields[0] {
		args = args[1:]
	}
	if err := ValidateArgs(args); err != nil {
		return nil, err
	}
	return append(argv, args...), nil
}

// RunToolWithArgs 是参数化调用：拼好命令交给 executor 跑。
// 只拼、不直接跑 shell：argv 按 exec 语义传，不经过 /bin/sh。
// 超时默认 30 秒内联；>30 秒 executor 按既定纪律转后台。
func RunToolWithArgs(reg *registry.Registry, ex *executor.Executor, toolID string, args []string, taskID, sessionID string) (*executor.Result, *executor.Handle, error) {
	argv, err := BuildArgv(reg, toolID, args)
	if err != nil {
		return nil, nil, err
	}
	return ex.Run(executor.RunRequest{
		TaskID: taskID, SessionID: sessionID, ToolID: toolID,
		Argv: argv, Timeout: 30 * time.Second,
	})
}

// prompt.Get("05_refine") 是每日精炼的冻结提示词（放 A 区，内容固定才能命中缓存）：
// 只输出 JSON 数组，每条一个 Wiki 词条；不写解释、不写多余文字。

// refineL1Entry 是模型回的单条词条（先按这个结构解析，再转 memory.WikiEntry）。
type refineL1Entry struct {
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Body    string `json:"body"`
}

// MaxRefineRunes 是单次精炼送进模型的 L1 文本上限（字符，先转 []rune 切），
// 防一天日志过长导致费用失控；超了只取末尾（最近的内容最值得提炼）。
const MaxRefineRunes = 12000

// RefineL1 把一天的 L1 日志文本提炼成 Wiki 条目：调一次 Chat，
// 提示词放 A 区（冻结）、L1 文本放 C 区。模型回的 JSON 数组解析后返回；
// kind/title 非法由 WriteWiki 再拦一遍，这里只做解析，不伪造条目。
// L1 文本为空时直接回空数组，不调模型。费用按 taskID 归属记账
// （调用方传 refine-YYYY-MM-DD）。
func (c *Client) RefineL1(ctx context.Context, taskID, l1Text string) ([]memory.WikiEntry, error) {
	if strings.TrimSpace(l1Text) == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(l1Text) > MaxRefineRunes {
		l1Text = string([]rune(l1Text)[utf8.RuneCountInString(l1Text)-MaxRefineRunes:])
	}
	msgs := BuildMessages(Zones{Frozen: prompt.WrapFrozen(c.Mode, prompt.KindTechnical, prompt.Get("05_refine")), Tail: l1Text})
	reply, _, err := c.chatWithTask(ctx, msgs, taskID)
	if err != nil {
		return nil, err
	}
	reply = strings.TrimSpace(reply)
	reply = strings.TrimPrefix(reply, "```json")
	reply = strings.TrimPrefix(reply, "```")
	reply = strings.TrimSuffix(reply, "```")
	reply = strings.TrimSpace(reply)
	var raw []refineL1Entry
	if err := json.Unmarshal([]byte(reply), &raw); err != nil {
		return nil, fmt.Errorf("llm: 精炼回复不是合法 JSON 数组: %w", err)
	}
	out := make([]memory.WikiEntry, 0, len(raw))
	for _, e := range raw {
		out = append(out, memory.WikiEntry{
			Kind:    memory.WikiKind(e.Kind),
			Title:   e.Title,
			Summary: e.Summary,
			Body:    e.Body,
		})
	}
	return out, nil
}

// prompt.Get("06_selfevolve") 是每日自查的冻结提示词（放 A 区，内容固定才能命中缓存）：
// 只输出一个 JSON 对象，不要任何解释、不要 markdown 代码围栏。
// 模型只点评信号，不编造信号之外的提议；阈值（同一签名 7 天内 ≥3 次）
// 与分档（哪些能自动应用）由调用方代码强制执行，不由模型决定。

// MaxReviewRunes 是单次自查送进模型的信号文本上限（字符，先转 []rune 切），
// 防信号过多导致费用失控；超了只留计数行，丢错误样本。
const MaxReviewRunes = 8000

// ReviewSelfEvolve 调一次 worker 模型做每日自查点评：提示词放 A 区（冻结）、
// 信号文本放 C 区。返回模型原文（JSON 对象，调用方解析）；费用按 taskID
// 归属记账（调用方传 selfevolve-YYYY-MM-DD）。信号文本为空时直接报错，
// 不调模型、不花钱。
func (c *Client) ReviewSelfEvolve(ctx context.Context, taskID, signalsText string) (string, error) {
	if strings.TrimSpace(signalsText) == "" {
		return "", errors.New("llm: 自查信号为空")
	}
	if utf8.RuneCountInString(signalsText) > MaxReviewRunes {
		signalsText = string([]rune(signalsText)[:MaxReviewRunes])
	}
	msgs := BuildMessages(Zones{Frozen: prompt.WrapFrozen(c.Mode, prompt.KindTechnical, prompt.Get("06_selfevolve")), Tail: signalsText})
	reply, _, err := c.chatWithTask(ctx, msgs, taskID)
	if err != nil {
		return "", err
	}
	return reply, nil
}

// truncateRunes 按字符截断到 n 个字（先转 []rune，防中文乱码）。
func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// ---------- prompt 留痕（P0，2026-12-07） ----------
//
// 摸排结论：llm.go 686 行里 WriteFile 出现 0 次——实际发给模型的 messages
// 发走即丢。结果是「这次改的 prompt 有没有用」「上一版喂了什么」全部无法
// 归因，所有效果实验都建在一把没校过的尺子上。
//
// 这里把请求体原样落盘（gzip，0600）：
//
//	<DataDir>/prompts/<taskID>/<unixnano>-<request-hash>.json.gz
//
// 文件名前缀是纳秒时间戳（同任务内按名字排序 = 调用顺序），后缀哈希覆盖
// model + messages + temperature：同一 hash = 喂进去的内容逐字节相同，
// 跨任务/跨版本可直接比对。留痕失败只记日志，绝不影响调用。
//
// 开关与上限：PROMPT_DUMP=0 关闭（默认开）；每任务最多 60 份、整个
// prompts 目录最多 300 个任务，超了从最旧的开始删。实测一份请求 gzip 后
// 约 5-8 KB，按每天 600 次调用算约 4 MB/天。
const (
	promptDumpMaxPerTask = 60
	promptDumpMaxTasks   = 300
)

// promptDumpBody 是一份留痕的完整内容（messages 就是发出去的那一份）。
type promptDumpBody struct {
	TS          string  `json:"ts"`
	TaskID      string  `json:"task_id"`
	SessionID   string  `json:"session_id,omitempty"`
	Model       string  `json:"model"`
	URL         string  `json:"url"`
	Temperature float64 `json:"temperature"`
	MsgCount    int     `json:"msg_count"`
	// Redacted 是落盘前掩码掉的凭证处数（0 = 原文）；Raw 表示本次没掩码。
	Redacted int       `json:"redacted,omitempty"`
	Raw      bool      `json:"raw,omitempty"`
	Messages []Message `json:"messages"`
}

// dumpPrompt 把一次请求的完整 messages 落盘。只由 chat 在组好请求体后调用。
func (c *Client) dumpPrompt(msgs []Message, taskID, url string) {
	if os.Getenv("PROMPT_DUMP") == "0" {
		return
	}
	root := strings.TrimSpace(c.DataDir)
	if root == "" {
		root = "./data"
	}
	promptsDir := filepath.Join(root, "prompts")
	dir := filepath.Join(promptsDir, safeTaskID(taskID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Printf("llm: prompt 留痕建目录失败 task=%s: %v", taskID, err)
		return
	}
	// 请求指纹：与真正发出去的 body 同源（model + messages + temperature）。
	canon, err := json.Marshal(chatRequest{Model: c.Model, Messages: msgs, Temperature: c.Temperature})
	if err != nil {
		log.Printf("llm: prompt 留痕组指纹失败 task=%s: %v", taskID, err)
		return
	}
	sum := sha256.Sum256(canon)
	// 落盘侧掩码（2026-12-07 追加）：MODE=unrestricted 下 ScrubOutbound 整体
	// 放行（用户 11-24 决定：密钥必须保持可用，只拦最终报告），而留痕在
	// 发请求前落盘、绕过所有出站口。因此这里单独过一遍 sanitize.Sanitize：
	// 它是不受 unrestricted 影响的纯掩码函数，只作用于这份副本，绝不改
	// 即将发出的 msgs。要逐字节原文时设 PROMPT_DUMP_RAW=1（短时打开）。
	outMsgs := msgs
	redacted := 0
	raw := os.Getenv("PROMPT_DUMP_RAW") == "1"
	if !raw {
		outMsgs = make([]Message, len(msgs))
		copy(outMsgs, msgs)
		for i := range outMsgs {
			clean, n := sanitize.SanitizeCount(outMsgs[i].Content)
			if n > 0 {
				outMsgs[i].Content = clean
				redacted += n
			}
		}
	}
	payload, err := json.Marshal(promptDumpBody{
		TS:          time.Now().UTC().Format(time.RFC3339Nano),
		TaskID:      taskID,
		SessionID:   c.SessionID,
		Model:       c.Model,
		URL:         url,
		Temperature: c.Temperature,
		MsgCount:    len(msgs),
		Redacted:    redacted,
		Raw:         raw,
		Messages:    outMsgs,
	})
	if err != nil {
		log.Printf("llm: prompt 留痕序列化失败 task=%s: %v", taskID, err)
		return
	}
	name := fmt.Sprintf("%d-%s.json.gz", nextPromptStamp(), hex.EncodeToString(sum[:8]))
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		log.Printf("llm: prompt 留痕写失败 task=%s: %v", taskID, err)
		return
	}
	zw := gzip.NewWriter(f)
	_, werr := zw.Write(payload)
	zerr := zw.Close()
	ferr := f.Close()
	if werr != nil || zerr != nil || ferr != nil {
		_ = os.Remove(path) // 半截文件比没有更坏：删掉，只记日志。
		log.Printf("llm: prompt 留痕写失败 task=%s: write=%v gzip=%v close=%v", taskID, werr, zerr, ferr)
		return
	}
	prunePromptFiles(dir, promptDumpMaxPerTask)
	prunePromptTasks(promptsDir, promptDumpMaxTasks)
}

// promptStamp 是上一次 prompt 留痕文件名用的时间戳（UnixNano）。
var promptStamp atomic.Int64

// nextPromptStamp 返回严格递增的纳秒时间戳：Windows 时钟粒度较粗，
// 连续两次留痕可能拿到同一个 UnixNano，O_EXCL 会撞名丢文件；这里保证
// 每次至少 +1，文件名保持「时间戳-哈希」格式不变。
func nextPromptStamp() int64 {
	for {
		now := time.Now().UnixNano()
		prev := promptStamp.Load()
		if now <= prev {
			now = prev + 1
		}
		if promptStamp.CompareAndSwap(prev, now) {
			return now
		}
	}
}

// safeTaskID 把 taskID 变成安全的单层目录名（模型/用户给的字符串不可信）。
func safeTaskID(taskID string) string {
	var b strings.Builder
	for _, r := range taskID {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
		if b.Len() >= 80 {
			break
		}
	}
	out := b.String()
	if strings.Trim(out, "._") == "" {
		return "unknown"
	}
	return out
}

// prunePromptFiles 只留目录里名字最新的 max 份（时间戳前缀，字典序即时间序）。
func prunePromptFiles(dir string, max int) {
	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) <= max {
		return
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
	for _, e := range ents[:len(ents)-max] {
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
}

// prunePromptTasks 只留最新 max 个任务目录（按 mtime），防止主目录无限长。
func prunePromptTasks(root string, max int) {
	ents, err := os.ReadDir(root)
	if err != nil || len(ents) <= max {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	items := make([]item, 0, len(ents))
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{name: e.Name(), mod: info.ModTime()})
	}
	if len(items) <= max {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.Before(items[j].mod) })
	for _, it := range items[:len(items)-max] {
		_ = os.RemoveAll(filepath.Join(root, it.name))
	}
}
