package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"007-super-agent/internal/agent"
	"007-super-agent/internal/executor"
	"007-super-agent/internal/gateway"
	"007-super-agent/internal/ledger"
	"007-super-agent/internal/memory"
	"007-super-agent/internal/registry"
	"007-super-agent/internal/watchdog"
)

// testDaemon 搭一个影子模式的整机（不接模型、不监听端口），只测 handle。
func testDaemon(t *testing.T) (*daemon, *memory.Store, string) {
	t.Helper()
	dir := t.TempDir()
	reg, err := registry.Load("../../step1")
	if err != nil {
		t.Fatalf("registry load step1: %v", err)
	}
	led, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger open: %v", err)
	}
	t.Cleanup(func() { ledger.Close(led) })
	mem, err := memory.Open(filepath.Join(dir, "memory"))
	if err != nil {
		t.Fatalf("memory open: %v", err)
	}
	ex := &executor.Executor{Ledger: led}
	wd := watchdog.New(led, filepath.Join(dir, "ledger.db"), nil)
	d := &daemon{led: led, reg: reg, mem: mem, ex: ex, wd: wd,
		session: "test-session", shadow: true}
	// 第二步后 TOOL 也走 runAgent：生产总是接好 ag（main.go），影子分支在
	// runAgent 内、不用调模型，所以这里传 nil 调用也够用；不接 ag 会走到
	// agent_unavailable，测不到影子记账。
	d.ag = agent.New(nil, reg, led, ex, dir, d.session)
	return d, mem, dir
}

// 逐条采集：第三步后分诊已拆，任何信都不再走分诊：
// 影子模式下两条信都进 runAgent 的影子分支，状态 shadow_agent，
// 不再有 triage_error，也不再按工具记账。route 取值由实施定，这里不断言。
func TestHandleWritesL1(t *testing.T) {
	d, mem, _ := testDaemon(t)
	d.handle(gateway.Envelope{TaskID: "t1", Text: "你好，你是谁"})
	d.handle(gateway.Envelope{TaskID: "t2", Text: "/rea 逆向这个二进制"})
	today := time.Now().Format("2006-01-02")
	text, err := mem.ReadL1(today)
	if err != nil {
		t.Fatalf("ReadL1: %v", err)
	}
	for _, want := range []string{"task t1 route=", "task t2 route="} {
		if !strings.Contains(text, want) {
			t.Errorf("L1 日志里没有 %q，实际内容：\n%s", want, text)
		}
	}
	if n := strings.Count(text, "status=shadow_agent"); n != 2 {
		t.Errorf("两条信都应是 shadow_agent，实际出现 %d 次，内容：\n%s", n, text)
	}
	for _, notWant := range []string{"triage_error", "cap-code-rea"} {
		if strings.Contains(text, notWant) {
			t.Errorf("L1 日志里不应再有 %q（分诊已拆），实际内容：\n%s", notWant, text)
		}
	}
}

// L1 写失败只记日志，不阻塞回执：删掉记忆目录后再处理也不 panic。
func TestHandleL1FailureDoesNotBlock(t *testing.T) {
	d, mem, dir := testDaemon(t)
	if err := os.RemoveAll(filepath.Join(dir, "memory")); err != nil {
		t.Fatal(err)
	}
	_ = mem
	d.handle(gateway.Envelope{TaskID: "t3", Text: "你好"})
}
