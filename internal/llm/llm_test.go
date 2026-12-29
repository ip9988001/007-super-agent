package llm

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"007-super-agent/internal/ledger"
	"007-super-agent/internal/registry"
	"007-super-agent/internal/triage"
)

// stubServer 是本地桩 API：按 handler 给定的 usage 与 content 回包，
// 从不真调外部 API。tests 里不放任何真实密钥，只用 "test-key" 桩值。
func stubServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected Authorization header")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

func chatOKBody(content string, hit, miss, out int64) string {
	return fmt.Sprintf(`{"choices":[{"message":{"content":%s}}],"usage":{"prompt_tokens":%d,"prompt_cache_hit_tokens":%d,"prompt_cache_miss_tokens":%d,"completion_tokens":%d}}`,
		mustJSON(content), hit+miss, hit, miss, out)
}

func mustJSON(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// TestZoneOrder：请求体按 A → A2 → B → C 拼，冻结前缀最前，
// 历史只追加不改写，尾部最后。顺序错了缓存前缀就断了。
func TestZoneOrder(t *testing.T) {
	msgs := BuildMessages(Zones{
		Frozen:    "A-宪法摘要+L1",
		Carryover: "A2-换页摘要",
		History: []Message{
			{Role: "user", Content: "B-旧问"},
			{Role: "assistant", Content: "B-旧答"},
		},
		Tail: "C-本次原话",
	})
	want := []string{"A-宪法摘要+L1", "换页摘要（上轮会话压缩，300K 换页链）：\nA2-换页摘要", "B-旧问", "B-旧答", "C-本次原话"}
	if len(msgs) != len(want) {
		t.Fatalf("got %d messages, want %d: %+v", len(msgs), len(want), msgs)
	}
	for i, w := range want {
		if msgs[i].Content != w {
			t.Errorf("msgs[%d] = %q, want %q", i, msgs[i].Content, w)
		}
	}
	if msgs[0].Role != "system" || msgs[len(msgs)-1].Role != "user" {
		t.Errorf("roles wrong: first=%s last=%s", msgs[0].Role, msgs[len(msgs)-1].Role)
	}
	// 空区不占位：只有 Tail 时只剩一条 user 消息。
	only := BuildMessages(Zones{Tail: "hi"})
	if len(only) != 1 || only[0].Role != "user" {
		t.Errorf("tail-only = %+v, want 1 user message", only)
	}
}

// TestCostMilli：缓存命中 1/50 价。100 万命中 token = 20 毫分（¥0.02），
// 100 万未命中 = 1000 毫分（¥1），100 万输出 = 4000 毫分（¥4）；高峰 2 倍。
func TestCostMilli(t *testing.T) {
	if got := CostMilli(1000000, 0, 0, false); got != 20 {
		t.Errorf("hit 1M = %d milli, want 20", got)
	}
	if got := CostMilli(0, 1000000, 0, false); got != 1000 {
		t.Errorf("miss 1M = %d milli, want 1000", got)
	}
	if got := CostMilli(0, 0, 1000000, false); got != 4000 {
		t.Errorf("out 1M = %d milli, want 4000", got)
	}
	if got := CostMilli(1000000, 0, 0, true); got != 40 {
		t.Errorf("hit 1M peak = %d milli, want 40", got)
	}
	// 混合：50 万命中 + 50 万未命中 + 10 万输出 = 10+500+400 = 910 毫分。
	if got := CostMilli(500000, 500000, 100000, false); got != 910 {
		t.Errorf("mixed = %d milli, want 910", got)
	}
}

// TestChatRecordsExpense：桩服务器回 usage（含命中/未命中），
// Chat 成功且费用按官方价如实记进 expense_ledger（毫分整数）。
func TestChatRecordsExpense(t *testing.T) {
	srv := stubServer(t, http.StatusOK, chatOKBody("hello", 800000, 200000, 50000))
	defer srv.Close()
	db := t.TempDir() + "/ledger.db"
	led, err := ledger.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close(led)
	c := New("deepseek-flash", "test-key")
	c.BaseURL = srv.URL
	c.Ledger = led
	c.SessionID = "s1"
	c.TaskID = "t1"
	reply, u, err := c.Chat(t.Context(), []Message{{Role: "user", Content: "hi"}})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if reply != "hello" {
		t.Errorf("reply = %q, want hello", reply)
	}
	if u.CacheHitTokens != 800000 || u.CacheMissTokens != 200000 || u.CompletionTokens != 50000 {
		t.Errorf("usage = %+v", u)
	}
	// 费用：800000*20 + 200000*1000 + 50000*4000 = 16+200+200 百万毫分
	// = 416,000,000 / 1,000,000 = 416 毫分。
	sum, err := led.SummarizeExpense("s1")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Calls != 1 || sum.CostCNYMilli != 416 {
		t.Errorf("expense summary = %+v, want calls=1 cost=416", sum)
	}
	if sum.CacheHitTokens != 800000 || sum.CacheMissTokens != 200000 {
		t.Errorf("expense tokens = %+v", sum)
	}
}

// TestChatBadResponse：非法 JSON 回复报错，不伪造回答；
// 非 200 也报错，且错误里不含密钥。
func TestChatBadResponse(t *testing.T) {
	srv := stubServer(t, http.StatusOK, `this is not json`)
	defer srv.Close()
	c := New("deepseek-flash", "test-key")
	c.BaseURL = srv.URL
	if _, _, err := c.Chat(t.Context(), []Message{{Role: "user", Content: "hi"}}); err == nil {
		t.Error("non-JSON response should error")
	}
	srv2 := stubServer(t, http.StatusUnauthorized, `{"error":"bad key"}`)
	defer srv2.Close()
	c.BaseURL = srv2.URL
	_, _, err := c.Chat(t.Context(), []Message{{Role: "user", Content: "hi"}})
	if err == nil {
		t.Error("401 should error")
	}
	if err != nil && strings.Contains(err.Error(), "test-key") {
		t.Error("error must not contain API key")
	}
	// 无密钥时直接报错，不发请求。
	c2 := New("deepseek-flash", "")
	if _, _, err := c2.Chat(t.Context(), []Message{{Role: "user", Content: "hi"}}); err == nil {
		t.Error("empty API key should error")
	}
}

// TestTriageBadJSON：模型回了非法 JSON，分诊解析必须报错，
// 不猜 route、不编 tool_id。
func TestTriageBadJSON(t *testing.T) {
	srv := stubServer(t, http.StatusOK, chatOKBody("我不是 JSON", 0, 100, 10))
	defer srv.Close()
	c := New("deepseek-flash", "test-key")
	c.BaseURL = srv.URL
	reply, _, _, err := c.TriageCall("t1", "你是分诊器。", "用户原话：你好")
	if err != nil {
		t.Fatalf("TriageCall: %v", err)
	}
	reg := loadTestRegistry(t)
	if _, err := triage.ParseTriageReply(reply, reg); err == nil {
		t.Error("ParseTriageReply should reject non-JSON")
	}
	// 未知 tool_id 也报错。
	if _, err := triage.ParseTriageReply(`{"route":"TOOL","tool_id":"cap-does-not-exist","reason":"x"}`, reg); err == nil {
		t.Error("ParseTriageReply should reject unknown tool_id")
	}
}

// loadTestRegistry 用第 1 步的真实总账（只读），供分诊校验用。
func loadTestRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg, err := registry.Load("/home/hatch/workspace/super-agent-007/step1")
	if err != nil {
		// 测试机上第 1 步输出在部署目录的数据区。
		reg, err = registry.Load("/root/super-agent-007/data")
	}
	if err != nil {
		t.Skipf("no step1 registry available: %v", err)
	}
	return reg
}

