// Package registrysync 是工具注册表的自动同步：脚本扫描 + 脚本探针 +
// LLM 分类/描述 + 脚本校验落库。全程无人工。
package registrysync

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"007-super-agent/internal/llm"
	"007-super-agent/internal/registry"
)

// Options 是一次同步的参数。
type Options struct {
	DataDir string // data 目录（registry.json / index/L3 都在下面）
	Only    string // 只处理某大类；空=全部
	Dry     bool   // 只打印，不写库
	Missing bool   // 只处理 when_to_use 为空的条目
	Scan    bool   // 扫描新工具（打印候选）
	Auto    bool   // scan 时自动注册候选（探针 + LLM + AddEntry）
	Limit   int    // auto 处理的候选上限（默认 20）
}

type llmOut struct {
	Category    string  `json:"category"`
	Subcategory string  `json:"subcategory"`
	WhenToUse   string  `json:"when_to_use"`
	OneLiner    string  `json:"one_liner_en"`
	IsTool      bool    `json:"is_tool"`
	Confidence  float64 `json:"confidence"`
}

// Run 执行一次同步；返回处理条数。
func Run(opts Options, lc *llm.Client) (int, error) {
	reg, err := registry.Load(opts.DataDir)
	if err != nil {
		return 0, fmt.Errorf("load registry: %w", err)
	}
	if opts.Scan {
		cands := scanTools(reg)
		if opts.Limit <= 0 || opts.Limit > 100 {
			opts.Limit = 20
		}
		if len(cands) > opts.Limit {
			cands = cands[:opts.Limit]
		}
		log.Printf("scan: %d 个候选新工具", len(cands))
		if !opts.Auto {
			for _, c := range cands {
				fmt.Printf("NEW %-28s %s | %s\n", c.Name, c.Path, c.Version)
			}
			return 0, nil
		}
		return autoRegister(reg, cands, opts, lc)
	}
	if opts.Only == "" {
		opts.Only = ""
	}
	cats := []string{"fetch", "code", "security", "seo", "design", "runtime", "media", "ops", "memory"}
	if opts.Only != "" {
		cats = []string{opts.Only}
	}
	updated := 0
	for _, cat := range cats {
		entries := reg.EntriesByCategory(cat)
		for _, pe := range entries {
			e := *pe
			if opts.Missing && strings.TrimSpace(e.WhenToUse) != "" {
				continue
			}
			md := readSource(opts.DataDir, e)
			if md == "" {
				continue
			}
			out, err := classify(lc, e, md, reg)
			if err != nil {
				log.Printf("skip %s: %v", e.ToolID, err)
				continue
			}
			// missing 模式：目标是把空场景补齐，低置信也写（用 LLM 结果或兜底），
			// 只有非 missing 的批量重写才按 0.8 阈值拦截覆盖。
			if opts.Missing && out.Confidence < 0.8 {
				if strings.TrimSpace(out.WhenToUse) == "" {
					out.WhenToUse = fallbackWhen(e)
				}
			}
			fmt.Printf("%-32s when=%-28s sub=%-10s conf=%.2f\n", e.ToolID, out.WhenToUse, out.Subcategory, out.Confidence)
			if opts.Dry || out.Confidence < 0.8 && !opts.Missing {
				continue
			}
			next := e
			next.WhenToUse = truncate(out.WhenToUse, 60)
			if strings.TrimSpace(out.OneLiner) != "" {
				next.OneLiner = truncate(out.OneLiner, 200)
			}
			if out.Subcategory != "" {
				next.Subcategory = out.Subcategory
			}
			if err := reg.UpdateEntry(next); err != nil {
				log.Printf("update %s: %v", e.ToolID, err)
				continue
			}
			updated++
		}
	}
	log.Printf("registry-sync done: updated=%d", updated)
	return updated, nil
}

// Candidate 是一个扫描到的新工具。
type Candidate struct {
	Name    string
	Path    string
	Version string
}

