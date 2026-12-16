package main

import (
	"context"
	"log"

	"007-super-agent/internal/gateway"
)

// answerPlan 是方案讨论近路在 daemon 侧的入口：一次模型调用，
// 不写任务书、不调工具。失败（拒答/空/超时）返回 ok=false 让调用方回落主循环。
func (d *daemon) answerPlan(env gateway.Envelope, cmdText string) (status string, ok bool) {
	if d.ag == nil {
		return "", false
	}
	res, err := d.ag.AnswerPlan(context.Background(), env.TaskID, cmdText, "", env.SessionKey)
	if err != nil {
		log.Printf("task=%s plan_fallback reason=%v", env.TaskID, err)
		return "", false
	}
	log.Printf("task=%s plan_hit status=%s chars=%d", env.TaskID, res.Status, len([]rune(res.ReplyDraft)))
	return res.Status, true
}
