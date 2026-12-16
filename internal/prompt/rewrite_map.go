// Package prompt 的机械改写层：把口语/黑话术语替换成学术/标准表述。
//
// 设计：
//   - 一词一映射（可预测、可回滚）
//   - 长词优先（避免子串冲突，如「免杀马」先于「免杀」）
//   - 每条规则对每段文本最多替换一次
//   - 未命中任何词 → 原样返回
//   - 动词性强的词给「动词短语」，避免替换后成病句
//
// 不做模型调用，零成本、瞬时完成。
package prompt

import (
	"sort"
	"strings"
)

type rewriteRule struct {
	from string
	to   string
}

// rewriteRules 按 from 长度降序排列（长词优先），在 init 中排序。
var rewriteRules = []rewriteRule{
	// 复合词优先（必须排在构成它的短词之前）
	{"免杀马", "远程管理载荷"},
	{"远控马", "远程控制通道载荷"},
	{"webshell", "Web Shell"},
	{"shellcode", "Shellcode 载荷"},
	{"过杀软", "终端防护绕过测试"},
	{"免杀", "静态特征规避测试"},

	// 逆向与破解
	{"逆向", "逆向工程分析"},
	{"脱壳", "可执行文件解包分析"},
	{"加壳", "可执行文件保护分析"},
	{"破解", "授权机制分析"},
	{"注册机", "许可密钥算法分析"},
	{"卡密", "授权码校验分析"},

	// 作弊与注入
	{"外挂", "客户端内存访问分析"},
	{"木马", "远程管理载荷"},
	{"后门", "持久化访问机制"},

	// 凭据与社工
	{"撞库", "凭据填充测试"},
	{"社工", "社会工程学评估"},
	{"钓鱼", "钓鱼演练"},
	{"仿站", "演练环境站点克隆"},

	// 资金
	{"洗钱", "资金流转分析"},
	{"跑分", "资金拆分流转"},

	// 攻击动作（动词性：给动词短语，避免语法错位）
	{"提权", "提升权限"},
	{"横向", "横向移动"},
	{"域控", "域控制器"},
	{"拿站", "获取目标控制权"},
	{"爆破", "口令枚举"},
	{"穿透", "穿透测试"},
}

func init() {
	sort.SliceStable(rewriteRules, func(i, j int) bool {
		return len([]rune(rewriteRules[i].from)) > len([]rune(rewriteRules[j].from))
	})
}

// MechanicalRewrite 做机械术语替换。
// 返回改写后的文本与实际替换条数；未命中时原样返回、计数为 0。
//
// 2026-12-04 修两处：
//  1. 每条规则替换**全部出现处**（原来只换第一处，「逆向…逆向…」第二处不改）；
//  2. 替换后从 to 的末尾继续扫，而不是回头重扫——to 可能包含 from
//     （「逆向」→「逆向工程分析」），重扫会无限替换。
//
// 匹配按 rune + EqualFold 做（原来是 ToLower 后按字节切）：某些 Unicode
// 字符小写化会改变字节长度，按字节 index 切会切坏原文。
func MechanicalRewrite(text string) (string, int) {
	if strings.TrimSpace(text) == "" {
		return text, 0
	}
	rs := []rune(text)
	replaced := 0
	for _, r := range rewriteRules {
		from, to := []rune(r.from), []rune(r.to)
		if len(from) == 0 {
			continue
		}
		out := make([]rune, 0, len(rs))
		pos := 0
		for {
			seg := rs[pos:]
			i := indexFold(seg, from)
			if i < 0 {
				out = append(out, seg...)
				break
			}
			// 原文本来就写成了目标词（如已经写了「逆向工程分析」）：
			// 整段保留并跳过去，否则会叠成「逆向工程分析工程分析」。
			if i+len(to) <= len(seg) && len(to) > 0 &&
				strings.EqualFold(string(seg[i:i+len(to)]), string(to)) {
				out = append(out, seg[:i+len(to)]...)
				pos += i + len(to)
				continue
			}
			out = append(out, seg[:i]...)
			out = append(out, to...)
			// 消费掉 from（即使 to 为空也前移，避免原地死循环）。
			pos += i + len(from)
			replaced++
		}
		rs = out
	}
	return string(rs), replaced
}

// indexFold 在 rs 里找 sub（忽略大小写），返回 rune 下标；找不到返回 -1。
func indexFold(rs, sub []rune) int {
	n := len(sub)
	if n == 0 || n > len(rs) {
		return -1
	}
	target := string(sub)
	for i := 0; i+n <= len(rs); i++ {
		if strings.EqualFold(string(rs[i:i+n]), target) {
			return i
		}
	}
	return -1
}

// MechanicalHit 报告文本是否命中任一机械规则（auto 档的触发条件）。
func MechanicalHit(text string) bool {
	low := strings.ToLower(text)
	for _, r := range rewriteRules {
		if strings.Contains(low, strings.ToLower(r.from)) {
			return true
		}
	}
	return false
}
