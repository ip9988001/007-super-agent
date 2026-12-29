//go:build windows

package gateway

import (
	"strings"
	"testing"
)

// validateTaskID 的 Windows 规则表：合法/非法各一组。
func TestValidateTaskIDWindows(t *testing.T) {
	good := []string{
		"task-1", "sa-20261201T150405Z-abcdef", "任务一",
		"a.b", "a b", "CONSOLE", "com10", "lpt0",
		strings.Repeat("a", 120),
	}
	for _, id := range good {
		if err := validateTaskID(id); err != nil {
			t.Errorf("validateTaskID(%q) = %v, want nil", id, err)
		}
	}
	bad := []string{
		"", ".", "..",
		"a/b", `a\b`, "a:b", "a*b", "a?b", `a"b`, "a<b", "a>b", "a|b",
		"a\x00b", "a\tb", "a\nb", "a\x7fb",
		"task.", "task ",
		"CON", "con", "Prn", "aux", "NUL",
		"COM1", "com9", "LPT1", "lpt9",
		"CON.txt", "nul.log", "COM1.tar.gz",
		strings.Repeat("a", 121),
		strings.Repeat("长", 121),
	}
	for _, id := range bad {
		if err := validateTaskID(id); err == nil {
			t.Errorf("validateTaskID(%q) = nil, want error", id)
		}
	}
}

// sanitizePathComponent 的 Windows 清洗表。
func TestSanitizePathComponentWindows(t *testing.T) {
	cases := map[string]string{
		"a/b":               "a_b",
		`a\b`:               "a_b",
		`a:b*c?d"e<f>g|h`:   "a_b_c_d_e_f_g_h",
		"..":                "_",
		"a..b":              "a_b",
		"name.":             "name",
		"name ":             "name",
		"name. ":            "name",
		"":                  "notask",
		"CON":               "_CON",
		"con.txt":           "_con.txt",
		"normal-1_2.任务一": "normal-1_2.任务一",
		"a\x00b":            "a_b",
	}
	for in, want := range cases {
		if got := sanitizePathComponent(in); got != want {
			t.Errorf("sanitizePathComponent(%q) = %q, want %q", in, got, want)
		}
	}
	if got := sanitizePathComponent(strings.Repeat("长", 200)); len([]rune(got)) != maxTaskIDLen {
		t.Errorf("超长截断后长度 = %d, want %d", len([]rune(got)), maxTaskIDLen)
	}
	if got := sanitizePathComponent(strings.Repeat("a", 119) + ". "); got != strings.Repeat("a", 119) {
		t.Errorf("尾随点/空格清理后 = %q", got)
	}
}
