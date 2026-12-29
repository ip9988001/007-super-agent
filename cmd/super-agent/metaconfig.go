package main

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"

	"007-super-agent/internal/gateway"
	"007-super-agent/internal/prompt"
)

// 本文件是 F3「元配置分支」：用户说「把模型换成 x」「超时调到 600」这类
// 改自己配置的任务，不该进主循环绕一圈（模型最后只会说「你手动改 .env」），
// 也不值得花 token——直接在本地改 .env，复用设置面板那套校验/备份/回滚。
//
// 三条边界（宁可不改，也不猜）：
//  1. 只碰白名单三项（DEEPSEEK_API_KEY / WORKER_MODEL / TIMEOUT_SEC），
//     与设置面板同一口径；BASE_URL 之类一律不认。
//  2. 只改不重启：重启会打断正在跑的任务，交给用户点「重启服务」。
//  3. 提示词/宪法类不在这里做（要改文件 + 重封 + 重启），继续走主循环。

type metaChange struct {
	Key   string
	Value string
}

type metaPlan struct {
	Read    bool
	Changes []metaChange
}

var (
	// metaVerbRe 是「改」的动词集：没有动词就不动手，避免把陈述句当指令。
	metaVerbRe = regexp.MustCompile(`(改成|改为|改到|设成|设为|设置成|设置为|换成|换为|调到|调成|调整到|更新为|变成)`)
	// metaEqRe 是显式赋值（WORKER_MODEL=deepseek-chat）。
	metaEqRe  = regexp.MustCompile(`(?i)\b(DEEPSEEK_API_KEY|WORKER_MODEL|TIMEOUT_SEC)\s*=\s*["']?([^\s"'，,；;]+)`)
	metaNumRe = regexp.MustCompile(`(\d{1,4})\s*(?:秒|s|sec)?`)
	// metaModelRe 抓模型名片段；带下划线的（worker_model/timeout_sec）后面会被过滤。
	metaModelRe = regexp.MustCompile(`[a-z][a-z0-9.-]{2,63}`)
	metaKeyRe   = regexp.MustCompile(`sk-[A-Za-z0-9._-]{6,}|[A-Za-z0-9._-]{16,}`)
	metaReadRe  = regexp.MustCompile(`(现在|当前|是多少|多少|什么模型|哪个模型|查一下|看一下|读一下|查看|用的什么)`)
	// metaSkipRe 是「这些说法不是在改配置」的排除项：示例、模板、写代码。
	metaSkipRe = regexp.MustCompile("(```|示例|例子|模板|样例|写个|生成一个|文档里)")
)

// parseMetaConfig 判断这句话是不是元配置请求，并抽出要改什么。
// 只读查询返回 Read=true；认不出具体值直接返回 false（回落主循环）。
func parseMetaConfig(text string) (metaPlan, bool) {
	t := strings.TrimSpace(text)
	if t == "" {
		return metaPlan{}, false
	}
	// 提示词/宪法类不自动改。
	if strings.Contains(t, "提示词") || strings.Contains(t, "宪法") || strings.Contains(t, "scripts/prompts") {
		return metaPlan{}, false
	}
	// 讲示例/贴代码的不算（避免把 .env 示例里的 KEY=VALUE 当成指令）。
	if metaSkipRe.MatchString(t) {
		return metaPlan{}, false
	}

	var plan metaPlan
	for _, m := range metaEqRe.FindAllStringSubmatch(t, -1) {
		key := strings.ToUpper(strings.TrimSpace(m[1]))
		val := strings.Trim(strings.TrimSpace(m[2]), `"'`)
		if key == "" || val == "" {
			continue
		}
		plan.Changes = append(plan.Changes, metaChange{Key: key, Value: val})
	}

	if len(plan.Changes) == 0 {
		for _, seg := range metaSegments(t) {
			key := detectMetaKey(seg)
			if key == "" || !metaVerbRe.MatchString(seg) {
				continue
			}
			val := extractMetaValue(key, seg)
			if val == "" {
				continue
			}
			plan.Changes = append(plan.Changes, metaChange{Key: key, Value: val})
		}
	}

	if len(plan.Changes) == 0 {
		if metaReadRe.MatchString(t) {
			key := detectMetaKey(t)
			if key != "" || strings.Contains(t, "配置") || strings.Contains(t, "设置") {
				plan.Read = true
				return plan, true
			}
		}
		return metaPlan{}, false
	}
	return dedupePlan(plan), true
}

// metaSegments 按中文标点切段：一句话里可能有多个改动。
func metaSegments(t string) []string {
	f := func(r rune) bool {
		switch r {
		case '，', ',', '；', ';', '。', '\n', '、':
			return true
		}
		return false
	}
	return strings.FieldsFunc(t, f)
}

