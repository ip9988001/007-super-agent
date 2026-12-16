package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestNoVendoredSemgrepRulesInRepo 守住一条踩过的坑：
// semgrep 规则库（/root/semgrep-rules）里全是 .go/.py 规则样本，
// 一旦被 clone 进仓库（tools/semgrep-rules），`go build ./...` 会把那些
// 样本当成本模块的包去编译，直接炸掉整条构建。规则库必须放仓库外。
func TestNoVendoredSemgrepRulesInRepo(t *testing.T) {
	bad := filepath.Join("..", "..", "tools", "semgrep-rules")
	if _, err := os.Stat(bad); err == nil {
		t.Fatalf("仓库里出现了 %s：semgrep 规则库必须放仓库外（脚本默认 /root/semgrep-rules），"+
			"否则 go build ./... 会编译里面的规则样本", bad)
	}
}
