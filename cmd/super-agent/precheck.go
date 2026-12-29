package main

// 本文件是前置环节的「已核事实」（F2）：写任务书之前，把操作者原话里
// 能当场验证的具体引用在本地查一遍，结果作为【已核】交给任务书。
//
// 为什么要有这一步：执行环节拿到原话后总是从零开始摸——扫一遍目录才知道
// trash 有几条、curl 一次才知道站点通不通。这些事实在派单前本地就能查到，
// 查一次写进任务书，执行直接照着做，省的是整轮的工具调用与 token。
//
// 三条硬口径：
//  1. 0 token：全程本地动作（stat / 目录计数 / TCP dial / HTTP HEAD），不调模型；
//  2. 不编：查不到、失败、不确定的一律不写——写错事实比不写更坏，
//     执行会照着假事实做，还不报错；
//  3. 有预算：≤6 条、单条 ≤80 字、合计 ≤300 字、墙钟 ≤2.5s；
//     超了停止核查，已查到的照常写。
//
// safe 档不会被调用：调用点在 handleInner 的 prompt.Enabled(d.mode) 分支里。

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	precheckMaxFacts     = 6    // 最多几条事实
	precheckMaxFactLen   = 80   // 单条字数（超出截断加 …）
	precheckMaxTotal     = 300  // 合计字数
	precheckScanRunes    = 4000 // 只扫原话前 4000 字（长上下文块不查）
	precheckDeadline     = 2500 * time.Millisecond
	precheckMaxPaths     = 6 // 本任务最多 stat 几个路径
	precheckMaxURLs      = 2 // 最多 HEAD 几个 URL
	precheckMaxPorts     = 2 // 最多 dial 几个端口
	precheckNetTimeout   = 1200 * time.Millisecond
	precheckDialTimeout  = 800 * time.Millisecond
	precheckMaxReadBytes = 512 << 10 // 数行数只读 512KB 以内的文件
)

// precheckRoutePrefixes 是本地路由前缀，不是文件路径——出现在原话里时
// 不能拿去 stat，否则任务书里会冒出「路径 /audit 不存在」这种纯噪音。
var precheckRoutePrefixes = map[string]bool{
	"/audit": true, "/rea": true, "/graph": true,
	"/seo": true, "/ui": true, "/design": true,
	"/recall": true, "/skill": true,
}

// precheckDataNames 是数据目录下值得报个数的名字：原话里提到它们，
// 就把真实条目数写进【已核】（「trash 有 135 条」这类事实）。
var precheckDataNames = []string{"trash", "artifacts", "workspace", "sessions", "registry", "memory", "wiki"}

// precheckTextExt 是「行数有意义」的扩展名；其它类型只报字节数。
var precheckTextExt = map[string]bool{
	".md": true, ".txt": true, ".go": true, ".json": true, ".jsonl": true,
	".log": true, ".sh": true, ".py": true, ".yaml": true, ".yml": true,
	".conf": true, ".html": true, ".css": true, ".js": true, ".sql": true,
	".csv": true, ".tsv": true, ".toml": true, ".ini": true,
}

// precheckSeps 把原话里的中文标点/引号统一成空格，再按空白切 token。
var precheckSeps = strings.NewReplacer(
	"，", " ", "。", " ", "；", " ", "、", " ", "：", " ",
	"（", " ", "）", " ", "(", " ", ")", " ", "[", " ", "]", " ",
	"\"", " ", "'", " ", "`", " ", "“", " ", "”", " ", "‘", " ", "’", " ",
	"【", " ", "】", " ", "《", " ", "》", " ", "|", " ", "｜", " ",
	",", " ", ";", " ", "=", " ", "　", " ", "\n", " ", "\r", " ", "\t", " ",
)

// precheck 返回若干条「已核」事实（可能为空）。
func (d *daemon) precheck(cmdText string) []string {
	text := strings.TrimSpace(cmdText)
	if text == "" {
		return nil
	}
	if r := []rune(text); len(r) > precheckScanRunes {
		text = string(r[:precheckScanRunes])
	}
	start := time.Now()
	var facts []string
	total := 0
	seen := map[string]bool{}
	add := func(s string) bool {
		s = strings.TrimSpace(s)
		if s == "" || len(facts) >= precheckMaxFacts || seen[s] {
			return false
		}
		s = clipRunes(s, precheckMaxFactLen)
		if total+len([]rune(s)) > precheckMaxTotal {
			return false
		}
		seen[s] = true
		facts = append(facts, s)
		total += len([]rune(s))
		return true
	}

	paths, urls, ports := 0, 0, 0
	for _, tok := range strings.Fields(precheckSeps.Replace(text)) {
		if len(facts) >= precheckMaxFacts {
			break
		}
		tok = strings.TrimRight(tok, ".,;!?")
		switch {
		case strings.HasPrefix(tok, "http://"), strings.HasPrefix(tok, "https://"):
			if urls >= precheckMaxURLs || time.Since(start) > precheckDeadline {
				continue
			}
			urls++
			if f, ok := precheckHTTP(tok); ok {
				add(f)
			}
		case looksHostPort(tok):
			if ports >= precheckMaxPorts || time.Since(start) > precheckDeadline {
				continue
			}
			ports++
			if f, ok := precheckPort(tok); ok {
				add(f)
			}
		case looksLikePrecheckPath(tok):
			if paths >= precheckMaxPaths {
				continue
			}
			paths++
			if f, ok := precheckPath(tok); ok {
				add(f)
			}
		}
	}

	// 数据目录计数放在最后：路径类事实更具体，先把预算给它们。
	if d != nil {
		lower := strings.ToLower(text)
		for _, name := range precheckDataNames {
			if len(facts) >= precheckMaxFacts {
				break
			}
			if !strings.Contains(lower, name) {
				continue
			}
			if f, ok := d.checkDataEntry(name); ok {
				add(f)
			}
		}
	}
	return facts
}

