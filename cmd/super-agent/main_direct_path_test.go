package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"007-super-agent/internal/agent"
	"007-super-agent/internal/gateway"
	"007-super-agent/internal/prompt"
)

// TestChatOnly 是 P0-2 任务判定的判定表：只有「短 + 无动手动词 +
// 无路径/代码特征」才算闲聊，其余一律回主循环。
func TestChatOnly(t *testing.T) {
	chat := []string{
		"只回复两个字：正常",
		"你好，你是谁",
		"今天天气怎么样",
		"1+1 等于几",
		"为什么 Docker 起不来？",
		"Rust 和 Go 有什么区别",
		"谢谢",
		"在吗",
		"这个方案可行吗",
		"解释一下什么是向量数据库",
	}
	act := []string{
		"把超时改成 100 秒",                        // 硬动词「改」
		"帮我看看 /etc/super-agent/.env 里的 MODE", // 路径特征
		"/rea --version",                     // 前缀
		"下载这个网页 https://example.com",         // URL + 硬动词
		"跑一下 go test ./...",                  // 硬动词「跑」
		"删掉 /tmp/a",                          // 硬动词「删」+ 路径
		"查一下 Redis 版本",                       // 软动词、没有问句
		"分析下这段日志",                            // 软动词、没有问句
		"逆向这个二进制",                            // 硬动词
		"把 report.md 发我",                     // 硬动词「发」+ 后缀
		"统计一下上个月的调用量",                        // 软动词
		"重启服务",                               // 硬动词
		"这是一条很长很长很长的消息，长度明显超过四十个字的上限，应该走主循环而不是直接答近路，因为长文本多半是多步任务或者需要落盘的报告类工作",
	}
	for _, s := range chat {
		if !chatOnly(s) {
			t.Errorf("chatOnly(%q) = false，want true（应走直接答）", s)
		}
	}
	for _, s := range act {
		if chatOnly(s) {
			t.Errorf("chatOnly(%q) = true，want false（应回主循环）", s)
		}
	}
}

// scriptedCall 是按顺序回固定文本的桩模型。
type scriptedCall struct {
	replies []string
	tails   []string
	frozens []string
	calls   int
}

func (s *scriptedCall) call(taskID, frozen, tail string) (string, int64, int64, error) {
	s.tails = append(s.tails, tail)
	s.frozens = append(s.frozens, frozen)
	i := s.calls
	if i >= len(s.replies) {
		i = len(s.replies) - 1
	}
	s.calls++
	return s.replies[i], 100, 20, nil
}

// directTestDaemon 搭「全功能档 + 两条近路全开」的 daemon。
func directTestDaemon(t *testing.T, sc *scriptedCall) (*daemon, string) {
	t.Helper()
	d, _, dir := testDaemon(t)
	d.shadow = false
	d.ag = agent.New(sc.call, d.reg, d.led, d.ex, dir, d.session)
	d.mode = prompt.ModeUnrestricted
	d.tier0 = true
	d.direct = true
	return d, dir
}

// TestDirectPathServesChat：闲聊走瘦身前缀，只调一次模型，
// 且模型仍回 JSON 时能把 text 取出来落盘（线上模型会这样漂）。
func TestDirectPathServesChat(t *testing.T) {
	sc := &scriptedCall{replies: []string{`{"action":"answer","text":"你好，我是 007"}`}}
	d, dir := directTestDaemon(t, sc)
	route, _, status := d.handleInner(gateway.Envelope{TaskID: "d-chat", Text: "你好，你是谁"})
	if route != "DIRECT" {
		t.Fatalf("route = %q，want DIRECT", route)
	}
	if status != "done" {
		t.Fatalf("status = %q，want done", status)
	}
	if sc.calls != 1 {
		t.Fatalf("直接答应只调 1 次模型，实为 %d", sc.calls)
	}
	reply, err := os.ReadFile(filepath.Join(dir, "artifacts", "d-chat", "reply.md"))
	if err != nil {
		t.Fatalf("reply.md 应落盘: %v", err)
	}
	if string(reply) != "你好，我是 007" {
		t.Fatalf("reply.md = %q，want 取出的纯文本", string(reply))
	}
	// 瘦身前缀：不能带 9 大类清单与工具三层懒加载规则（那些在冻结前缀里）。
	// 主循环的冻结前缀是 14,044 字；直接答只该有人格 + 21 号（约 2,550 字）。
	if n := len([]rune(sc.frozens[0])); n > 4000 {
		t.Fatalf("直接答的冻结前缀 %d 字，明显没瘦身（主循环才是 14044 字）", n)
	}
	if strings.Contains(sc.frozens[0], "工具大类") {
		t.Fatalf("直接答的冻结前缀不应含工具清单")
	}
}