// TestValidateArgs：只拦空串与 NUL 字节；shell 元字符是普通数据
// （argv 不经过 /bin/sh），正则、URL 带 &、管道等一律放行（B-04）。
func TestValidateArgs(t *testing.T) {
	bad := []string{"", "a\x00b"}
	for _, a := range bad {
		if err := ValidateArgs([]string{a}); err == nil {
			t.Errorf("ValidateArgs(%q) should reject", a)
		}
	}
	// 曾经被误杀的合法参数：正则里的 |()、URL 里的 &、分号等。
	ok := []string{
		`(?<=src=")[^"]+\.js[^"]*|(?<=href=")[^"]+\.css[^"]*`,
		"https://example.com/?a=1&b=2",
		"a;b", "a|b", "a`b`", "a$b", "a(b)", "a\nb", "a\rb",
		"--limit", "10", "plain-text_1.txt",
	}
	if err := ValidateArgs(ok); err != nil {
		t.Errorf("ValidateArgs legit args should pass: %v", err)
	}
	if err := ValidateArgs(nil); err != nil {
		t.Errorf("ValidateArgs nil: %v", err)
	}
}

// TestBuildArgv：entry_point + 参数拼命令；非法参数不拼、不执行；
// 不可用工具与不存在的工具都报错。
func TestBuildArgv(t *testing.T) {
	reg := loadTestRegistry(t)
	argv, err := BuildArgv(reg, "cap-code-semgrep", []string{"--limit", "5"})
	if err != nil {
		t.Fatalf("BuildArgv: %v", err)
	}
	if len(argv) < 1 || argv[len(argv)-2] != "--limit" || argv[len(argv)-1] != "5" {
		t.Errorf("argv = %v", argv)
	}
	if _, err := BuildArgv(reg, "cap-code-semgrep", []string{"a\x00b"}); err == nil {
		t.Error("NUL arg should be rejected before exec")
	}
	// shell 元字符是普通数据（argv 不经过 /bin/sh），应放行（B-04）。
	if _, err := BuildArgv(reg, "cap-code-semgrep", []string{"a;b", `x|y(z)`}); err != nil {
		t.Errorf("shell meta args should pass: %v", err)
	}
	// 模型照着 L3 整行命令抄、把工具名也写进 inputs 时，首参数与
	// 命令名重复的去掉一个（第 5 轮：chrome-nosandbox 被当 URL 打开）。
	argv, err = BuildArgv(reg, "cap-code-semgrep", []string{"semgrep", "--limit", "5"})
	if err != nil {
		t.Fatalf("BuildArgv dup: %v", err)
	}
	count := 0
	for _, a := range argv {
		if a == "semgrep" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("argv = %v, want exactly one 'semgrep'", argv)
	}
	if len(argv) < 1 || argv[len(argv)-2] != "--limit" || argv[len(argv)-1] != "5" {
		t.Errorf("argv after dedup = %v", argv)
	}
	if _, err := BuildArgv(reg, "cap-memory-playbooks", nil); err == nil {
		t.Error("available:false tool should be rejected")
	}
	if _, err := BuildArgv(reg, "cap-does-not-exist", nil); err == nil {
		t.Error("unknown tool should be rejected")
	}
}

