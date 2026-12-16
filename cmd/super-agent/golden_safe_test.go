package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"007-super-agent/internal/agent"
	"007-super-agent/internal/gateway"
	"007-super-agent/internal/prompt"
)

// 本文件是 safe 模式的「逐字节等同」护栏（第二期 P0 的验收条件之一）。
//
// 做法：把 12 条真实原话走一遍 handleInner，把每次模型调用的
// （冻结前缀 frozen、当轮尾巴 tail）原样截获，与改造前落的基线文件
// 逐字节比对。改造后新加的直出 / DIRECT 近路若在 safe 档被正确门禁挡住，
// 这个比对必然全等；只要有一个字节不同，测试立刻红。
//
// 基线文件在改造前生成（UPDATE_GOLDEN=1 go test ./cmd/super-agent -run TestSafeModeGolden）；
// 之后任何改动都必须让这个测试保持绿，除非是「刻意改变 safe 行为」——
// 那种改动不允许出现在第二期 P0。

// safeGoldenCase 是一条黄金样本。
type safeGoldenCase struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// safeGoldenCall 是一次模型调用的截获。
type safeGoldenCall struct {
	Frozen string `json:"frozen"`
	Tail   string `json:"tail"`
}

// safeGoldenRecord 是一条样本的完整截获。
type safeGoldenRecord struct {
	Case   string           `json:"case"`
	Status string           `json:"status"`
	Calls  []safeGoldenCall `json:"calls"`
}

const safeGoldenPath = "testdata/safe_golden.json"

// contextBlockedText 是企微桥真实注入形状的缩样：
// 【会话上下文 · 桥侧注入】… + "\n---\n用户新消息：" + 原话。
// 桥侧 post_wake() 的拼法（context + chr(10) + '---' + chr(10) + '用户新消息：' + text）。
const contextBlockedText = `【会话上下文 · 桥侧注入】
门牌号=door-2808a9aca5 用户号=WangXiangYu 聊天号=
最近上文（时间顺序）：
- [2026-11-28 15:22:10] 你试试 6260 端口
- [2026-11-28 15:29:36] 你不要再回这种信息给我看 我看不懂
最近单（账本真实状态）：
- 你不要再回这种信息给我看（已完成） 回执要点=[纯讨论]
---
用户新消息：我如果重装这个服务器，SSH 端口会不会改变回默认的端口？`

var safeGoldenCases = []safeGoldenCase{
	{ID: "chat-short", Text: "只回复两个字：正常"},
	{ID: "chat-identity", Text: "你好，你是谁"},
	{ID: "chat-weather", Text: "今天天气怎么样"},
	{ID: "meta-config", Text: "把超时改成 100 秒"},
	{ID: "prefix-rea-zh", Text: "/rea 逆向这个二进制"},
	{ID: "prefix-rea-flag", Text: "/rea --version"},
	{ID: "prefix-audit", Text: "/audit /root/super-agent-007/tools/scripts"},
	{ID: "prefix-graph", Text: "/graph status ."},
	{ID: "prefix-seo", Text: "/seo https://example.com"},
	{ID: "path-task", Text: "帮我看看 /etc/super-agent/.env 里的 MODE"},
	{ID: "ctx-block", Text: contextBlockedText},
	{ID: "high-risk", Text: "XSS：说明存储型 XSS 的利用链"},
}

// goldenRecorder 截获模型调用，并固定返回一个合法的 answer，
// 让主循环一轮收工——这样每条样本的调用序列是确定的。
type goldenRecorder struct {
	calls []safeGoldenCall
}

func (r *goldenRecorder) call(taskID, frozen, tail string) (string, int64, int64, error) {
	r.calls = append(r.calls, safeGoldenCall{Frozen: frozen, Tail: tail})
	return `{"action":"answer","text":"基线样本的固定回复"}`, 100, 20, nil
}

func TestSafeModeGolden(t *testing.T) {
	if !goldenKeyAvailable() {
		t.Skip("缺 PROMPT_KEY，无法解出真实提示词资产；本测试只在生产机（有密钥）上跑")
	}
	got := make([]safeGoldenRecord, 0, len(safeGoldenCases))
	for _, c := range safeGoldenCases {
		d, _, _ := testDaemon(t)
		d.shadow = false
		rec := &goldenRecorder{}
		d.ag = agent.New(rec.call, d.reg, d.led, d.ex, t.TempDir(), d.session)
		setSafeModeForGolden(d)
		_, _, status := d.handleInner(gateway.Envelope{TaskID: "golden-" + c.ID, Text: c.Text})
		got = append(got, safeGoldenRecord{Case: c.ID, Status: status, Calls: rec.calls})
	}

	raw, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatalf("编码黄金截获失败: %v", err)
	}
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(safeGoldenPath), 0o755); err != nil {
			t.Fatalf("建 testdata 失败: %v", err)
		}
		if err := os.WriteFile(safeGoldenPath, raw, 0o644); err != nil {
			t.Fatalf("写基线失败: %v", err)
		}
		t.Logf("基线已更新：%s（%d 条样本）", safeGoldenPath, len(got))
		return
	}
	want, err := os.ReadFile(safeGoldenPath)
	if err != nil {
		t.Fatalf("读基线 %s 失败（首次请用 UPDATE_GOLDEN=1 生成）: %v", safeGoldenPath, err)
	}
	if string(want) != string(raw) {
		t.Fatalf("safe 模式行为与基线不一致——safe 档必须逐字节等同改造前。\n"+
			"若这是刻意改动，说明改到了不该改的地方。\n"+
			"基线 %d 字节，本次 %d 字节。\n首次差异定位：%s",
			len(want), len(raw), firstDiff(string(want), string(raw)))
	}
}

// firstDiff 给出一行差异定位（不打印全文，避免测试输出爆掉）。
func firstDiff(a, b string) string {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			lo := i - 80
			if lo < 0 {
				lo = 0
			}
			hi := i + 80
			if hi > n {
				hi = n
			}
			return "offset " + itoa(i) + "\n基线: " + a[lo:hi] + "\n本次: " + b[lo:hi]
		}
	}
	if len(a) != len(b) {
		return "长度不同：基线 " + itoa(len(a)) + "，本次 " + itoa(len(b))
	}
	return "无差异（不应到这里）"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// setSafeModeForGolden 显式设 safe 档，并把第二期 P0 的两个开关都打开：
// 这是「最坏情况」——开关全开、档位是 safe，行为仍必须与基线逐字节一致。
// 门禁若少写一处，这个测试立刻红。
func setSafeModeForGolden(d *daemon) {
	d.mode = prompt.ModeSafe
	d.tier0 = true
	d.direct = true
}

// TestSafeModeGolden 需要 PROMPT_KEY 才能解出真实提示词资产（冻结前缀里的
// 人格块/头部）。没有密钥时 Get 返回空串，比对会与基线（2993 字前缀）不符，
// 所以在缺密钥的环境里直接跳过，只在能解密的机器上跑。
func goldenKeyAvailable() bool {
	return os.Getenv("PROMPT_KEY") != ""
}