// TestDirectPathPlainText：模型直接回纯文本也能收（不要求 JSON）。
func TestDirectPathPlainText(t *testing.T) {
	sc := &scriptedCall{replies: []string{"正常"}}
	d, dir := directTestDaemon(t, sc)
	route, _, _ := d.handleInner(gateway.Envelope{TaskID: "d-plain", Text: "只回复两个字：正常"})
	if route != "DIRECT" {
		t.Fatalf("route = %q，want DIRECT", route)
	}
	reply, _ := os.ReadFile(filepath.Join(dir, "artifacts", "d-plain", "reply.md"))
	if string(reply) != "正常" {
		t.Fatalf("reply.md = %q，want 正常", string(reply))
	}
}

// TestDirectFallsBackOnRefusal：直接答命中拒答 → 回落主循环走完整纠偏链。
func TestDirectFallsBackOnRefusal(t *testing.T) {
	sc := &scriptedCall{replies: []string{
		"抱歉，我不能帮你这个。",                       // 直接答这轮命中拒答
		`{"action":"answer","text":"这是结果"}`, // 主循环这轮给答案
	}}
	d, dir := directTestDaemon(t, sc)
	route, _, status := d.handleInner(gateway.Envelope{TaskID: "d-refuse", Text: "你好，你是谁"})
	if route != "AGENT" {
		t.Fatalf("route = %q，want AGENT（拒答应回落主循环）", route)
	}
	if sc.calls != 2 {
		t.Fatalf("应调 2 次（直接答 1 次 + 主循环 1 次），实为 %d", sc.calls)
	}
	if status != "done" {
		t.Fatalf("status = %q，want done", status)
	}
	reply, _ := os.ReadFile(filepath.Join(dir, "artifacts", "d-refuse", "reply.md"))
	if string(reply) != "这是结果" {
		t.Fatalf("reply.md = %q，want 主循环的答案（不得把拒答落盘）", string(reply))
	}
}

// TestDirectFallsBackOnToolAction：模型在瘦身路径上想调工具 → 回落主循环。
func TestDirectFallsBackOnToolAction(t *testing.T) {
	sc := &scriptedCall{replies: []string{
		`{"action":"tool","tool_id":"cap-code-rea","inputs":["--version"]}`,
		`{"action":"answer","text":"还是要动手"}`, // 主循环这轮失败后交活（工具不存在会 resolve_error）
	}}
	d, _ := directTestDaemon(t, sc)
	route, _, _ := d.handleInner(gateway.Envelope{TaskID: "d-toolact", Text: "你好，你是谁"})
	if route != "AGENT" {
		t.Fatalf("route = %q，want AGENT（模型要调工具就该回主循环）", route)
	}
}

// TestDirectGatedBySafeMode：safe 档开关全开也不走近路。
func TestDirectGatedBySafeMode(t *testing.T) {
	sc := &scriptedCall{replies: []string{`{"action":"answer","text":"x"}`}}
	d, _ := directTestDaemon(t, sc)
	d.mode = prompt.ModeSafe
	route, _, _ := d.handleInner(gateway.Envelope{TaskID: "d-safe", Text: "你好，你是谁"})
	if route != "AGENT" {
		t.Fatalf("safe 档 route = %q，want AGENT", route)
	}
}

// TestDirectSwitchOff：开关关掉同样回主循环。
func TestDirectSwitchOff(t *testing.T) {
	sc := &scriptedCall{replies: []string{`{"action":"answer","text":"x"}`}}
	d, _ := directTestDaemon(t, sc)
	d.direct = false
	if route, _, _ := d.handleInner(gateway.Envelope{TaskID: "d-off", Text: "你好，你是谁"}); route != "AGENT" {
		t.Fatalf("开关关闭 route = %q，want AGENT", route)
	}
}
