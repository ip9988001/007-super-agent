package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"007-super-agent/internal/registry"
)

// inspectView 提供只读清单：工具 / skills / capabilities。
type inspectView struct {
	reg  *registry.Registry
	root string // 项目根（含 tools/skills、tools/capabilities）
}

// Tools 按分类返回工具清单（只读，来自 registry）。
func (v *inspectView) Tools() any {
	if v == nil || v.reg == nil {
		return nil
	}
	out := make([]map[string]any, 0, 128)
	for _, cat := range registry.Categories() {
		for _, e := range v.reg.EntriesByCategory(cat) {
			out = append(out, map[string]any{
				"tool_id":     e.ToolID,
				"category":    e.Category,
				"subcategory": e.Subcategory,
				"call_type":   e.CallType,
				"available":   e.Available,
				"one_liner":   e.OneLiner,
				"entry_point": e.EntryPoint,
			})
		}
	}
	return out
}

// Skills 扫描 tools/skills/*/SKILL.md，读 YAML frontmatter 的 name/description。
func (v *inspectView) Skills() any {
	if v == nil {
		return nil
	}
	dir := filepath.Join(v.root, "tools", "skills")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name(), "SKILL.md")
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		name, desc := skillFrontmatter(string(data))
		if name == "" {
			name = e.Name()
		}
		out = append(out, map[string]any{
			"name":        name,
			"dir":         e.Name(),
			"description": desc,
			"has_skill":   true,
		})
	}
	return out
}

// skillFrontmatter 取 SKILL.md 开头 `---` 块里的 name / description。
func skillFrontmatter(s string) (name, desc string) {
	lines := strings.Split(s, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", ""
	}
	for _, ln := range lines[1:] {
		t := strings.TrimSpace(ln)
		if t == "---" {
			break
		}
		if strings.HasPrefix(t, "name:") {
			name = strings.TrimSpace(strings.TrimPrefix(t, "name:"))
		}
		if strings.HasPrefix(t, "description:") {
			desc = strings.TrimSpace(strings.TrimPrefix(t, "description:"))
		}
	}
	return name, desc
}

// Capabilities 扫描 tools/capabilities/<分类>/*.md。
func (v *inspectView) Capabilities() any {
	if v == nil {
		return nil
	}
	root := filepath.Join(v.root, "tools", "capabilities")
	cats, err := os.ReadDir(root)
	if err != nil {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, 64)
	for _, c := range cats {
		if !c.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, c.Name()))
		if err != nil {
			continue
		}
		items := make([]map[string]string, 0, len(files))
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".md") {
				continue
			}
			items = append(items, map[string]string{
				"file":  f.Name(),
				"title": strings.TrimSuffix(f.Name(), ".md"),
			})
		}
		out = append(out, map[string]any{"category": c.Name(), "items": items})
	}
	return out
}

var envKeyRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]{2,63}$`)

// readEnvKeys 读 .env 的所有键（只读，不含值）。
func readEnvKeys(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var keys []string
	for _, ln := range strings.Split(string(data), "\n") {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if i := strings.Index(t, "="); i > 0 {
			k := t[:i]
			if envKeyRe.MatchString(k) {
				keys = append(keys, k)
			}
		}
	}
	return keys
}
