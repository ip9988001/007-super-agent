package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// settingsView 管可编辑配置（白名单）：读时掩码，写时备份+校验+回滚。
// 只允许改 key / model / timeout；BASE_URL 等一律不许改（防劫持）。
type settingsView struct {
	envPath string
	mu      sync.Mutex
}

var settingsAllowed = map[string]bool{
	"DEEPSEEK_API_KEY": true,
	"WORKER_MODEL":     true,
	"TIMEOUT_SEC":      true,
}

var modelRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// SettingsItem 是给页面的一条配置。
type SettingsItem struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Masked bool   `json:"masked"`
}

// Get 返回白名单配置（key 掩码，只露后 4 位）。
func (v *settingsView) Get() any {
	v.mu.Lock()
	defer v.mu.Unlock()
	cur := v.load()
	order := []string{"DEEPSEEK_API_KEY", "WORKER_MODEL", "TIMEOUT_SEC"}
	out := make([]SettingsItem, 0, len(order))
	for _, k := range order {
		val := cur[k]
		item := SettingsItem{Key: k, Value: val}
		if k == "DEEPSEEK_API_KEY" {
			item.Masked = true
			item.Value = maskKey(val)
		}
		out = append(out, item)
	}
	return map[string]any{"items": out, "env": v.envPath}
}

// Save 校验并写入白名单字段；返回需要重启的提示。
func (v *settingsView) Save(patch map[string]string) (map[string]any, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(patch) == 0 {
		return nil, fmt.Errorf("settings: 没有要改的字段")
	}
	// 目标目录可能还不存在（Windows 首次保存 %ProgramData%\super-agent\.env 时常见）。
	if err := os.MkdirAll(filepath.Dir(v.envPath), 0o700); err != nil {
		return nil, fmt.Errorf("settings: 建配置目录失败: %w", err)
	}
	for k, val := range patch {
		if !settingsAllowed[k] {
			return nil, fmt.Errorf("settings: 不允许修改 %s", k)
		}
		val = strings.TrimSpace(val)
		if err := validateSetting(k, val); err != nil {
			return nil, err
		}
		patch[k] = val
	}
	orig, err := os.ReadFile(v.envPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("settings: 读 .env 失败: %w", err)
	}
	backup := fmt.Sprintf("%s.bak-%s", v.envPath, time.Now().Format("20060102-150405"))
	if len(orig) > 0 {
		if err := os.WriteFile(backup, orig, 0o600); err != nil {
			return nil, fmt.Errorf("settings: 备份失败: %w", err)
		}
	}
	next := applyPatch(string(orig), patch)
	tmp := v.envPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(next), 0o600); err != nil {
		return nil, fmt.Errorf("settings: 写临时文件失败: %w", err)
	}
	if err := os.Rename(tmp, v.envPath); err != nil {
		_ = os.Remove(tmp)
		if len(orig) > 0 {
			_ = os.WriteFile(v.envPath, orig, 0o600)
		}
		return nil, fmt.Errorf("settings: 落盘失败（已回滚）: %w", err)
	}
	return map[string]any{
		"ok":               true,
		"saved":            keysOf(patch),
		"backup":           filepath.Base(backup),
		"restart_required": true,
		"hint":             "已保存；点「重启服务」后生效（有任务在跑时会被拒绝）",
	}, nil
}

func validateSetting(k, val string) error {
	switch k {
	case "DEEPSEEK_API_KEY":
		if len(val) < 8 || strings.ContainsAny(val, " \t\r\n\"'") {
			return fmt.Errorf("settings: DEEPSEEK_API_KEY 格式不对（至少 8 位、不含空白/引号）")
		}
	case "WORKER_MODEL":
		if !modelRe.MatchString(val) {
			return fmt.Errorf("settings: WORKER_MODEL 只允许小写字母/数字/._-")
		}
	case "TIMEOUT_SEC":
		n, err := strconv.Atoi(val)
		if err != nil || n < 1 || n > 3600 {
			return fmt.Errorf("settings: TIMEOUT_SEC 必须是 1–3600 的整数")
		}
	}
	return nil
}

func maskKey(s string) string {
	r := []rune(s)
	if len(r) <= 4 {
		if len(r) == 0 {
			return ""
		}
		return "****"
	}
	return "****" + string(r[len(r)-4:])
}

func (v *settingsView) load() map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(v.envPath)
	if err != nil {
		return out
	}
	for _, ln := range strings.Split(string(data), "\n") {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if i := strings.Index(t, "="); i > 0 {
			out[t[:i]] = t[i+1:]
		}
	}
	return out
}

// applyPatch 按行替换已有键，新键追加到末尾；保留注释与顺序。
func applyPatch(text string, patch map[string]string) string {
	lines := strings.Split(text, "\n")
	seen := map[string]bool{}
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		j := strings.Index(t, "=")
		if j <= 0 {
			continue
		}
		k := t[:j]
		if val, ok := patch[k]; ok {
			lines[i] = k + "=" + val
			seen[k] = true
		}
	}
	var add []string
	for k, val := range patch {
		if !seen[k] {
			add = append(add, k+"="+val)
		}
	}
	if len(add) > 0 {
		body := strings.TrimRight(strings.Join(lines, "\n"), "\n")
		body += "\n" + strings.Join(add, "\n") + "\n"
		return body
	}
	return strings.Join(lines, "\n")
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
