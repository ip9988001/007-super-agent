package agent

import (
	"strings"
	"testing"
)

// rollover 摘要必须全文渲染：它是已提炼的接续摘要，压了会损害后续执行。
func TestCompactHistoryKeepsRolloverFull(t *testing.T) {
	long := strings.Repeat("摘要", 2500) // 5000 字
	h := []stepRecord{
		{ToolID: "rollover", Status: "success", Output: long},
		{ToolID: "cap-ops-bash", Inputs: []string{"ls"}, Status: "success", Output: "a b c"},
	}
	var b strings.Builder
	writeCompactHistory(&b, h)
	if !strings.Contains(b.String(), long) {
		t.Fatal("rollover 摘要被截断了")
	}
}

// 最近 2 步完整、更早步骤压一行；失败步保留 300 字。
func TestCompactHistoryLayering(t *testing.T) {
	early := strings.Repeat("早", 600)
	recent := strings.Repeat("近", 1200)
	fail := strings.Repeat("错", 900)
	h := []stepRecord{
		{ToolID: "cap-ops-bash", Inputs: []string{"cmd1"}, Status: "success", Output: early},
		{ToolID: "cap-ops-bash", Inputs: []string{"cmd2"}, Status: "failure", Output: fail, ExitCode: 1},
		{ToolID: "cap-ops-bash", Inputs: []string{"cmd3"}, Status: "success", Output: recent},
		{ToolID: "cap-ops-bash", Inputs: []string{"cmd4"}, Status: "success", Output: recent},
	}
	var b strings.Builder
	writeCompactHistory(&b, h)
	s := b.String()
	if strings.Count(s, strings.Repeat("早", 80)) == 0 {
		t.Fatal("早步骤应保留首 80 字")
	}
	if strings.Contains(s, early) {
		t.Fatal("早步骤不应全文出现")
	}
	if !strings.Contains(s, recent) {
		t.Fatal("最近步骤应完整")
	}
	if strings.Count(s, "错") != failedOutRunes {
		t.Fatalf("失败步应保留 %d 字，实际 %d", failedOutRunes, strings.Count(s, "错"))
	}
}

// FileCache 占位原样保留，不被压成 80 字。
func TestCompactHistoryKeepsFileCachePlaceholder(t *testing.T) {
	ph := "[文件未变：/tmp/a.go，内容见第 2 步]"
	h := []stepRecord{
		{ToolID: "cap-ops-read", Inputs: []string{"/tmp/a.go"}, Status: "success", Output: ph},
		{ToolID: "cap-ops-bash", Inputs: []string{"x"}, Status: "success", Output: "ok"},
		{ToolID: "cap-ops-bash", Inputs: []string{"y"}, Status: "success", Output: "ok2"},
	}
	var b strings.Builder
	writeCompactHistory(&b, h)
	if !strings.Contains(b.String(), ph) {
		t.Fatal("占位被截断")
	}
}

// bash 命令行不截；超长文本参数截到 300 字。
func TestShortInputs(t *testing.T) {
	longCmd := strings.Repeat("a", 1000)
	got := shortInputs("cap-ops-bash", []string{longCmd})
	if !strings.Contains(got, longCmd) {
		t.Fatal("bash 命令行不该被截")
	}
	got2 := shortInputs("cap-ops-write", []string{longCmd})
	if strings.Contains(got2, longCmd) || !strings.Contains(got2, "…(+700 字)") {
		t.Fatalf("超长文本参数应截断：%q", got2[:60])
	}
}

// 连续失败合并。
func TestCompactHistoryFoldsFailures(t *testing.T) {
	h := []stepRecord{
		{ToolID: "cap-ops-bash", Inputs: []string{"a"}, Status: "run_error", Output: "e1"},
		{ToolID: "cap-ops-bash", Inputs: []string{"b"}, Status: "run_error", Output: "e2"},
		{ToolID: "cap-ops-read", Inputs: []string{"c"}, Status: "success", Output: "ok"},
		{ToolID: "cap-ops-bash", Inputs: []string{"d"}, Status: "success", Output: "ok2"},
	}
	var b strings.Builder
	writeCompactHistory(&b, h)
	if !strings.Contains(b.String(), "连续 2 次失败") {
		t.Fatalf("连续失败应合并：\n%s", b.String())
	}
}
