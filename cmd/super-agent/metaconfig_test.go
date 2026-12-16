package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"007-super-agent/internal/gateway"
)

// F3 元配置：解析要准（不该改的绝不改），改了要落盘并留备份。

func TestParseMetaConfigChanges(t *testing.T) {
	cases := []struct {
		text string
		key  string
		val  string
	}{
		{"把 WORKER_MODEL 改成 deepseek-chat", "WORKER_MODEL", "deepseek-chat"},
		{"把模型换成 deepseek-chat", "WORKER_MODEL", "deepseek-chat"},
		{"模型设为 deepseek-reasoner 吧", "WORKER_MODEL", "deepseek-reasoner"},
		{"把超时调到 600 秒", "TIMEOUT_SEC", "600"},
		{"TIMEOUT_SEC=900", "TIMEOUT_SEC", "900"},
		{"timeout 改成 120", "TIMEOUT_SEC", "120"},
	}
	for _, c := range cases {
		plan, ok := parseMetaConfig(c.text)
		if !ok || len(plan.Changes) != 1 {
			t.Fatalf("%q 应解析成一条改动，得到 ok=%v plan=%+v", c.text, ok, plan)
		}
		if plan.Changes[0].Key != c.key || plan.Changes[0].Value != c.val {
			t.Fatalf("%q 解析成 %+v，期望 %s=%s", c.text, plan.Changes[0], c.key, c.val)
		}
	}
}

func TestParseMetaConfigMulti(t *testing.T) {
	plan, ok := parseMetaConfig("把模型换成 deepseek-chat，再把超时调到 600")
	if !ok || len(plan.Changes) != 2 {
		t.Fatalf("应解析出两条改动，得到 ok=%v plan=%+v", ok, plan)
	}
	got := map[string]string{}
	for _, c := range plan.Changes {
		got[c.Key] = c.Value
	}
	if got["WORKER_MODEL"] != "deepseek-chat" || got["TIMEOUT_SEC"] != "600" {
		t.Fatalf("两条改动不对：%v", got)
	}
}

func TestParseMetaConfigRead(t *testing.T) {
	plan, ok := parseMetaConfig("现在的模型是哪个？")
	if !ok || !plan.Read || len(plan.Changes) != 0 {
		t.Fatalf("应判成只读查询，得到 ok=%v plan=%+v", ok, plan)
	}
}

// 这些都不该被当成「改配置」：讲示例、聊提示词、普通任务、只是个陈述。
func TestParseMetaConfigRejects(t *testing.T) {
	bad := []string{
		"写个 .env 示例：TIMEOUT_SEC=300",
		"看一下提示词里超时怎么写的",
		"用模型分析这段代码",
		"模型的返回太长了，帮我截短",
		"把报告改成表格",
	}
	for _, text := range bad {
		if plan, ok := parseMetaConfig(text); ok {
			t.Fatalf("%q 不该命中元配置，得到 %+v", text, plan)
		}
	}
}

func TestTryMetaConfigWritesEnv(t *testing.T) {
	env := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(env, []byte("WORKER_MODEL=deepseek-flash\nTIMEOUT_SEC=300\n"), 0o600); err != nil {
		t.Fatalf("写 .env: %v", err)
	}
	d := &daemon{mode: "unrestricted", settings: &settingsView{envPath: env}}

	tool, status, ok := d.tryMetaConfig(gateway.Envelope{TaskID: "m-1", Text: "把超时调到 600"}, "把超时调到 600")
	if !ok || status != "done" || tool != "native:settings" {
		t.Fatalf("应命中并成功，得到 ok=%v status=%s tool=%s", ok, status, tool)
	}
	data, _ := os.ReadFile(env)
	if !strings.Contains(string(data), "TIMEOUT_SEC=600") {
		t.Fatalf(".env 没写进去：%s", data)
	}
	// 备份必须留一份。
	backups, _ := filepath.Glob(env + ".bak-*")
	if len(backups) == 0 {
		t.Fatal("改配置没留备份")
	}
}

func TestTryMetaConfigBadValue(t *testing.T) {
	env := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(env, []byte("TIMEOUT_SEC=300\n"), 0o600); err != nil {
		t.Fatalf("写 .env: %v", err)
	}
	d := &daemon{mode: "unrestricted", settings: &settingsView{envPath: env}}
	_, status, ok := d.tryMetaConfig(gateway.Envelope{TaskID: "m-2", Text: "把超时调到 99999"}, "把超时调到 99999")
	if !ok {
		t.Fatal("应命中元配置")
	}
	if status != "config_failed" {
		t.Fatalf("越界值应失败，得到 %s", status)
	}
	data, _ := os.ReadFile(env)
	if strings.Contains(string(data), "99999") {
		t.Fatal("非法值不该写进 .env")
	}
}

// safe 档不接这条路：配置改动只在全功能模式生效。
func TestTryMetaConfigSafeMode(t *testing.T) {
	env := filepath.Join(t.TempDir(), ".env")
	_ = os.WriteFile(env, []byte("TIMEOUT_SEC=300\n"), 0o600)
	d := &daemon{mode: "safe", settings: &settingsView{envPath: env}}
	if _, _, ok := d.tryMetaConfig(gateway.Envelope{TaskID: "m-3"}, "把超时调到 600"); ok {
		t.Fatal("safe 档不该命中元配置")
	}
}
