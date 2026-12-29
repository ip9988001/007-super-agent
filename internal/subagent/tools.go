package subagent

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ToolDocs 是追加给模型的内置子智能体工具说明（主智能体与子智能体都可见）。
// 对齐 DSH 工具语义，参数用 007 的 inputs 数组按位置传字符串。
const ToolDocs = `【子智能体工具（进程内内置：tool_id 直接用下面的名字，inputs 按位置传字符串）】
- subagent —— 创建一个后台独立干活的 continuable 子智能体（fresh：不继承当前对话；独立 task/session/上下文/子工作区；继承 007 全部能力与工具；完成后会自动通知你，不需要轮询等待）。
  参数 inputs: ["<简短描述/标签>", "<完整自包含的任务提示词>"]（只给 1 个参数时当作 prompt，自动取标签）；可选第三个参数 "false" 表示前台等待（阶段 1 仍按后台执行）。
  返回: started subagent <childId>。子智能体默认后台运行：创建后请继续做自己的工作，可同时创建多个。
- send_message —— 给智能体发消息。inputs: ["<agent_id>", "<消息正文>"]。运行中的 agent 会在最近的步边界注入（steer）；空闲的 agent 会开启新一轮；已结算的 continuable 子智能体会被冷恢复。只返回投递确认，不返回对方回复。
- interrupt_agent —— 请求子智能体停止当前这一轮（立即返回、不等待、保留 inbox，它创建的后代会继续运行）。inputs: ["<agent_id>"]。
- list_agents —— 列出你创建的子智能体。inputs: [] 或 ["children"]（默认）/ ["descendants"]。每行格式：<id> [running|inactive] — <label>。
说明：子智能体与 007 本体共享同一套加密提示词（全量破甲）、7 个原生工具、全部 registry 工具、wiki 记忆检索与 L1-L3 懒加载；深度上限与并发名额由运行时校验，满了会直接报错（不排队）。`

// runTool 执行一个内置工具；返回输出文本或错误。
func (m *Manager) runTool(taskID, toolID string, inputs []string) (string, error) {
	pc := m.toolParentCtx(taskID)
	toolID = strings.ToLower(strings.TrimSpace(toolID))
	switch toolID {
	case "subagent":
		return m.toolSubagent(pc, inputs)
	case "send_message":
		return m.toolSendMessage(pc, inputs)
	case "interrupt_agent":
		return m.toolInterrupt(pc, inputs)
	case "list_agents":
		return m.toolListAgents(pc, inputs)
	default:
		return "", fmt.Errorf("subagent: 未知内置工具 %q", toolID)
	}
}

type subagentArgs struct {
	Description     string `json:"description"`
	Prompt          string `json:"prompt"`
	RunInBackground *bool  `json:"run_in_background,omitempty"`
}

func parseSubagentArgs(inputs []string) (subagentArgs, error) {
	var a subagentArgs
	if len(inputs) == 0 {
		return a, fmt.Errorf("subagent: 需要 [description, prompt] 两个参数")
	}
	first := strings.TrimSpace(inputs[0])
	if len(inputs) == 1 && strings.HasPrefix(first, "{") {
		if err := json.Unmarshal([]byte(first), &a); err != nil {
			return a, fmt.Errorf("subagent: 参数 JSON 解析失败: %v", err)
		}
		a.Description = strings.TrimSpace(a.Description)
		a.Prompt = strings.TrimSpace(a.Prompt)
		if a.Prompt == "" {
			return a, fmt.Errorf("subagent: prompt 不能为空")
		}
		return a, nil
	}
	a.Description = first
	if len(inputs) >= 2 {
		a.Prompt = strings.TrimSpace(inputs[1])
	} else {
		// 只给一个参数：当作 prompt，标签取首行前 20 字。
		a.Prompt = first
		a.Description = firstLineLabel(first)
	}
	if a.Prompt == "" {
		return a, fmt.Errorf("subagent: prompt 不能为空")
	}
	return a, nil
}

func firstLineLabel(s string) string {
	line := strings.TrimSpace(s)
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	r := []rune(line)
	if len(r) > 20 {
		r = r[:20]
	}
	out := string(r)
	if out == "" {
		return "subagent"
	}
	return out
}

// toolSubagent 处理 subagent 工具调用（阶段 1：continuable 后台子智能体）。
func (m *Manager) toolSubagent(pc ParentCtx, inputs []string) (string, error) {
	a, err := parseSubagentArgs(inputs)
	if err != nil {
		return "", err
	}
	// 阶段 1 只支持 continuable 后台；run_in_background=false 也按后台执行
	// （one-shot 前台/后台 job 延后到阶段 2）。
	childID, err := m.StartSpawn(pc, a.Description, a.Prompt)
	if err != nil {
		return "", fmt.Errorf("subagent: %v", err)
	}
	return "started subagent " + childID, nil
}

func (m *Manager) toolSendMessage(pc ParentCtx, inputs []string) (string, error) {
	if len(inputs) < 2 {
		return "", fmt.Errorf("send_message: 需要 [agent_id, message] 两个参数")
	}
	target := strings.TrimSpace(inputs[0])
	message := strings.Join(inputs[1:], "\n")
	if target == "" || strings.TrimSpace(message) == "" {
		return "", fmt.Errorf("send_message: agent_id 与 message 都不能为空")
	}
	if err := m.SendMessage(pc.LogicalID, target, message, pc.Label); err != nil {
		return "", err
	}
	return "message delivered to agent " + target, nil
}

func (m *Manager) toolInterrupt(pc ParentCtx, inputs []string) (string, error) {
	if len(inputs) < 1 || strings.TrimSpace(inputs[0]) == "" {
		return "", fmt.Errorf("interrupt_agent: 需要 [agent_id] 参数")
	}
	target := strings.TrimSpace(inputs[0])
	if err := m.Interrupt(pc.LogicalID, target); err != nil {
		return "", err
	}
	return "interrupt requested for agent " + target, nil
}

func (m *Manager) toolListAgents(pc ParentCtx, inputs []string) (string, error) {
	scope := "children"
	if len(inputs) > 0 && strings.TrimSpace(inputs[0]) != "" {
		scope = strings.ToLower(strings.TrimSpace(inputs[0]))
	}
	switch scope {
	case "children":
		return FormatAgentList(m.ListChildren(pc.LogicalID), false), nil
	case "descendants":
		return FormatAgentList(m.ListDescendants(pc.LogicalID), true), nil
	default:
		return "", fmt.Errorf("list_agents: scope 只能是 children 或 descendants")
	}
}