// scanTools 扫 PATH//opt/本地 bin，返回 registry 里没有的可执行文件。
func scanTools(reg *registry.Registry) []Candidate {
	known := map[string]bool{}
	for _, e := range reg.AllEntries() {
		known[e.ToolID] = true
		known[strings.ToLower(filepath.Base(e.EntryPoint))] = true
		for _, p := range strings.Fields(e.EntryPoint) {
			known[strings.ToLower(filepath.Base(p))] = true
		}
	}
	// 只扫"装工具"的目录：/usr/bin、/bin、/sbin 是系统自带命令区，
	// 候选几百个且基本都是 coreutils/系统工具，跳过能大幅降噪。
	dirs := []string{"/usr/local/bin", "/root/.local/bin"}
	// /opt 只扫一层 bin 目录（camoufox/ghidra 这类），不递归整个 /opt。
	if sub, err := os.ReadDir("/opt"); err == nil {
		for _, d := range sub {
			if d.IsDir() {
				dirs = append(dirs, filepath.Join("/opt", d.Name(), "bin"))
			}
		}
	}
	// pipx / npm 全局 bin（用户装的 CLI 常落在这）。
	if sub, err := os.ReadDir("/root/.local/pipx/venvs"); err == nil {
		for _, d := range sub {
			if d.IsDir() {
				dirs = append(dirs, filepath.Join("/root/.local/pipx/venvs", d.Name(), "bin"))
			}
		}
	}
	dirs = append(dirs, "/usr/local/lib/node_modules/.bin", "/root/.npm-global/bin")
	// coreutils/基础命令黑名单：不是"能力型工具"，扫到也不注册。
	skip := map[string]bool{"[": true, "test": true, "true": true, "false": true, "echo": true,
		"printf": true, "date": true, "ls": true, "cat": true, "cp": true, "mv": true, "rm": true,
		"ln": true, "dd": true, "df": true, "du": true, "ps": true, "kill": true, "sleep": true,
		"head": true, "tail": true, "cut": true, "tr": true, "sed": true, "awk": true, "grep": true,
		"sort": true, "uniq": true, "wc": true, "find": true, "xargs": true, "tee": true, "env": true}
	seen := map[string]bool{}
	var paths []string
	for _, d := range dirs {
		if !strings.HasPrefix(d, "/") {
			continue
		}
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			name := strings.ToLower(ent.Name())
			if known[name] || seen[name] || skip[name] {
				continue
			}
			full := filepath.Join(d, ent.Name())
			fi, err := os.Stat(full)
			if err != nil || fi.Mode()&0o111 == 0 {
				continue
			}
			seen[name] = true
			paths = append(paths, full)
		}
	}
	// 并发探针（8 路，单次 1.2s 超时），避免交互式程序把扫描拖死。
	type probe struct {
		path string
		ver  string
	}
	ch := make(chan probe, len(paths))
	sem := make(chan struct{}, 8)
	for _, p := range paths {
		go func(path string) {
			sem <- struct{}{}
			defer func() { <-sem }()
			ch <- probe{path: path, ver: probeVersion(path)}
		}(p)
	}
	var out []Candidate
	for range paths {
		pr := <-ch
		if pr.ver == "" {
			continue
		}
		out = append(out, Candidate{Name: filepath.Base(pr.path), Path: pr.path, Version: pr.ver})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// autoRegister 对候选跑探针 + LLM 分类，自动注册（risk=high 只记录不生效）。
func autoRegister(reg *registry.Registry, cands []Candidate, opts Options, lc *llm.Client) (int, error) {
	added := 0
	for _, c := range cands {
		help := probeHelp(c.Path)
		if help == "" {
			continue
		}
		entry := registry.Entry{
			ToolID:     "auto-" + sanitizeID(c.Name),
			EntryPoint: c.Path,
			CallType:   "cli",
			Available:  true,
			OneLiner:   truncate(c.Name+" "+c.Version, 200),
			SourceFile: "auto-scan:" + c.Path,
		}
		out, err := classifyRaw(lc, entry, c.Name+"\n"+c.Version+"\n"+help, reg)
		if err != nil {
			log.Printf("auto %s: %v", c.Name, err)
			continue
		}
		if !out.IsTool {
			log.Printf("auto %s: 非能力型工具，跳过", c.Name)
			continue
		}
		entry.Category = out.Category
		entry.OutputContract = "stdout 输出处理结果，exit 0 为成功，非 0 为失败"
		// 子类白名单：非法/为空时回退该大类第一个子类（validateEntry 要求非空）。
		validSub := ""
		subs := reg.SubcategoriesOf(out.Category)
		for _, sub := range subs {
			if sub.ID == out.Subcategory {
				validSub = out.Subcategory
				break
			}
		}
		if validSub == "" && len(subs) > 0 {
			validSub = subs[0].ID
		}
		entry.Subcategory = validSub
		entry.WhenToUse = truncate(out.WhenToUse, 60)
		if strings.TrimSpace(out.OneLiner) != "" {
			entry.OneLiner = truncate(out.OneLiner, 200)
		}
		if out.Confidence < 0.8 {
			log.Printf("auto %s: 置信度低 %.2f，跳过", c.Name, out.Confidence)
			continue
		}
		if opts.Dry {
			fmt.Printf("AUTO %-28s %s/%s when=%s\n", entry.ToolID, entry.Category, entry.Subcategory, entry.WhenToUse)
			continue
		}
		if err := reg.AddEntry(entry); err != nil {
			log.Printf("auto %s: 注册失败 %v", c.Name, err)
			continue
		}
		added++
	}
	log.Printf("auto-register done: added=%d", added)
	return added, nil
}

func sanitizeID(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func probeVersion(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	// WaitDelay 强制关闭管道：有些工具 fork 子进程后子进程持有 stdout，
	// 不设它 Wait 会一直等（scan 卡死的根因）。
	cmd.WaitDelay = 2 * time.Second
	out, _ := cmd.Output()
	return truncate(strings.TrimSpace(string(out)), 80)
}

func probeHelp(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--help")
	cmd.WaitDelay = 2 * time.Second
	out, _ := cmd.Output()
	return truncate(string(out), 3000)
}

// readSource 优先 capabilities md，回退自动生成的 L3。
func readSource(dataDir string, e registry.Entry) string {
	src := strings.TrimPrefix(e.SourceFile, "CAPABILITIES/")
	if src != "" && !strings.HasPrefix(src, "forge:") && !strings.HasPrefix(src, "auto-scan:") {
		root := filepath.Join(filepath.Dir(dataDir), "tools", "capabilities")
		if data, err := os.ReadFile(filepath.Join(root, src)); err == nil {
			return string(data)
		}
	}
	if data, err := os.ReadFile(filepath.Join(dataDir, "index", "L3", e.ToolID+".md")); err == nil {
		return string(data)
	}
	return ""
}

func classify(lc *llm.Client, e registry.Entry, md string, reg *registry.Registry) (llmOut, error) {
	return classifyRaw(lc, e, md, reg)
}

func classifyRaw(lc *llm.Client, e registry.Entry, md string, reg *registry.Registry) (llmOut, error) {
	if lc == nil {
		return llmOut{}, fmt.Errorf("llm client 未注入")
	}
	var subs []string
	for _, s := range reg.SubcategoriesOf(e.Category) {
		subs = append(subs, s.ID)
	}
	cats := []string{"fetch", "code", "security", "seo", "design", "runtime", "media", "ops", "memory"}
	prompt := fmt.Sprintf(`你是工具注册表的分拣员。根据下面的工具文档，输出严格 JSON（不要围栏）：
{"is_tool":true/false（是否是"能力型工具"：能完成一类任务；coreutils 小命令、系统守护进程、一次性二进制填 false）,
 "category":"<%s 之一>","subcategory":"<%s 之一，必须从清单选>","when_to_use":"≤40字中文，什么任务用它","one_liner_en":"≤120字符英文一句话","confidence":0.0-1.0}

工具：%s
文档：
%s`, strings.Join(cats, "/"), strings.Join(subs, "/"), e.ToolID, truncate(md, 1800))

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	reply, _, err := lc.ChatTask(ctx, []llm.Message{{Role: "user", Content: prompt}}, "registry-sync")
	if err != nil {
		return llmOut{}, err
	}
	reply = strings.TrimSpace(reply)
	if i := strings.Index(reply, "{"); i >= 0 {
		if j := strings.LastIndex(reply, "}"); j > i {
			reply = reply[i : j+1]
		}
	}
	var out llmOut
	if err := json.Unmarshal([]byte(reply), &out); err != nil {
		return llmOut{}, fmt.Errorf("解析 JSON 失败: %w", err)
	}
	if out.Category == "" || e.Category != "" {
		if e.Category != "" {
			out.Category = e.Category
		}
	}
	return out, nil
}

// fallbackWhen 是兜底场景：LLM 给不出时，用 one_liner 首句截断，保证 100% 覆盖。
func fallbackWhen(e registry.Entry) string {
	s := strings.TrimSpace(e.OneLiner)
	if s == "" {
		s = e.ToolID
	}
	r := []rune(s)
	if len(r) > 40 {
		s = string(r[:40]) + "…"
	}
	return "用于" + s
}

func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}
