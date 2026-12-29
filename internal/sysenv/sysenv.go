// Package sysenv 统一处理跨平台环境变量 / PATH / 工具名的大小写差异。
//
// 背景（2026-12-27 生产事故）：Windows 服务进程的环境块里系统 PATH 的键名是
// 混合大小写 "Path"，而旧 executor.checkEnv 用 "PATH=" 做区分大小写匹配，导致
// 所有工具在启动前就被判「缺 PATH」。Windows 环境变量名本身不区分大小写，
// 所以这里提供：
//   - Lookup：精确优先，找不到再做大小写不敏感的唯一回退（全平台可用）；
//   - Set/PrependPath：Windows 去重避免 Path/PATH 双份；Unix 保持精确键语义，
//     需要传给子进程的 PATH 统一用大写规范键；
//   - EnsureBasics/PrepareRuntimeEnv：PATH 真缺失时用系统默认兜底，Windows
//     USERPROFILE 缺失时从 HOME 或 HOMEDRIVE+HOMEPATH 回退；
//   - ResolveExistingPath：只读场景下的「精确优先 + 唯一大小写变体」路径回退，
//     有多个候选时明确报歧义（绝不瞎猜）。
package sysenv

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// SplitKV 把 "KEY=VALUE" 拆成 key / value；没有 '=' 或 key 为空返回 ok=false。
func SplitKV(kv string) (key, val string, ok bool) {
	i := strings.IndexByte(kv, '=')
	if i <= 0 {
		return "", "", false
	}
	return kv[:i], kv[i+1:], true
}

// Lookup 在 env 中按 key 查找值：精确同名优先；找不到再按大小写不敏感匹配。
// 若同时存在多个不同大小写变体，优先全大写键名（如 PATH），否则取第一个。
// env 为 nil 时使用 os.Environ()。
func Lookup(env []string, key string) (value, actualKey string, ok bool) {
	if env == nil {
		env = os.Environ()
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return "", "", false
	}
	// 1) 精确匹配优先（Unix 下 PATH 与 Path 是两个变量，必须尊重精确语义）。
	for _, kv := range env {
		k, v, ok2 := SplitKV(kv)
		if !ok2 {
			continue
		}
		if k == key {
			return v, k, true
		}
	}
	// 2) 大小写不敏感回退：优先全大写变体，其次第一个匹配。
	upperKey := strings.ToUpper(key)
	var firstK, firstV string
	found := false
	for _, kv := range env {
		k, v, ok2 := SplitKV(kv)
		if !ok2 || !strings.EqualFold(k, key) {
			continue
		}
		if k == upperKey {
			return v, k, true
		}
		if !found {
			firstK, firstV, found = k, v, true
		}
	}
	if found {
		return firstV, firstK, true
	}
	return "", "", false
}

// HasNonEmpty 判断 env 中是否存在 key（大小写不敏感）且值非空白。
func HasNonEmpty(env []string, key string) bool {
	v, _, ok := Lookup(env, key)
	return ok && strings.TrimSpace(v) != ""
}

// Set 写入/替换 key=val。
//   - Windows：大小写不敏感，删除所有同名变体后只写一个 key=val（避免 Path/PATH 双份）；
//   - 非 Windows：只替换精确同名键，其他大小写变量原样保留。
func Set(env []string, key, val, goos string) []string {
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		k, _, ok := SplitKV(kv)
		if !ok {
			out = append(out, kv)
			continue
		}
		match := k == key
		if goos == "windows" {
			match = strings.EqualFold(k, key)
		}
		if match {
			if !replaced {
				out = append(out, key+"="+val)
				replaced = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, key+"="+val)
	}
	return out
}

// Unset 删除 key；Windows 下大小写不敏感删除所有变体。
func Unset(env []string, key, goos string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, ok := SplitKV(kv)
		if !ok {
			out = append(out, kv)
			continue
		}
		match := k == key
		if goos == "windows" {
			match = strings.EqualFold(k, key)
		}
		if !match {
			out = append(out, kv)
		}
	}
	return out
}

// PathSeparator 返回平台 PATH 分隔符。
func PathSeparator(goos string) string {
	if goos == "windows" {
		return ";"
	}
	return ":"
}

