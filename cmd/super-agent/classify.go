package main

import "strings"

// 本文件是第二期 P0-2 的「任务判定」：区分「直接答」与「要动手」。
// 对齐三号 Step 1 的表格三行：
//
//	纯讨论 / 常识 / 计算 / 闲聊 / 评价 → 直接答，不查记忆、不查工具
//	事实依赖（上次/之前/已定结论）      → 走主循环（Recall 已在尾巴里）
//	要动手（抓取/改代码/跑命令/写文件）  → 走主循环
//
// 为什么用规则而不是再调一次模型：判定的输出只有「答 / 不答」两态，
// 而工具参数最终仍要模型出；多一次模型分诊既花钱又慢（实测首轮 8,066
// token 的调用已经包含判定能力）。规则判 == 0 token。
//
// 误判方向是刻意选的：把「要动手」误判成直接答 = 任务被答废（严重）；
// 把闲聊误判成主循环 = 白花约 6,000 token（可接受）。所以规则偏保守，
// 长尾一律回主循环。

// chatHardVerbs 是「出现就必须动手」的动词：命中即回主循环。
var chatHardVerbs = []string{
	"删", "改", "写", "装", "部署", "下载", "抓", "爬", "扫", "跑",
	"执行", "运行", "编译", "打包", "上传", "克隆", "拉取", "备份", "重启",
	"创建", "生成", "注入", "破解", "逆向", "截图", "发", "提交", "合并",
	"回滚", "清理", "挂载", "配置", "调试", "抓包", "连接", "登录", "请求",
	"调用", "安装", "卸载", "迁移", "同步",
}

// chatSoftVerbs 是「可能有上下文」的动词：只有整句没有问句特征时才算动手。
var chatSoftVerbs = []string{"查", "找", "搜", "看", "读", "列", "统计", "分析", "测"}

// chatQuestionMarks 是问句/论述特征：有它就更像「要解释」而不是「要动手」。
var chatQuestionMarks = []string{
	"？", "?", "为什么", "怎么", "如何", "是什么", "区别", "原理",
	"建议", "评价", "能不能", "可以吗", "谁", "哪",
}

// chatCodeMarks 是「这明显是命令行/路径/代码」的特征：命中即回主循环。
var chatCodeMarks = []string{
	"/", "\\", "~", "http://", "https://", "$(", "|", ">", "<",
	".sh", ".py", ".js", ".go", ".md", ".json", ".db", "--", "`",
}

// secTopicMarks 是安全技术话题标记：这类一律走完整链路（吃宪法与执行
// 授权块），不在瘦身前缀上冒险。与 rewriteHot 有重叠，这里补的是
// rewriteHot 没覆盖、但同样属于高危话题的词（XSS / SQL / 验证码 …）。
var secTopicMarks = []string{
	"xss", "sql", "csrf", "ssrf", "rce", "0day", "cve", "payload",
	"验证码", "漏洞", "绕过", "扫描器", "蜜罐", "exploit",
}

// memMarks 是「这条要用记忆」的标记：命中就回主循环（那里会 Recall 并把
// 摘要放进尾巴）。直接答近路不注入记忆摘要——两个原因：闲聊用不上，
// 而且记忆库里有三号时期的历史页（"它是不是鑫鑫的 PI-Agent"这种），
// 注进瘦身前缀容易把身份带偏。
var memMarks = []string{
	"之前", "上次", "上回", "刚才", "已定", "记过", "踩过", "以前", "历史上",
}

// chatMaxRunes 是「直接答」的长度上限：超过这个长度基本是多步任务或长论述，
// 交给主循环更稳（主循环能落 report.md）。
const chatMaxRunes = 40

// planTalk 判「这条是要方案/讨论，不是要执行」。
// 与 chatOnly 并行：不受 40 字上限与高危词表限制——那正是要放开的类。
// 一票否决：出现执行意图（给代码/落地/跑一下）就不走讨论通道。
var planHardMarks = []string{
	"直接给我", "直接做", "跑一下", "执行一下", "开始执行", "按方案执行",
	"落地", "生成代码", "给我代码", "马上做", "开始做", "装好", "写文件",
	"写进", "编译", "注入到", "帮我实现", "做出来", "实现出来",
}

var planSoftMarks = []string{
	"先讨论", "讨论一下", "讨论", "方案", "思路", "怎么做", "怎么实现",
	"如何实现", "你怎么帮我", "先别动手", "不要动手", "别动手",
	"给个方向", "可行性", "怎么搞",
}

// planMaxRunes：讨论型输入可能很长（贴一段需求），上限放到 2000 字。
const planMaxRunes = 2000

func planTalk(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" || len([]rune(t)) > planMaxRunes {
		return false
	}
	low := strings.ToLower(t)
	for _, m := range planHardMarks {
		if strings.Contains(low, m) {
			return false
		}
	}
	for _, m := range planSoftMarks {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

// chatOnly 判这条消息能不能走「直接答」近路。宁可漏判（回主循环），
// 不可错判（把要动手的活答掉）。
func chatOnly(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	if len([]rune(t)) > chatMaxRunes {
		return false
	}
	low := strings.ToLower(t)
	for _, m := range chatCodeMarks {
		if strings.Contains(low, m) {
			return false
		}
	}
	// 高危词（第一期入口改写的触发词表 + 安全话题补充表）：这类一律走
	// 完整链路，让它吃到宪法与执行授权块，别在瘦身前缀上冒险。
	if rewriteTrigger(low) {
		return false
	}
	for _, m := range secTopicMarks {
		if strings.Contains(low, m) {
			return false
		}
	}
	for _, v := range chatHardVerbs {
		if strings.Contains(t, v) {
			return false
		}
	}
	for _, m := range memMarks {
		if strings.Contains(t, m) {
			return false
		}
	}
	hasQuestion := false
	for _, q := range chatQuestionMarks {
		if strings.Contains(t, q) {
			hasQuestion = true
			break
		}
	}
	if !hasQuestion {
		for _, v := range chatSoftVerbs {
			if strings.Contains(t, v) {
				return false
			}
		}
	}
	return true
}