// detectMetaKey 认这一段在说哪一项配置。
func detectMetaKey(seg string) string {
	l := strings.ToLower(seg)
	switch {
	case strings.Contains(l, "deepseek_api_key"), strings.Contains(l, "api key"),
		strings.Contains(l, "apikey"), strings.Contains(seg, "密钥"), strings.Contains(seg, "api密"):
		return "DEEPSEEK_API_KEY"
	case strings.Contains(l, "worker_model"), strings.Contains(seg, "模型"), strings.Contains(l, "model"):
		return "WORKER_MODEL"
	case strings.Contains(l, "timeout_sec"), strings.Contains(seg, "超时"), strings.Contains(l, "timeout"):
		return "TIMEOUT_SEC"
	}
	return ""
}

// extractMetaValue 从一段里抽值：超时取数字，模型取 ASCII 名，key 取长串。
func extractMetaValue(key, seg string) string {
	lower := strings.ToLower(seg)
	switch key {
	case "TIMEOUT_SEC":
		if m := metaNumRe.FindStringSubmatch(lower); m != nil {
			return m[1]
		}
	case "WORKER_MODEL":
		stop := map[string]bool{"worker_model": true, "model": true, "timeout": true, "sec": true}
		var cand string
		for _, m := range metaModelRe.FindAllString(lower, -1) {
			if stop[m] || strings.Contains(m, "_") {
				continue
			}
			cand = m // 取最后一个候选：动词后面那个才是值
		}
		return cand
	case "DEEPSEEK_API_KEY":
		if m := metaKeyRe.FindString(seg); m != "" {
			return m
		}
	}
	return ""
}

// dedupePlan 同一项写多次时以最后一次为准。
func dedupePlan(plan metaPlan) metaPlan {
	idx := map[string]int{}
	out := make([]metaChange, 0, len(plan.Changes))
	for _, c := range plan.Changes {
		if i, ok := idx[c.Key]; ok {
			out[i] = c
			continue
		}
		idx[c.Key] = len(out)
		out = append(out, c)
	}
	plan.Changes = out
	return plan
}

// tryMetaConfig 是元配置的本地直改：命中就改完直接交付，0 token。
func (d *daemon) tryMetaConfig(env gateway.Envelope, cmdText string) (toolID, status string, ok bool) {
	if d.settings == nil || d.shadow || !prompt.Enabled(d.mode) {
		return "", "", false
	}
	plan, hit := parseMetaConfig(cmdText)
	if !hit {
		return "", "", false
	}
	reply, status := "", "done"
	switch {
	case plan.Read:
		reply = metaReadReply(d.settings)
	case len(plan.Changes) > 0:
		patch := make(map[string]string, len(plan.Changes))
		for _, c := range plan.Changes {
			patch[c.Key] = c.Value
		}
		res, err := d.settings.Save(patch)
		if err != nil {
			status = "config_failed"
			reply = "配置没改成：" + err.Error() +
				"\n（自动改只覆盖 DEEPSEEK_API_KEY / WORKER_MODEL / TIMEOUT_SEC；提示词与宪法不在这个范围）"
		} else {
			reply = metaSavedReply(res)
		}
	default:
		return "", "", false
	}
	if dir := d.dataDirOrEmpty(); dir != "" {
		saveTaskText(dir, env.TaskID, "reply.md", reply)
	}
	if d.ag != nil {
		d.ag.RecordDirectRound(context.Background(), env.TaskID, cmdText, reply, status, env.SessionKey, nil)
	}
	log.Printf("task=%s metaconfig read=%v changes=%d status=%s", env.TaskID, plan.Read, len(plan.Changes), status)
	return "native:settings", status, true
}

// metaReadReply 是只读查询的回信（key 已掩码）。
func metaReadReply(sv *settingsView) string {
	items, ok := sv.Get().(map[string]any)
	if !ok {
		return "读不到配置：设置视图未接线。"
	}
	var b strings.Builder
	b.WriteString("当前配置（只读，key 已掩码）：\n")
	if list, ok := items["items"].([]SettingsItem); ok {
		for _, it := range list {
			v := it.Value
			if v == "" {
				v = "（未设置）"
			}
			fmt.Fprintf(&b, "- %s = %s\n", it.Key, v)
		}
	}
	b.WriteString("\n要改就说「把 WORKER_MODEL 改成 xxx」；改完需要重启服务生效。")
	return b.String()
}

// metaSavedReply 是改完的回信：改了什么、备份在哪、怎么生效。
func metaSavedReply(res map[string]any) string {
	var b strings.Builder
	b.WriteString("已改：")
	if saved, ok := res["saved"].([]string); ok && len(saved) > 0 {
		b.WriteString(strings.Join(saved, "、"))
	} else {
		b.WriteString("（无变更）")
	}
	if bak, ok := res["backup"].(string); ok && bak != "" {
		b.WriteString("\n备份：" + bak + "（同目录）")
	}
	b.WriteString("\n生效：需要重启服务（设置面板「重启服务」或 POST /admin/restart）；")
	b.WriteString("有任务在跑时会被拒绝，等空下来再点。")
	return b.String()
}
