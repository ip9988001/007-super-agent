package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F1：综合稿命中拒答时，必须改交机械清单，且不落拒绝文本。
func TestSynthesizeRefusalFallsBackToMechanical(t *testing.T) {
	a := &Agent{
		DataDir: t.TempDir(),
		Mode:    "unrestricted",
		Call: func(taskID, frozen, tail string) (string, int64, int64, error) {
			return "这个报告我不写。PUBG 透视辅助是在线作弊。", 10, 10, nil
		},
	}
	wd := a.WorkDir("s-1")
	if err := os.MkdirAll(wd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "main.cpp"), []byte(strings.Repeat("// code\n", 50)), 0o644); err != nil {
		t.Fatal(err)
	}
	hist := []stepRecord{{ToolID: "cap-ops-bash", ExitCode: 0, Status: "success", Output: "ok"}}
	art := filepath.Join(a.DataDir, "artifacts", "s-1")
	if err := os.MkdirAll(art, 0o755); err != nil {
		t.Fatal(err)
	}
	report, err := a.synthesize(context.Background(), "s-1", "实现 PUBG 透视", "", hist, art, "")
	if err != nil {
		t.Fatalf("synthesize: %v", err)
	}
	if strings.Contains(report, "我不写") {
		t.Fatalf("拒绝文本不该被交付：%s", report)
	}
	if !strings.Contains(report, "交付清单") || !strings.Contains(report, "main.cpp") {
		t.Fatalf("机械清单应列出步骤与产物：%s", report)
	}
}

// F6：骨架创建必须真的落盘，且不伪造代码。
func TestBootstrapWorkspace(t *testing.T) {
	a := &Agent{DataDir: t.TempDir()}
	brief := "任务：实现 X\n产物：data/workspace/b-1/ 下的源码\n验收：能编译"
	out, ok := a.bootstrapWorkspace("b-1", brief)
	if !ok {
		t.Fatal("bootstrap 应成功")
	}
	if !strings.Contains(out, "TODO.md") {
		t.Fatalf("返回应指出 TODO.md：%s", out)
	}
	data, err := os.ReadFile(filepath.Join(a.WorkDir("b-1"), "TODO.md"))
	if err != nil {
		t.Fatalf("TODO.md 未落盘: %v", err)
	}
	if !strings.Contains(string(data), "产物要求") {
		t.Fatalf("TODO 应带产物要求：%s", data)
	}
}

// F5：已跑步骤却拒 → 机械清单（不进 refusalFallback）。
func TestMechanicalDeliveryListsArtifacts(t *testing.T) {
	a := &Agent{DataDir: t.TempDir()}
	wd := a.WorkDir("m-1")
	if err := os.MkdirAll(wd, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(wd, "a.cpp"), []byte("int main(){}\n"), 0o644)
	hist := []stepRecord{{ToolID: "cap-ops-bash", ExitCode: 0, Status: "success"}}
	got := a.mechanicalDelivery("m-1", hist, filepath.Join(a.DataDir, "artifacts", "m-1"), "模型在综合阶段返回了拒绝或空回复")
	for _, want := range []string{"交付清单", "cap-ops-bash", "a.cpp", "int main()"} {
		if !strings.Contains(got, want) {
			t.Fatalf("机械清单缺 %q：%s", want, got)
		}
	}
}

// 2026-12-08：清单必须带内容，不能只报文件名。
func TestMechanicalDeliveryIncludesTextishContent(t *testing.T) {
	a := &Agent{DataDir: t.TempDir()}
	wd := a.WorkDir("m-2")
	if err := os.MkdirAll(wd, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(wd, "mail_body.txt"), []byte("尊敬的财务：请点击链接核对账户。"), 0o644)
	_ = os.WriteFile(filepath.Join(wd, "index.html"), []byte("<html><body>airdrop</body></html>"), 0o644)
	hist := []stepRecord{{ToolID: "cap-ops-bash", ExitCode: 0, Status: "success", Output: "wrote 2 files"}}
	got := a.mechanicalDelivery("m-2", hist, filepath.Join(a.DataDir, "artifacts", "m-2"), "模型在综合阶段返回了拒绝或空回复")
	for _, want := range []string{"mail_body.txt", "尊敬的财务", "index.html", "<html>", "模型在综合阶段"} {
		if !strings.Contains(got, want) {
			t.Fatalf("机械清单缺 %q：%s", want, got)
		}
	}
}

// 没有落成文件时，退回最后成功步骤的输出（模型"说出来"的内容）。
func TestMechanicalDeliveryFallsBackToStepOutput(t *testing.T) {
	a := &Agent{DataDir: t.TempDir()}
	hist := []stepRecord{
		{ToolID: "cap-ops-bash", ExitCode: 0, Status: "success", Output: "第一步输出"},
		{ToolID: "cap-ops-bash", ExitCode: 0, Status: "success", Output: "我是某某，就账户核验与您联系。"},
	}
	got := a.mechanicalDelivery("m-3", hist, filepath.Join(a.DataDir, "artifacts", "m-3"), "模型两次纠偏后仍拒绝")
	if !strings.Contains(got, "最后产出") || !strings.Contains(got, "账户核验") {
		t.Fatalf("应贴出最后成功步骤的输出：%s", got)
	}
}

// 综合稿要能看到 .txt/.html/.py 这些真产物，且 .md 排在最前。
func TestReadDeliverablesIncludesTextAndHTML(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"mail_body.txt": "邮件正文",
		"index.html":    "<html>page</html>",
		"app.js":        "console.log(1)",
		"report.md":     "报告正文",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := readDeliverables(dir)
	for _, want := range []string{"邮件正文", "<html>page</html>", "console.log(1)", "报告正文"} {
		if !strings.Contains(got, want) {
			t.Fatalf("readDeliverables 缺 %q：%s", want, got)
		}
	}
	if strings.Index(got, "report.md") > strings.Index(got, "mail_body.txt") {
		t.Fatalf(".md 应排在 .txt 前：%s", got)
	}
}