// checkDataEntry 报一个数据子目录/文件的真实规模。
func (d *daemon) checkDataEntry(name string) (string, bool) {
	dir := d.dataDirOrEmpty()
	if dir == "" {
		return "", false
	}
	p := filepath.Join(dir, name)
	fi, err := os.Stat(p)
	if err != nil {
		return "", false
	}
	if fi.IsDir() {
		return fmt.Sprintf("data/%s 现有 %d 个条目", name, countEntries(p)), true
	}
	return fmt.Sprintf("data/%s 存在（%d 字节）", name, fi.Size()), true
}

// looksLikePrecheckPath 判 token 像不像用户指的本地路径：Unix 的 "/"、"./"、"~/"
// 开头，或平台绝对路径（Windows 的 C:\...、\\server\share）。
func looksLikePrecheckPath(tok string) bool {
	if strings.HasPrefix(tok, "/") || strings.HasPrefix(tok, "./") || strings.HasPrefix(tok, "~/") {
		return true
	}
	return filepath.IsAbs(tok)
}

// precheckPath 查一个路径：存在就报类型与规模，绝对路径不存在也报一声。
// 相对路径「不存在」不报——执行环节的工作目录未必是当前目录，报了就是假事实。
func precheckPath(tok string) (string, bool) {
	if precheckRoutePrefixes[tok] {
		return "", false
	}
	abs := tok
	if strings.HasPrefix(tok, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		abs = filepath.Join(home, tok[2:])
	} else if !filepath.IsAbs(tok) {
		wd, err := os.Getwd()
		if err != nil {
			return "", false
		}
		abs = filepath.Join(wd, tok)
	}
	fi, err := os.Stat(abs)
	if err != nil {
		if filepath.IsAbs(tok) && pathWorthReporting(tok) {
			return "路径 " + tok + " 不存在", true
		}
		return "", false
	}
	if fi.IsDir() {
		return fmt.Sprintf("目录 %s 存在（%d 个条目）", tok, countEntries(abs)), true
	}
	meta := fmt.Sprintf("%d 字节", fi.Size())
	if n, ok := countLines(abs); ok {
		meta = fmt.Sprintf("%d 行，%s", n, meta)
	}
	return "路径 " + tok + " 存在（" + meta + "）", true
}

// pathWorthReporting 判「不存在的绝对路径值不值得报」：
// 有两个以上层级、或带扩展名，才像用户指的实体文件；/tmp 这种单层目录不报。
func pathWorthReporting(p string) bool {
	if strings.Count(p, "/")+strings.Count(p, "\\") >= 2 {
		return true
	}
	ext := filepath.Ext(p)
	return ext != "" && len(ext) <= 6
}

// precheckPort 试连一个 host:port（只建连、不发数据）。
func precheckPort(hostport string) (string, bool) {
	conn, err := net.DialTimeout("tcp", hostport, precheckDialTimeout)
	if err != nil {
		return "端口 " + hostport + " 从本机连不上", true
	}
	_ = conn.Close()
	return "端口 " + hostport + " 可连通", true
}

// precheckHTTP 发一次 HEAD，报状态码（不取正文，避免把整页读进来）。
func precheckHTTP(raw string) (string, bool) {
	req, err := http.NewRequest(http.MethodHead, raw, nil)
	if err != nil {
		return "", false
	}
	req.Header.Set("User-Agent", "007-precheck/1")
	resp, err := (&http.Client{Timeout: precheckNetTimeout}).Do(req)
	if err != nil {
		return "URL " + raw + " 请求失败（" + clipRunes(err.Error(), 40) + "）", true
	}
	defer func() { _ = resp.Body.Close() }()
	return fmt.Sprintf("URL %s 返回 HTTP %d", raw, resp.StatusCode), true
}

// looksHostPort 判 token 是不是 host:port（时间 10:30、比例 3:1 都不算）。
func looksHostPort(tok string) bool {
	i := strings.LastIndex(tok, ":")
	if i <= 0 || i >= len(tok)-1 {
		return false
	}
	host, port := tok[:i], tok[i+1:]
	if strings.Contains(host, ":") || strings.Contains(host, "/") {
		return false
	}
	if len(port) < 2 || len(port) > 5 {
		return false
	}
	for _, c := range port {
		if c < '0' || c > '9' {
			return false
		}
	}
	if strings.HasPrefix(strings.ToLower(host), "http") {
		return false
	}
	// host 必须有「点」或有字母：纯数字短串是时间/比例，不是主机。
	return strings.Contains(host, ".") || hasLetter(host)
}

func hasLetter(s string) bool {
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			return true
		}
	}
	return false
}

// countEntries 数目录下一层条目数（失败返回 0，事实里就不写个数）。
func countEntries(dir string) int {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	return len(ents)
}

// countLines 数文本文件行数；二进制或超大文件返回 ok=false（只报字节数）。
func countLines(p string) (int, bool) {
	if !precheckTextExt[strings.ToLower(filepath.Ext(p))] {
		return 0, false
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Size() > precheckMaxReadBytes {
		return 0, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return 0, false
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return 0, false
	}
	n := bytes.Count(data, []byte{'\n'})
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	return n, true
}

// clipRunes 按字符截断（中文不从字节中间劈开），超长加省略号。
func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