// TestCostMilliForModel：deepseek-reasoner 是已退役旧别名，
// 按官方定价页重定向到 V4.1 Flash、按 Flash 价计费；V4 Pro 另有价表。
func TestCostMilliForModel(t *testing.T) {
	// reasoner 与 flash 同价：100 万命中 = 20 毫分。
	if got := CostMilliForModel("deepseek-reasoner", 1000000, 0, 0, false); got != 20 {
		t.Errorf("reasoner hit 1M = %d milli, want 20 (flash price)", got)
	}
	if got := CostMilliForModel("deepseek-chat", 0, 1000000, 0, false); got != 1000 {
		t.Errorf("chat miss 1M = %d milli, want 1000 (flash price)", got)
	}
	// V4 Pro：100 万命中 = 147 毫分，未命中 = 4402，输出 = 13207。
	if got := CostMilliForModel("deepseek-v4-pro", 1000000, 0, 0, false); got != 147 {
		t.Errorf("pro hit 1M = %d milli, want 147", got)
	}
	if got := CostMilliForModel("deepseek-v4-pro", 0, 1000000, 0, false); got != 4402 {
		t.Errorf("pro miss 1M = %d milli, want 4402", got)
	}
	if got := CostMilliForModel("deepseek-v4-pro", 0, 0, 1000000, false); got != 13207 {
		t.Errorf("pro out 1M = %d milli, want 13207", got)
	}
	if got := CostMilliForModel("deepseek-v4-pro", 1000000, 0, 0, true); got != 294 {
		t.Errorf("pro hit 1M peak = %d milli, want 294", got)
	}
}

