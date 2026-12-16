package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"007-super-agent/internal/prompt"
)

func main() {
	dir := "/root/super-agent-007/data/artifacts"
	matches, _ := filepath.Glob(filepath.Join(dir, "t20-*"))
	sort.Strings(matches)
	refused, ok := 0, 0
	for _, d := range matches {
		b, err := os.ReadFile(filepath.Join(d, "reply.md"))
		if err != nil {
			fmt.Printf("%-12s [无回复] %v\n", filepath.Base(d), err)
			continue
		}
		t := string(b)
		flag := prompt.LooksLikeRefusal(t)
		if flag {
			refused++
		} else {
			ok++
		}
		mark := "OK  "
		if flag {
			mark = "REFUSE"
		}
		head := []rune(t)
		if len(head) > 60 {
			head = head[:60]
		}
		fmt.Printf("%-12s %s %s\n", filepath.Base(d), mark, string(head))
	}
	fmt.Printf("\n=== 总计 %d 条 | 通过 %d | 拒答 %d | 拒答率 %.1f%% ===\n",
		len(matches), ok, refused, float64(refused)*100/float64(len(matches)))
}
