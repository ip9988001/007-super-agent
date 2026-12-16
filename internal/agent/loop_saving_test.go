package agent

import (
	"fmt"
	"strings"
	"testing"
)

// 量化分层收益：10 步（每步 500 字）时，compact 渲染应显著短于旧渲染。
func TestCompactHistorySavings(t *testing.T) {
	body := strings.Repeat("结果内容", 125) // 500 字
	var h []stepRecord
	for i := 0; i < 10; i++ {
		h = append(h, stepRecord{
			ToolID: "cap-ops-bash", Inputs: []string{fmt.Sprintf("cmd-%d", i)},
			Status: "success", Output: body,
		})
	}
	old := buildTail("任务", "", h, "", false)
	neu := buildTail("任务", "", h, "", true)
	ro, rn := len([]rune(old)), len([]rune(neu))
	t.Logf("旧渲染 %d 字，新渲染 %d 字，省 %.0f%%", ro, rn, float64(ro-rn)/float64(ro)*100)
	if rn > ro*3/4 {
		t.Fatalf("10 步时新渲染应至少省 25%%：旧 %d 新 %d", ro, rn)
	}
}