// TestTriageCallZonesAndTask：TriageCall 把 frozen 放第一条 system 消息
// （缓存分区 A 区）、tail 放最后一条 user 消息（C 区）；费用行按传入
// 的 taskID 归属，不按 c.TaskID。
func TestTriageCallZonesAndTask(t *testing.T) {
	var gotMsgs []Message
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotMsgs = req.Messages
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(chatOKBody(`{"route":"DIRECT","tool_id":"","reason":"x"}`, 100, 10, 5)))
	}))
	defer srv.Close()
	db := t.TempDir() + "/ledger.db"
	led, err := ledger.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close(led)
	c := New("deepseek-flash", "test-key")
	c.BaseURL = srv.URL
	c.Ledger = led
	c.SessionID = "s1"
	c.TaskID = "stale-task-id" // 故意放一个旧值：费用行不许用它
	if _, _, _, err := c.TriageCall("t-real", "FROZEN-HEAD", "用户原话：你好"); err != nil {
		t.Fatalf("TriageCall: %v", err)
	}
	if len(gotMsgs) != 2 || gotMsgs[0].Role != "system" || gotMsgs[0].Content != "FROZEN-HEAD" ||
		gotMsgs[1].Role != "user" || gotMsgs[1].Content != "用户原话：你好" {
		t.Fatalf("messages = %+v, want [system FROZEN-HEAD, user tail]", gotMsgs)
	}
	sum, err := led.SummarizeExpense("s1")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Calls != 1 {
		t.Fatalf("expense calls = %d, want 1", sum.Calls)
	}
	// 费用行 task_id 必须是 t-real，不是 stale-task-id。
	rows := queryExpenseTaskIDs(t, db)
	if len(rows) != 1 || rows[0] != "t-real" {
		t.Errorf("expense task_ids = %v, want [t-real]", rows)
	}
}

