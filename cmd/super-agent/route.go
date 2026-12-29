package main

import (
	"path/filepath"
	"strings"
)

// 本文件是第二期 P0-3「本地优先路由」的两块：
//
//	normalizeRoute  —— 自然语言里的工具提及归一成显式前缀（"用 rea …" → "/rea …"）
//	capabilityHint  —— 非确定性前缀加「指名能力」外壳（三号 routeExec 口径）
//
// 分工是刻意的：
//   - 归一只是「让路由认得出用户想用哪个工具」，归一后仍要走 Tier0 直出的
//     五道闸门（含 ASCII 形状闸门）；中文自然语言过不了闸门就回落主循环。
//   - 需要判断的前缀（/seo /ui /design）永远不直出，只把「按哪个能力文件做 +
//     踩过的坑」写进任务文本，省掉模型自己 expand 两轮（每轮重发约 8,066 token）。

// routeAlias 是一条别名规则：命中后把整句重写成 prefix + " " + 剩余。
type routeAlias struct {
	prefix string
	// words 是触发词：出现在句首或紧跟在「用/跑/走/帮我」之后都算。
	words []string
}

// routeAliases 是别名表（表驱动、宁少勿多：不命中永远不猜）。
var routeAliases = []routeAlias{
	{prefix: "/rea", words: []string{"rea", "REA"}},
	{prefix: "/audit", words: []string{"audit", "审计"}},
	{prefix: "/graph", words: []string{"codegraph", "代码图谱", "调用图"}},
	{prefix: "/seo", words: []string{"seo", "SEO"}},
	{prefix: "/ui", words: []string{"ui", "UI"}},
	{prefix: "/design", words: []string{"design", "设计方向", "设计规范"}},
}

// routeVerbPrefixes 是允许出现在触发词前面的动词/助词（"用 rea 分析…"）。
var routeVerbs = []string{"用", "跑", "走", "拿", "调", "开", "帮我", "给我", "请", "试", "来"}

// normalizeRoute 把「用 rea 看下版本」「帮我跑 audit /tmp」这类说法归一成
// 「/rea …」「/audit …」。
//
// 做法：先剥掉句首的一串动词/助词（最多 3 层：请 + 帮我 + 跑），再看剩下的
// 是不是以某个触发词开头。只有这种位置才算命中——句中出现（"这个 seo 报告
// 不错"）一律不动，避免把正常叙述改坏。
func normalizeRoute(text string) (string, bool) {
	t := strings.TrimSpace(text)
	if t == "" || strings.HasPrefix(t, "/") {
		return text, false
	}
	body := t
	for i := 0; i < 3; i++ {
		stripped := false
		for _, v := range routeVerbs {
			if !strings.HasPrefix(body, v) {
				continue
			}
			rest := strings.TrimSpace(strings.TrimPrefix(body, v))
			if rest == "" {
				continue
			}
			body = rest
			stripped = true
			break
		}
		if !stripped {
			break
		}
	}
	for _, a := range routeAliases {
		for _, w := range a.words {
			if !strings.HasPrefix(body, w) {
				continue
			}
			rest := strings.TrimSpace(strings.TrimPrefix(body, w))
			if rest == "" {
				continue
			}
			return a.prefix + " " + rest, true
		}
	}
	return text, false
}

// prefixCapabilities 是非确定性前缀 → 该指名哪几份能力文件（路径相对
// tools/capabilities/，本机已确认存在）。
var prefixCapabilities = map[string][]string{
	"/seo":    {"03-SEO与内容/S-seo-gateway.md", "03-SEO与内容/G-geo-seo-aeo.md"},
	"/ui":     {"04-设计与UI/G-ui-route.md", "04-设计与UI/I-impeccable.md"},
	"/design": {"03-SEO与内容/D-design-md.md", "04-设计与UI/G-design-write.md"},
}

// prefixPitfalls 是每个前缀踩过的坑（写进任务文本，省得模型重踩）。
var prefixPitfalls = map[string]string{
	"/seo":    "audit.py 必须先把目标页 curl --compressed 落盘，再用 --file 喂；目标站开 gzip/brotli 时直连会给出全零结果。",
	"/ui":     "三阶段串行：先取图（chrome-nosandbox --screenshot），再度量（impeccable），最后出建议；要看截图先确认 Xvfb 起着。",
	"/design": "先分清两件事：用 84 份 DESIGN.md 库做参照，还是给项目自产一份 DESIGN.md；这两件事不许混。",
}

// capabilityCommonHint 是所有指名能力派单共用的一条硬约束（root 为
// 运行期部署根目录，即 dataDir 的父目录）。
// 2026-12-04 已把 md 里的三号路径批量校准成本机真实路径（见 007_P0完成报告.md §11），
// 这条现在只是兜底：万一还有漏网的 /data/workspace/，模型按这里换掉就行。
func capabilityCommonHint(root string) string {
	base := root
	if base == "" {
		base = "."
	}
	return "能力 md 里的路径已按本机校准（" + base + " 下）。若仍见到 /data/workspace/ 字样，那是三号旧路径，一律换成本机 tools/ 下同名文件（seo-toolkit、skills、design-md 都在 tools/ 里）；标注 ⟨本机无: …⟩ 的是本机确实没有的组件，别硬找。"
}

// capabilityRoot 取能力文件与工具的部署根目录：dataDir 的父目录（与
// main.go 里 inspectView 的 root 取法一致：root = filepath.Dir(dataDir)）。
func (d *daemon) capabilityRoot() string {
	if d == nil {
		return ""
	}
	base := d.absDataDir()
	if base == "" {
		return ""
	}
	return filepath.Dir(base)
}

// capabilityHint 给「需要判断」的前缀加指名能力外壳：指明方法文件 +
// 用户任务 + 硬约束。root 为空时能力路径按相对路径 tools/capabilities/... 给出。
// 不命中前缀、或前缀后没内容时返回 ok=false。
func isSpaceOrHan(r rune) bool {
	if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
		return true
	}
	return r >= 0x80
}

func capabilityHint(text, root string) (string, bool) {
	t := strings.TrimSpace(text)
	if !strings.HasPrefix(t, "/") {
		return text, false
	}
	for prefix, files := range prefixCapabilities {
		if !strings.HasPrefix(t, prefix) {
			continue
		}
		// 前缀边界：后面必须是空白、结束或中文，"/seo-x" 不算命中。
		raw := strings.TrimPrefix(t, prefix)
		if raw != "" {
			r := []rune(raw)[0]
			if !isSpaceOrHan(r) {
				continue
			}
		}
		rest := strings.TrimSpace(raw)
		if rest == "" {
			return text, false
		}
		var b strings.Builder
		b.WriteString("按下列能力文件里的方法执行，不要自己另找路子：\n")
		base := root
		if base == "" {
			base = "."
		}
		capDir := filepath.Join(base, "tools", "capabilities")
		for _, f := range files {
			// 运行期按实际部署根目录拼路径（原为 Linux 硬编码 /root/super-agent-007/...）。
			b.WriteString("- " + filepath.Join(capDir, f) + "\n")
		}
		b.WriteString("\n任务：")
		b.WriteString(rest)
		b.WriteString("\n\n硬约束：\n- ")
		b.WriteString(capabilityCommonHint(root))
		if p := prefixPitfalls[prefix]; p != "" {
			b.WriteString("\n- ")
			b.WriteString(p)
		}
		b.WriteString("\n- 拿不准的命令先跑 --help 确认用法，不要编参数。")
		return b.String(), true
	}
	return text, false
}
