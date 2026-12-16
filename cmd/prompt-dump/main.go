// prompt-dump 用于调试：解密并打印内置提示词（仅本地排查用）。
package main

import (
	"fmt"
	"os"
	"strings"

	"007-super-agent/internal/prompt"
)

func main() {
	if prompt.Enabled(os.Getenv("MODE")) {
		prompt.SetAppendEnabled(true)
		d := strings.TrimSpace(os.Getenv("PROMPT_APPEND_DIR"))
		if d == "" {
			d = "step1/src/prompts-append"
		}
		prompt.SetAppendDir(d)
	}
	if err := prompt.MustLoad(); err != nil {
		fmt.Fprintln(os.Stderr, "解密失败:", err)
		os.Exit(1)
	}
	keys := []string{
		"00_redline", "01_agent_head", "02_synthesize", "03_triage",
		"04_rollover", "05_refine", "06_selfevolve",
		"07_persona", "08_execute_policy", "09_technical_policy",
		"10_rewrite_policy", "11_correction",
		"12_forge_blueprint", "13_forge_query", "14_forge_query_rewrite",
		"15_forge_layer0", "16_forge_coverage", "17_forge_triage",
		"18_forge_tests", "19_forge_fix", "20_forge_install",
		"21_direct_answer", "22_constitution", "23_execute_body", "24_execute_guard", "25_pre_agents",
		"26_strip_moralizing", "27_correction_deep", "28_no_swap", "29_audit_judge", "30_plan_discuss",
	}
	for _, k := range keys {
		v := prompt.Get(k)
		if os.Getenv("FULL") == "1" {
			fmt.Printf("===== %s (%d 字) =====\n%s\n", k, len([]rune(v)), v)
		} else {
			fmt.Printf("%-20s %5d 字\n", k, len([]rune(v)))
		}
	}
}
