package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsMaskAndSave(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, ".env")
	if err := os.WriteFile(env, []byte("# comment\nDEEPSEEK_API_KEY=sk-abcdef123456\nWORKER_MODEL=deepseek-flash\nTIMEOUT_SEC=300\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := &settingsView{envPath: env}

	// 读：key 必须掩码，只露后 4 位。
	got := v.Get().(map[string]any)
	items := got["items"].([]SettingsItem)
	var keyItem SettingsItem
	for _, it := range items {
		if it.Key == "DEEPSEEK_API_KEY" {
			keyItem = it
		}
	}
	if !keyItem.Masked || keyItem.Value != "****3456" {
		t.Fatalf("掩码不对：%+v", keyItem)
	}

	// 写：改 model + timeout，保留注释与其它键。
	res, err := v.Save(map[string]string{"WORKER_MODEL": "deepseek-pro", "TIMEOUT_SEC": "600"})
	if err != nil {
		t.Fatal(err)
	}
	if res["restart_required"] != true {
		t.Fatalf("应提示重启：%+v", res)
	}
	body, _ := os.ReadFile(env)
	if !strings.Contains(string(body), "WORKER_MODEL=deepseek-pro") || !strings.Contains(string(body), "TIMEOUT_SEC=600") {
		t.Fatalf("写入失败：%s", body)
	}
	if !strings.Contains(string(body), "# comment") || !strings.Contains(string(body), "DEEPSEEK_API_KEY=sk-abcdef123456") {
		t.Fatalf("注释或其它键被破坏：%s", body)
	}
}

// 非白名单字段、非法值一律拒绝。
func TestSettingsRejectsBadInput(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, ".env")
	_ = os.WriteFile(env, []byte("WORKER_MODEL=deepseek-flash\n"), 0o600)
	v := &settingsView{envPath: env}
	if _, err := v.Save(map[string]string{"BASE_URL": "http://evil"}); err == nil {
		t.Fatal("非白名单键应拒绝")
	}
	if _, err := v.Save(map[string]string{"WORKER_MODEL": "Bad Model!"}); err == nil {
		t.Fatal("非法 model 应拒绝")
	}
	if _, err := v.Save(map[string]string{"TIMEOUT_SEC": "abc"}); err == nil {
		t.Fatal("非法 timeout 应拒绝")
	}
	if _, err := v.Save(map[string]string{"DEEPSEEK_API_KEY": "short"}); err == nil {
		t.Fatal("过短 key 应拒绝")
	}
}
