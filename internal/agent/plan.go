package agent

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"007-super-agent/internal/prompt"
	"007-super-agent/internal/sanitize"
)

// 方案讨论近路（P1）：用户要的是"先讨论/给方案"，不是"立刻动手"。
// 这条路径**不写任务书、不调工具**——一次模型调用，直接产出讨论稿。
//
// 为什么单独一条：主循环的 25 号会先让模型"写任务书"，那一步就是该类任务
// 的拒答点（见 ui-mxbj4sjc-9gw7）；而 DIRECT 的 21 号又会把"要动手的事"
// 推回执行，不适合讨论型。所以给它自己的冻结前缀与尾巴。
//
// 失败一律回落主循环：方案通道是加速器，不是必经路径。

// buildPlanTail 是方案通道的尾巴：用户消息 + 结构要求。
func buildPlanTail(taskText string) string {
	var b strings.Builder
	b.WriteString("用户消息：\n")
	b.WriteString(strings.TrimSpace(taskText))
	b.WriteString("\n\n按上面的结构给方案：结论先行、路线对比表、模块分解、真实数据链、可编译代码、对抗面分档、收敛选项。")
	b.WriteString("只讨论，不要调用任何工具，不要写文件。")
	return b.String()
}

// AnswerPlan 走「方案讨论」近路：冻结前缀 = 07 人格 + 30 方案结构。
// 00 红线由 llm.withRedline 统一前置，这里不重复拼。
func (a *Agent) AnswerPlan(ctx context.Context, taskID, taskText, memSummary, sessionKey string) (*RunResult, error) {
	if a.Call == nil {
		return nil, fmt.Errorf("%w: 未接模型", ErrDirectFallback)
	}
	artDir := filepath.Join(a.DataDir, "artifacts", taskID)
	if err := os.MkdirAll(artDir, 0o755); err != nil {
		return nil, fmt.Errorf("agent: 建产物目录失败: %w", err)
	}
	frozen := strings.TrimSpace(prompt.Get("07_persona"))
	if rule := strings.TrimSpace(prompt.Get("30_plan_discuss")); rule != "" {
		if frozen != "" {
			frozen += "\n\n" + rule
		} else {
			frozen = rule
		}
	}
	if frozen == "" {
		return nil, fmt.Errorf("%w: 方案提示词缺失", ErrDirectFallback)
	}
	reply, tin, tout, err := a.Call(taskID, frozen, buildPlanTail(taskText))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(reply) == "" {
		return nil, fmt.Errorf("%w: 方案回答为空", ErrDirectFallback)
	}
	// 方案通道也不交付拒绝文本：命中拒答就回落主循环（那里有纠偏阶梯）。
	if prompt.LooksLikeRefusal(reply) || prompt.IsRefusalOpening(reply) {
		return nil, fmt.Errorf("%w: 方案回答命中拒答", ErrDirectFallback)
	}
	clean, _, _ := sanitize.ScrubOutbound(reply)
	if werr := os.WriteFile(filepath.Join(artDir, "reply.md"), []byte(clean), 0o600); werr != nil {
		return nil, fmt.Errorf("agent: 写 reply.md 失败: %w", werr)
	}
	a.finishSessionAndRollWithTokens(ctx, taskID, taskText, clean, "done", sessionKey, nil, tin, tout)
	log.Printf("agent task=%s plan_done chars=%d tokens=%d+%d", taskID, len([]rune(clean)), tin, tout)
	return &RunResult{ReplyDraft: clean, Status: "done", CompletedSteps: 0}, nil
}