// PathList 返回 PATH 拆分后的非空目录列表。
func PathList(env []string, goos string) []string {
	v, _, ok := Lookup(env, "PATH")
	if !ok || strings.TrimSpace(v) == "" {
		return nil
	}
	sep := PathSeparator(goos)
	parts := strings.Split(v, sep)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func samePathEntry(a, b, goos string) bool {
	a = strings.TrimRight(strings.TrimSpace(a), `/\`)
	b = strings.TrimRight(strings.TrimSpace(b), `/\`)
	if a == b {
		return true
	}
	if goos == "windows" {
		return strings.EqualFold(a, b)
	}
	return false
}

// PrependPath 把 dirs 依次插到 PATH 最前（已存在的条目移到最前并去重），
// 返回新 env；Windows 下 PATH 键写回为规范大写 "PATH"（Windows 不区分大小写）。
func PrependPath(env []string, dirs []string, goos string) []string {
	existing := PathList(env, goos)
	merged := make([]string, 0, len(dirs)+len(existing))
	seen := make([]string, 0, len(dirs)+len(existing))
	add := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" {
			return
		}
		for _, s := range seen {
			if samePathEntry(s, d, goos) {
				return
			}
		}
		seen = append(seen, d)
		merged = append(merged, d)
	}
	for _, d := range dirs {
		add(d)
	}
	for _, d := range existing {
		add(d)
	}
	return Set(env, "PATH", strings.Join(merged, PathSeparator(goos)), goos)
}

// DefaultPath 返回系统默认 PATH（作为 PATH 真缺失/为空时的兜底）。
func DefaultPath(env []string, goos string) string {
	if goos == "windows" {
		sysRoot, _, ok := Lookup(env, "SystemRoot")
		if !ok || strings.TrimSpace(sysRoot) == "" {
			sysRoot = `C:\Windows`
		}
		sysRoot = strings.TrimRight(sysRoot, `\/`)
		return strings.Join([]string{
			sysRoot + `\System32`,
			sysRoot,
			sysRoot + `\System32\Wbem`,
			sysRoot + `\System32\WindowsPowerShell\v1.0`,
		}, ";")
	}
	return "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
}

// EnsureBasics 补齐运行所需的基础环境变量（不改已有值）：
//   - PATH 缺失/为空白 → 写入平台默认 PATH；
//   - Windows USERPROFILE 缺失 → 依次尝试 HOME、HOMEDRIVE+HOMEPATH。
func EnsureBasics(env []string, goos string) []string {
	if env == nil {
		env = os.Environ()
	}
	out := append([]string(nil), env...)
	if !HasNonEmpty(out, "PATH") {
		out = Set(out, "PATH", DefaultPath(out, goos), goos)
	} else if _, key, _ := Lookup(out, "PATH"); key != "PATH" && goos != "windows" {
		// Unix：子进程（bash/coreutils）只认大写 PATH；若只找到小写/混合大小写变体，
		// 以它的值补一个规范 PATH（保留原变量不动）。
		if v, _, _ := Lookup(out, "PATH"); strings.TrimSpace(v) != "" {
			out = Set(out, "PATH", v, goos)
		}
	}
	if goos == "windows" && !HasNonEmpty(out, "USERPROFILE") {
		if home, _, ok := Lookup(out, "HOME"); ok && strings.TrimSpace(home) != "" {
			out = Set(out, "USERPROFILE", strings.TrimSpace(home), goos)
		} else {
			drive, _, ok1 := Lookup(out, "HOMEDRIVE")
			path, _, ok2 := Lookup(out, "HOMEPATH")
			if ok1 && ok2 && strings.TrimSpace(drive) != "" && strings.TrimSpace(path) != "" {
				out = Set(out, "USERPROFILE", strings.TrimRight(strings.TrimSpace(drive), `\/`)+"\\"+strings.TrimLeft(strings.TrimSpace(path), `\/`), goos)
			}
		}
	}
	return out
}

// PrepareRuntimeEnv 构造子进程环境：EnsureBasics + 把 managedDirs 插到 PATH 最前。
func PrepareRuntimeEnv(base []string, managedDirs []string, goos string) []string {
	if base == nil {
		base = os.Environ()
	}
	env := EnsureBasics(base, goos)
	if len(managedDirs) > 0 {
		env = PrependPath(env, managedDirs, goos)
	}
	return env
}

// EnsureProcessBasics 把 EnsureBasics 的结果写回当前进程环境；返回是否做过兜底修正。
func EnsureProcessBasics(goos string) bool {
	before := os.Environ()
	after := EnsureBasics(before, goos)
	changed := false
	// 只需比较 PATH / USERPROFILE 是否被补齐。
	if !HasNonEmpty(before, "PATH") {
		if v, _, ok := Lookup(after, "PATH"); ok && v != "" {
			_ = os.Setenv("PATH", v)
			changed = true
		}
	}
	if goos == "windows" && !HasNonEmpty(before, "USERPROFILE") {
		if v, _, ok := Lookup(after, "USERPROFILE"); ok && v != "" {
			_ = os.Setenv("USERPROFILE", v)
			changed = true
		}
	}
	return changed
}

// NormalizeToolName 统一工具名/组件名：去空白 + 转小写（007 自有命名空间大小写不敏感）。
func NormalizeToolName(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// ResolveExistingPath 只读路径解析：精确存在优先；不存在时逐段做大小写不敏感的
// 唯一变体匹配；同一段有多个候选直接报歧义错误（不会乱选）。找不到时返回原路径。
// 仅用于已存在文件的读取/列举/编辑旧路径；新建写入保持精确路径。
func ResolveExistingPath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return path, nil
	}
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	clean := filepath.Clean(path)
	volume := filepath.VolumeName(clean)
	rest := strings.TrimPrefix(clean, volume)
	sep := string(os.PathSeparator)
	abs := filepath.IsAbs(clean)
	rest = strings.TrimPrefix(rest, sep)
	parts := strings.Split(rest, sep)
	var cur string
	if abs {
		cur = volume + sep
	} else {
		cur = "."
	}
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			cur = filepath.Join(cur, part)
			continue
		}
		candidate := filepath.Join(cur, part)
		if _, err := os.Lstat(candidate); err == nil {
			cur = candidate
			continue
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			return path, nil
		}
		var matches []string
		for _, e := range entries {
			if strings.EqualFold(e.Name(), part) {
				matches = append(matches, e.Name())
			}
		}
		switch len(matches) {
		case 0:
			return path, nil
		case 1:
			cur = filepath.Join(cur, matches[0])
		default:
			return "", fmt.Errorf("路径大小写不唯一：%s 下有多个候选 %v，请用准确大小写", filepath.Join(cur, part), matches)
		}
	}
	if _, err := os.Lstat(cur); err == nil {
		return cur, nil
	}
	return path, nil
}

// RuntimeGOOS 便于调用方省略 runtime 导入。
func RuntimeGOOS() string { return runtime.GOOS }
