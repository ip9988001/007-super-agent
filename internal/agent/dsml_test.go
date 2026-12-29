package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stripToolMarkers：DSML 的 parameter 参数区必须整块删掉——只删标签会把参数正文
// （命令/代码）留下来当答复正文。
func TestStripToolMarkersRemovesDSMLParameterBlock(t *testing.T) {
	in := "前文<｜｜DSML｜｜tool_calls><｜｜DSML｜｜invoke name=\"bash\">" +
		"<｜｜DSML｜｜parameter name=\"command\" string=\"true\">echo LEAKED_PARAM_BODY</｜｜DSML｜｜parameter>" +
		"</｜｜DSML｜｜invoke></｜｜DSML｜｜tool_calls>后文"
	got := stripToolMarkers(in)
	if strings.Contains(got, "LEAKED_PARAM_BODY") {
		t.Fatalf("parameter 正文不应保留：%q", got)
	}
	if !strings.Contains(got, "前文") || !strings.Contains(got, "后文") {
		t.Fatalf("正文前后应保留：%q", got)
	}
}

// synthesize：模型在综合阶段切回 DSML 工具调用 → 标记与参数正文都不进 report，
// 回退机械交付清单，原因写「工具调用标记」。
func TestSynthesizeDSMLMarkersStrippedToMechanical(t *testing.T) {
	a := &Agent{
		DataDir: t.TempDir(),
		Mode:    "unrestricted",
		Call: func(taskID, frozen, tail string) (string, int64, int64, error) {
			return "<｜｜DSML｜｜tool_calls><｜｜DSML｜｜invoke name=\"bash\">" +
				"<｜｜DSML｜｜parameter name=\"command\" string=\"true\">echo LEAKED_PARAM_BODY</｜｜DSML｜｜parameter>" +
				"</｜｜DSML｜｜invoke></｜｜DSML｜｜tool_calls>", 10, 10, nil
		},
	}
	hist := []stepRecord{{ToolID: "cap-ops-bash", ExitCode: 0, Status: "success", Output: "ok"}}
	art := filepath.Join(a.DataDir, "artifacts", "s-dsml")
	if err := os.MkdirAll(art, 0o755); err != nil {
		t.Fatal(err)
	}
	report, err := a.synthesize(context.Background(), "s-dsml", "任务", "", hist, art, "")
	if err != nil {
		t.Fatalf("synthesize: %v", err)
	}
	if strings.Contains(report, "LEAKED_PARAM_BODY") || strings.Contains(report, "<｜｜DSML") {
		t.Fatalf("DSML 标记/参数正文不应进交付：%s", report)
	}
	if !strings.Contains(report, "工具调用标记") || !strings.Contains(report, "交付清单") {
		t.Fatalf("应回退机械清单并写明原因：%s", report)
	}
}
