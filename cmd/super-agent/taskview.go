package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"007-super-agent/internal/ledger"
)

// taskIDRe 校验 task_id：只允许安全字符，杜绝路径穿越（artifacts/<task_id>）。
var taskIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,199}$`)

// taskView 给 gateway 提供任务级的只读视图（步骤、产物文件）。
type taskView struct {
	led     *ledger.Ledger
	dataDir string
}

// Steps 返回该任务的工具步骤（execution_ledger 正序 + 真实 step 文件名）。
func (v *taskView) Steps(taskID string) any {
	if v == nil || v.led == nil || !taskIDRe.MatchString(taskID) {
		return nil
	}
	execs, err := v.led.ListExecutions(taskID, 200)
	if err != nil {
		return nil
	}
	// ListExecutions 是 id DESC；翻成时间正序，与 step 文件升序一一对应。
	for i, j := 0, len(execs)-1; i < j; i, j = i+1, j-1 {
		execs[i], execs[j] = execs[j], execs[i]
	}
	files := v.stepFiles(taskID)
	steps := make([]map[string]any, 0, len(execs))
	for i, e := range execs {
		sf := ""
		if i < len(files) {
			sf = files[i]
		}
		steps = append(steps, map[string]any{
			"tool_id":       e.ToolID,
			"exit_code":     e.ExitCode,
			"status":        e.Status,
			"command":       truncateText(e.Command, 200),
			"err_head":      truncateText(e.ErrHead, 200),
			"duration_ms":   e.DurationMs,
			"ts":            e.TS,
			"artifact_path": e.ArtifactPath,
			"step_file":     sf,
		})
	}
	return steps
}

// stepFiles 列出 artifacts/<task>/step-*.txt，按数字序号升序。
func (v *taskView) stepFiles(taskID string) []string {
	dir := filepath.Join(v.dataDir, "artifacts", taskID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, "step-") || !strings.HasSuffix(n, ".txt") {
			continue
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return stepNo(out[i]) < stepNo(out[j]) })
	return out
}

func stepNo(name string) int {
	s := strings.TrimSuffix(strings.TrimPrefix(name, "step-"), ".txt")
	n, err := strconv.Atoi(s)
	if err != nil {
		return 1 << 30
	}
	return n
}

// Files 返回任务相关文件：artifacts/<task_id>/（回信、步骤全文）与
// workspace/<task_id>/（交付型任务写出来的报告）。右栏靠它列目录，
// 两处都列，同名以 artifacts 为准（scope 字段告诉前端来自哪）。
func (v *taskView) Files(taskID string) any {
	if v == nil || !taskIDRe.MatchString(taskID) {
		return nil
	}
	out := make([]map[string]any, 0, 8)
	seen := map[string]bool{}
	for _, scope := range []struct{ dir, label string }{
		{filepath.Join(v.dataDir, "artifacts", taskID), "artifacts"},
		{filepath.Join(v.dataDir, "workspace", taskID), "workspace"},
	} {
		for _, f := range v.dirFiles(scope.dir, scope.label) {
			name, _ := f["name"].(string)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, f)
		}
	}
	return out
}

// dirFiles 列一个目录下的普通文件；目录不存在是常态，返回空不报错。
func (v *taskView) dirFiles(dir, scope string) []map[string]any {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	files := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		files = append(files, map[string]any{
			"name":  e.Name(),
			"size":  info.Size(),
			"mod":   info.ModTime().Unix(),
			"scope": scope,
		})
	}
	return files
}

func truncateText(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

// ReadFile 读 artifacts/<task_id>/<name>；name 只允许单层文件名。
func (v *taskView) ReadFile(taskID, name string) ([]byte, bool) {
	if v == nil || !taskIDRe.MatchString(taskID) {
		return nil, false
	}
	if name == "" || strings.ContainsAny(name, "/\\") || strings.Contains(name, "..") {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(v.dataDir, "artifacts", taskID, name))
	if err != nil {
		// 交付型任务的报告落在 workspace：artifacts 里没有就回落过去。
		data, err = os.ReadFile(filepath.Join(v.dataDir, "workspace", taskID, name))
	}
	if err != nil {
		return nil, false
	}
	return data, true
}

// Step 读 artifacts/<task_id>/step-<n>.txt（单步原始输出，最多 256KB）。
func (v *taskView) Step(taskID string, n int) ([]byte, bool) {
	if v == nil || !taskIDRe.MatchString(taskID) || n <= 0 {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(v.dataDir, "artifacts", taskID, fmt.Sprintf("step-%d.txt", n)))
	if err != nil || len(data) > 256<<10 {
		return nil, false
	}
	return data, true
}