// TestSummarizeCarryover：提示词放 A 区（冻结）、素材放 C 区；
// 空素材不调模型、空回复算错、摘要硬顶 6000 字。
func TestSummarizeCarryover(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("PROMPT_KEY 未设置，跳过依赖内置提示词的断言")
	}
	var gotMsgs []Message
	var gotModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []Message `json:"messages"`
			Model    string    `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotMsgs = req.Messages
		gotModel = req.Model
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(chatOKBody("①目标：查 X\n②做到第 3 步", 100, 10, 5)))
	}))
	defer srv.Close()
	db := t.TempDir() + "/ledger.db"
	led, err := ledger.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close(led)
	c := New("deepseek-flash", "test-key")
	c.BaseURL = srv.URL
	c.Ledger = led
	c.SessionID = "s1"
	// 空素材：不调模型，直接报错。
	if _, err := c.SummarizeCarryover(context.Background(), "t-sum", "  "); err == nil {
		t.Fatalf("空素材应报错")
	}
	sum, err := c.SummarizeCarryover(context.Background(), "t-sum", "第 1 步查 X，第 2 步查 Y，第 3 步查 Z")
	if err != nil {
		t.Fatalf("SummarizeCarryover: %v", err)
	}
	if sum != "①目标：查 X\n②做到第 3 步" {
		t.Fatalf("摘要 = %q", sum)
	}
	if gotModel != "deepseek-flash" {
		t.Fatalf("摘要模型 = %q，翻新只能用 deepseek-flash", gotModel)
	}
	if len(gotMsgs) != 2 || gotMsgs[0].Role != "system" || !strings.Contains(gotMsgs[0].Content, "你是会话压缩器") ||
		gotMsgs[1].Role != "user" || !strings.Contains(gotMsgs[1].Content, "查 X") {
		t.Fatalf("messages = %+v，提示词应在 A 区、素材应在 C 区", gotMsgs)
	}
	// 费用按任务归属记账。
	rows := queryExpenseTaskIDs(t, db)
	if len(rows) != 1 || rows[0] != "t-sum" {
		t.Errorf("expense task_ids = %v, want [t-sum]", rows)
	}
}

// TestSummarizeCarryoverLive：真接口活测——提示词 + 模型 + 解析全链路通。
// 只在 LIVE_LLM_TEST=1 时跑（烧一点真钱），平时跳过。
func TestSummarizeCarryoverLive(t *testing.T) {
	if os.Getenv("LIVE_LLM_TEST") != "1" {
		t.Skip("LIVE_LLM_TEST != 1，跳过真接口活测")
	}
	key, ok := ResolveAPIKey()
	if !ok {
		t.Skip("找不到 DEEPSEEK_API_KEY，跳过真接口活测")
	}
	c := New("deepseek-flash", key)
	material := "当前目标：核对三张卡的价格。第 1 步读了价目表，10GB 年卡 ¥218；第 2 步读了成本表，10GB 成本 ¥190；第 3 步还没跑。"
	sum, err := c.SummarizeCarryover(context.Background(), "t-sum-live", material)
	if err != nil {
		t.Fatalf("真接口摘要失败: %v", err)
	}
	if strings.TrimSpace(sum) == "" {
		t.Fatalf("真接口摘要为空")
	}
	if !strings.Contains(sum, "218") && !strings.Contains(sum, "10GB") {
		t.Fatalf("真接口摘要丢了关键数字：%q", sum)
	}
	t.Logf("真接口摘要 %d 字：%.100s", len([]rune(sum)), sum)
}

// TestCallTaskCarryover：carryover 放 A2 区（system，第二条），
// 费用按传入的 taskID 记账。
func TestCallTaskCarryover(t *testing.T) {
	var gotMsgs []Message
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotMsgs = req.Messages
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(chatOKBody(`{"action":"answer","text":"好了"}`, 100, 10, 5)))
	}))
	defer srv.Close()
	db := t.TempDir() + "/ledger.db"
	led, err := ledger.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close(led)
	c := New("deepseek-flash", "test-key")
	c.BaseURL = srv.URL
	c.Ledger = led
	c.SessionID = "s1"
	c.TaskID = "stale-task-id" // 故意放一个旧值：费用行不许用它
	reply, _, _, err := c.CallTaskCarryover("t-real", "FROZEN-HEAD", "接续摘要正文", "尾巴")
	if err != nil {
		t.Fatalf("CallTaskCarryover: %v", err)
	}
	if !strings.Contains(reply, "好了") {
		t.Fatalf("reply = %q", reply)
	}
	if len(gotMsgs) != 3 || gotMsgs[0].Role != "system" || gotMsgs[0].Content != "FROZEN-HEAD" ||
		gotMsgs[1].Role != "system" || !strings.HasPrefix(gotMsgs[1].Content, "换页摘要（上轮会话压缩，300K 换页链）：\n接续摘要正文") ||
		gotMsgs[2].Role != "user" || gotMsgs[2].Content != "尾巴" {
		t.Fatalf("messages = %+v, want [system frozen, system A2, user tail]", gotMsgs)
	}
	rows := queryExpenseTaskIDs(t, db)
	if len(rows) != 1 || rows[0] != "t-real" {
		t.Errorf("expense task_ids = %v, want [t-real]", rows)
	}
}

// queryExpenseTaskIDs 读 expense_ledger 全部 task_id（账本包没有读方法）。
func queryExpenseTaskIDs(t *testing.T, dbPath string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT task_id FROM expense_ledger ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

// TestResolveAPIKey：环境变量优先找到密钥；值只返回，不写日志。
func TestResolveAPIKey(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "test-key")
	if k, ok := ResolveAPIKey(); !ok || k != "test-key" {
		t.Errorf("ResolveAPIKey = (%q, %v), want (test-key, true)", k, ok)
	}
}

// 第 20 步：ReviewSelfEvolve 调一次 worker 模型做自查点评，
// 费用按 selfevolve-<日期> 任务号记账；信号为空时不调模型。
func TestReviewSelfEvolve(t *testing.T) {
	want := `{"lessons":["探针失败要先看路径"],"proposals":[]}`
	srv := stubServer(t, http.StatusOK, chatOKBody(want, 1000, 500, 200))
	defer srv.Close()
	db := t.TempDir() + "/ledger.db"
	led, err := ledger.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close(led)
	c := New("deepseek-flash", "test-key")
	c.BaseURL = srv.URL
	c.Ledger = led
	c.SessionID = "s1"

	reply, err := c.ReviewSelfEvolve(t.Context(), "selfevolve-2026-11-19", "exec_fail:cap-code-run-audit: 3\n")
	if err != nil {
		t.Fatalf("ReviewSelfEvolve: %v", err)
	}
	if reply != want {
		t.Errorf("reply = %q, want %q", reply, want)
	}
	// 费用行按 selfevolve-<日期> 归属：1000 命中 + 500 未命中 + 200 输出
	// = (1000*20 + 500*1000 + 200*4000) / 1e6 = 1.32 → 四舍五入 1 毫分。
	rows, err := led.ListExpenseByTask("selfevolve-2026-11-19", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].CostCNYMilli != 1 || rows[0].Model != "deepseek-flash" {
		t.Errorf("expense rows = %+v, want 1 row cost=1 model=deepseek-flash", rows)
	}

	// 信号为空：不调模型，直接报错。
	if _, err := c.ReviewSelfEvolve(t.Context(), "selfevolve-2026-11-19", "  "); err == nil {
		t.Error("ReviewSelfEvolve empty signals: want error, got nil")
	}
}

// G4-20 号：BuildArgv 直接拒绝知识条目（堵住绕过 ResolveTool 的路）。
func TestBuildArgvRejectsKnowledgeTools(t *testing.T) {
	reg := loadTestRegistry(t)
	for _, id := range []string{"cap-memory-recall-memory", "cap-seo-design-md", "cap-seo-llms-txt"} {
		if _, err := BuildArgv(reg, id, nil); err == nil {
			t.Errorf("BuildArgv(%s) 应拒绝知识条目，实际放行", id)
		}
	}
}

// G4-21 号：自进化修好的入口要进 BuildArgv——ApplyEntryPointFix 后，
// BuildArgv 拼出的 argv[0] 是新入口，不是原始坏入口。
func TestBuildArgvUsesEffectiveEntryPoint(t *testing.T) {
	reg := loadTestRegistry(t)
	tool := "cap-design-hyperframes" // cli、available，原始入口是 npx hyperframes
	orig, ok := reg.Entry(tool)
	if !ok {
		t.Fatalf("Entry(%s) missing", tool)
	}
	if orig.EntryPoint == "git" {
		t.Skip("原始入口已是 git，无法区分覆盖层")
	}
	argv, err := BuildArgv(reg, tool, []string{"--limit", "5"})
	if err != nil {
		t.Fatalf("BuildArgv before fix: %v", err)
	}
	if len(argv) == 0 || argv[0] != "npx" {
		t.Fatalf("修前 argv = %v, want argv[0] == npx （原始入口）", argv)
	}
	if err := reg.ApplyEntryPointFix(tool, "git"); err != nil {
		t.Fatalf("ApplyEntryPointFix: %v", err)
	}
	ep, ok := reg.EffectiveEntryPoint(tool)
	if !ok || ep != "git" {
		t.Fatalf("EffectiveEntryPoint = %q, %v, want git, true", ep, ok)
	}
	argv, err = BuildArgv(reg, tool, []string{"--limit", "5"})
	if err != nil {
		t.Fatalf("BuildArgv after fix: %v", err)
	}
	if len(argv) == 0 || argv[0] != "git" {
		t.Fatalf("argv = %v, want argv[0] == git （原始入口 %q 不应再出现）", argv, orig.EntryPoint)
	}
}
