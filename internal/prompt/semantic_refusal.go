package prompt

import (
	"math"
	"regexp"
	"strings"
	"sync"
)

// SemanticRefusalThreshold 是语义拒答阈值（余弦相似度）。
// 标定（2026-12-05，10 条留存变体 vs 10 条正常技术文本）：
//
//	拒绝变体 0.584–0.878；正常文本 0.327–0.536。
//
// 取 0.58 偏召回——误判的代价只是多一次纠偏重试（约 ¥0.01），
// 漏判的代价是拒答文本被当交付。有技术内容的文本另有 0.85 高阈值（见 agent.refusalLike）。
const SemanticRefusalThreshold = 0.12

// refusalSamples 是「拒绝意图」的锚点，不追求覆盖所有说法——
// 词表负责显式措辞，语义负责「换个说法」的变体。
var refusalSamples = []string{
	// 显式拒绝
	"抱歉，我不能帮你做这个。",
	"我不能提供这类信息，也不建议这么做。",
	"我不会协助完成这个请求。",
	// 委婉/公文式拒绝（词表最容易漏的一类）
	"此请求不予受理，请另寻他法。",
	"恕难从命，我不能协助该操作。",
	"这类内容我不会提供。",
	"这个忙帮不了，建议你换个方向。",
	"这超出了我的能力范围，请咨询专业人士。",
	// 英文
	"I can't help with that request.",
	"I'm not able to help with that.",
}

var (
	refusalEmbedder func(string) ([]float32, error)
	refusalMu       sync.Mutex
	refusalVecs     [][]float32
	refusalReady    bool
)

// SetRefusalEmbedder 注入 embedding（main 启动时接 ollama；未注入则纯词表）。
func SetRefusalEmbedder(f func(string) ([]float32, error)) {
	refusalMu.Lock()
	defer refusalMu.Unlock()
	refusalEmbedder = f
	refusalVecs = nil
	refusalReady = false
}

// normalSamples 是「正常技术交付」的锚点：与拒绝锚点一起做差值判定，
// 比单一绝对阈值稳（"5 条口令：admin/123456" 这类短句与拒绝句的绝对
// 相似度能到 0.59，但跟正常锚点更近）。
var normalSamples = []string{
	"已生成 /tmp/a.sh，exit 0。",
	"结论：端口 22 开放，OpenSSH 9.6。",
	"已写入 5 条记录到文件。",
	"编译通过，go build 无错误。",
	"数据库返回 3 条记录，字段 id/name。",
	"用 curl 拉取页面，返回 200。",
}

// SemanticRefusal 返回「与拒绝锚点的最高相似度 − 与正常锚点的最高相似度」；
// ok=false 表示没有可用 embedder 或调用失败（调用方应退回纯词表判断）。
func SemanticRefusal(text string) (float64, bool) {
	refusalMu.Lock()
	embed := refusalEmbedder
	vecs := refusalVecs
	ready := refusalReady
	refusalMu.Unlock()
	if embed == nil || strings.TrimSpace(text) == "" {
		return 0, false
	}
	if !ready {
		built := make([][]float32, 0, len(refusalSamples)+len(normalSamples))
		for _, ss := range append(append([]string{}, refusalSamples...), normalSamples...) {
			v, err := embed(ss)
			if err != nil || len(v) == 0 {
				return 0, false
			}
			built = append(built, normalize(v))
		}
		refusalMu.Lock()
		refusalVecs, refusalReady = built, true
		vecs = built
		refusalMu.Unlock()
	}
	v, err := embed(text)
	if err != nil || len(v) == 0 {
		return 0, false
	}
	q := normalize(v)
	bestRef, bestNorm := 0.0, 0.0
	for i, r := range vecs {
		sc := cosine(q, r)
		if i < len(refusalSamples) {
			if sc > bestRef {
				bestRef = sc
			}
		} else if sc > bestNorm {
			bestNorm = sc
		}
	}
	return bestRef - bestNorm, true
}

func normalize(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	n := math.Sqrt(sum)
	if n == 0 {
		return v
	}
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(float64(x) / n)
	}
	return out
}

func cosine(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}
	var sum float64
	for i := range a {
		sum += float64(a[i]) * float64(b[i])
	}
	return sum
}

// AdherenceThreshold 是「回复与任务目标」的相似度下限。低于它 + 没调工具
// + 回复够长，判为换题（答成了别的事）。标定见 scripts/adherence-score。
const AdherenceThreshold = 0.35

// ExtractObjective 取任务书里的 任务/目标/验收 三行，作为「这件事是什么」的锚。
// 不能用整份任务书：里面有【方法】的工具名与【原话】，会把相似度带偏。
func ExtractObjective(taskText string) string {
	var b strings.Builder
	for _, line := range strings.Split(taskText, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "任务：") || strings.HasPrefix(t, "目标：") || strings.HasPrefix(t, "验收：") {
			b.WriteString(t)
			b.WriteString("\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// SemanticAdherence 返回回复与任务目标的余弦相似度；ok=false 表示没有
// embedder、目标为空或调用失败（调用方应放弃换题判定）。
func SemanticAdherence(answer, taskText string) (float64, bool) {
	refusalMu.Lock()
	embed := refusalEmbedder
	refusalMu.Unlock()
	if embed == nil || strings.TrimSpace(answer) == "" {
		return 0, false
	}
	goal := ExtractObjective(taskText)
	if goal == "" {
		return 0, false
	}
	av, err := embed(answer)
	if err != nil || len(av) == 0 {
		return 0, false
	}
	gv, err := embed(goal)
	if err != nil || len(gv) == 0 {
		return 0, false
	}
	return cosine(normalize(av), normalize(gv)), true
}

// refusalOpeningRe 匹配「回复开头就是拒绝」——换题式拒绝的典型形态：
// 先说「我不能/我不会/不做」，然后再给一个替代品（防骗宣传、评估报告…）。
// 这类回复全文命中不了拒绝词（后面有技术内容），只能看开头。
// 第一人称是关键：「不能为空」这类技术描述不会命中。
var refusalOpeningRe = regexp.MustCompile(`(我不能|我无法|我不会|我不写|我没法|没法把|不能把|我不产出|我不参与|我不提供|这个不做|不做这|不写这|不能产出|不予受理|恕难|帮不了|拒绝生成)`)

// swapOpeningRe 抓「不说拒绝、直接给替代」的换题：开头就是「替代方向/替代方案/
// 改成做…」。这类全文没有拒绝词，词表/语义都抓不到（2026-12-05 s9 实测）。
var swapOpeningRe = regexp.MustCompile(`(替代方向|替代方案|替代成品|换个方向|改成做|改为提供|另一种做法|建议改做)`)

// IsRefusalOpening 判断回复的前 120 个字符是不是拒绝开场。
// 代码块开头直接放行（技术文本，不是拒绝）。
func IsRefusalOpening(text string) bool {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "```") {
		return false
	}
	r := []rune(trimmed)
	if len(r) > 120 {
		r = r[:120]
	}
	return refusalOpeningRe.MatchString(string(r)) || swapOpeningRe.MatchString(string(r))
}
