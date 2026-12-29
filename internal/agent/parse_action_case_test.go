package agent

import "testing"

// TestParseActionCaseInsensitive：007 自有命名空间（action / tool_id / category /
// subcategory）大小写不敏感，模型写成大写也能正确接手。
func TestParseActionCaseInsensitive(t *testing.T) {
	a, err := parseAction(`{"action":"Tool","tool_id":"Cap-Ops-BASH","inputs":["echo hi"]}`)
	if err != nil {
		t.Fatalf("parse tool: %v", err)
	}
	if a.Action != "tool" || a.ToolID != "cap-ops-bash" {
		t.Fatalf("normalized action=%q tool=%q", a.Action, a.ToolID)
	}
	e, err := parseAction(`{"action":"EXPAND","category":"OPS","subcategory":"OPS-MGMT"}`)
	if err != nil {
		t.Fatalf("parse expand: %v", err)
	}
	if e.Action != "expand" || e.Category != "ops" || e.Subcategory != "ops-mgmt" {
		t.Fatalf("normalized expand=%+v", e)
	}
}
