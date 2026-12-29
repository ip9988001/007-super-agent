package schedule

import (
	"strings"
	"testing"
)

func baseOptions() Options {
	return Options{
		Exe:        `C:\sa007\bin\super-agent.exe`,
		DataDir:    `C:\ProgramData\super-agent\data`,
		EnvFile:    `C:\ProgramData\super-agent\.env`,
		WrapperDir: `C:\sa007\tasks`,
		Prefix:     "sa007",
		RunAs:      "SYSTEM",
	}
}

func findTask(t *testing.T, p TaskPlan, name string) Task {
	t.Helper()
	for _, tk := range p.Tasks {
		if tk.Name == name {
			return tk
		}
	}
	t.Fatalf("task %s not found in %+v", name, p.Tasks)
	return Task{}
}

func TestPlanDefaultsSixTasks(t *testing.T) {
	p, err := Plan(baseOptions())
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	wantNames := []string{"sa007-backup", "sa007-refine", "sa007-selfevolve", "sa007-registry-sync", "sa007-heartbeat", "sa007-watchdog"}
	if len(p.Tasks) != len(wantNames) {
		t.Fatalf("tasks = %d, want %d", len(p.Tasks), len(wantNames))
	}
	for i, n := range wantNames {
		if p.Tasks[i].Name != n {
			t.Fatalf("tasks[%d].Name = %q, want %q", i, p.Tasks[i].Name, n)
		}
		if p.Tasks[i].Kind != p.Tasks[i].Name[len("sa007-"):] {
			t.Fatalf("task %s kind mismatch: %q", p.Tasks[i].Name, p.Tasks[i].Kind)
		}
	}
	// 每日任务时间。
	for name, want := range map[string]string{
		"sa007-backup":        "03:30",
		"sa007-refine":        "04:00",
		"sa007-selfevolve":    "04:30",
		"sa007-registry-sync": "04:10",
	} {
		tk := findTask(t, p, name)
		if tk.Trigger != "DAILY" || tk.Time != want {
			t.Fatalf("%s trigger=%s time=%s, want DAILY %s", name, tk.Trigger, tk.Time, want)
		}
	}
	// 心跳与 watchdog 每 5 分钟。
	for _, name := range []string{"sa007-heartbeat", "sa007-watchdog"} {
		tk := findTask(t, p, name)
		if tk.Trigger != "MINUTE" || tk.EveryMinutes != 5 {
			t.Fatalf("%s trigger=%s every=%d, want MINUTE 5", name, tk.Trigger, tk.EveryMinutes)
		}
	}
}

func TestPlanSchtasksArgs(t *testing.T) {
	p, err := Plan(baseOptions())
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	tk := findTask(t, p, "sa007-backup")
	want := []string{
		"/Create", "/TN", "sa007-backup", "/SC", "DAILY", "/ST", "03:30",
		"/TR", `C:\sa007\tasks\sa007-backup.cmd`,
		"/RU", "SYSTEM", "/RL", "HIGHEST", "/F",
	}
	if len(tk.SchtasksArgs) != len(want) {
		t.Fatalf("args = %v, want %v", tk.SchtasksArgs, want)
	}
	for i := range want {
		if tk.SchtasksArgs[i] != want[i] {
			t.Fatalf("args[%d] = %q, want %q (all=%v)", i, tk.SchtasksArgs[i], want[i], tk.SchtasksArgs)
		}
	}
	hb := findTask(t, p, "sa007-heartbeat")
	joined := strings.Join(hb.SchtasksArgs, " ")
	if !strings.Contains(joined, "/SC MINUTE /MO 5") {
		t.Fatalf("heartbeat args = %v, want /SC MINUTE /MO 5", hb.SchtasksArgs)
	}
}

func TestPlanWrapperContent(t *testing.T) {
	p, err := Plan(baseOptions())
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	cases := map[string][]string{
		"sa007-backup":        {"ledger-backup --data-dir"},
		"sa007-refine":        {"refine-run --data-dir"},
		"sa007-selfevolve":    {"selfevolve-run --data-dir"},
		"sa007-registry-sync": {"--data-dir", "registry-sync --missing"},
		"sa007-heartbeat":     {"heartbeat-run --data-dir"},
		"sa007-watchdog":      {"watchdog-run --data-dir"},
	}
	for name, needles := range cases {
		tk := findTask(t, p, name)
		c := tk.WrapperContent
		if !strings.HasPrefix(c, "@echo off\r\n") {
			t.Fatalf("%s wrapper missing @echo off: %q", name, c)
		}
		if !strings.Contains(c, "cd /d \"C:\\sa007\"\r\n") {
			t.Fatalf("%s wrapper missing cd /d workdir: %q", name, c)
		}
		if !strings.Contains(c, "set \"SUPER_AGENT_ENV=C:\\ProgramData\\super-agent\\.env\"\r\n") {
			t.Fatalf("%s wrapper missing SUPER_AGENT_ENV: %q", name, c)
		}
		if !strings.Contains(c, "\"C:\\sa007\\bin\\super-agent.exe\" ") {
			t.Fatalf("%s wrapper missing exe invocation: %q", name, c)
		}
		for _, n := range needles {
			if !strings.Contains(c, n) {
				t.Fatalf("%s wrapper missing %q: %q", name, n, c)
			}
		}
		if !strings.Contains(c, ">> \"C:\\ProgramData\\super-agent\\data\\logs\\task-"+tk.Kind+".log\" 2>&1") {
			t.Fatalf("%s wrapper missing log redirect: %q", name, c)
		}
		if !strings.Contains(c, "exit /b %ERRORLEVEL%") {
			t.Fatalf("%s wrapper missing exit code passthrough", name)
		}
	}
	// registry-sync 的 --data-dir 必须在子命令之前。
	rs := findTask(t, p, "sa007-registry-sync").WrapperContent
	if !strings.Contains(rs, `"C:\sa007\bin\super-agent.exe" --data-dir C:\ProgramData\super-agent\data registry-sync --missing`) {
		t.Fatalf("registry-sync wrapper order wrong: %q", rs)
	}
}

func TestPlanPrefixAndSkip(t *testing.T) {
	o := baseOptions()
	o.Prefix = "sa007-l3-test"
	o.SkipRegistrySync = true
	o.HeartbeatMinutes = 7
	o.BackupTime = "01:05"
	p, err := Plan(o)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(p.Tasks) != 5 {
		t.Fatalf("tasks = %d, want 5", len(p.Tasks))
	}
	for _, tk := range p.Tasks {
		if !strings.HasPrefix(tk.Name, "sa007-l3-test-") {
			t.Fatalf("task name %q not prefixed", tk.Name)
		}
	}
	b := findTask(t, p, "sa007-l3-test-backup")
	if b.Time != "01:05" {
		t.Fatalf("backup time = %s, want 01:05", b.Time)
	}
	hb := findTask(t, p, "sa007-l3-test-heartbeat")
	if hb.EveryMinutes != 7 {
		t.Fatalf("heartbeat minutes = %d, want 7", hb.EveryMinutes)
	}
}

func TestPlanQuotesWrapperPathWithSpaces(t *testing.T) {
	o := baseOptions()
	o.WrapperDir = `C:\Program Files\sa007\tasks`
	o.WorkDir = `C:\Program Files\sa007`
	p, err := Plan(o)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	tk := findTask(t, p, "sa007-backup")
	var tr string
	for i, a := range tk.SchtasksArgs {
		if a == "/TR" && i+1 < len(tk.SchtasksArgs) {
			tr = tk.SchtasksArgs[i+1]
		}
	}
	if tr != `"C:\Program Files\sa007\tasks\sa007-backup.cmd"` {
		t.Fatalf("/TR = %q, want quoted wrapper path", tr)
	}
	if !strings.Contains(tk.WrapperContent, "cd /d \"C:\\Program Files\\sa007\"") {
		t.Fatalf("wrapper workdir not quoted: %q", tk.WrapperContent)
	}
}

func TestPlanValidation(t *testing.T) {
	bad := []func(o *Options){
		func(o *Options) { o.Exe = "" },
		func(o *Options) { o.DataDir = "" },
		func(o *Options) { o.EnvFile = "" },
		func(o *Options) { o.BackupTime = "25:00" },
		func(o *Options) { o.RefineTime = "4:00" },
		func(o *Options) { o.SelfEvolveTime = "04:60" },
		func(o *Options) { o.RegistrySyncTime = "abc" },
		func(o *Options) { o.HeartbeatMinutes = -1 },
		func(o *Options) { o.HeartbeatMinutes = 5000 },
		func(o *Options) { o.Exe = "C:\\bad\"exe.exe" },
	}
	for i, mut := range bad {
		o := baseOptions()
		mut(&o)
		if _, err := Plan(o); err == nil {
			t.Fatalf("case %d: expected validation error for %+v", i, o)
		}
	}
}

func TestWindowHelpers(t *testing.T) {
	if got := winJoin(`C:\sa007\bin\`, "tasks", "a.cmd"); got != `C:\sa007\bin\tasks\a.cmd` {
		t.Fatalf("winJoin = %q", got)
	}
	if got := winJoin("C:/sa007/bin", "tasks"); got != `C:\sa007\bin\tasks` {
		t.Fatalf("winJoin forward slashes = %q", got)
	}
	if got := winDir(`C:\sa007\bin\super-agent.exe`); got != `C:\sa007\bin` {
		t.Fatalf("winDir = %q", got)
	}
	if got := quoteIfNeeded(`C:\a\b.cmd`); got != `C:\a\b.cmd` {
		t.Fatalf("quoteIfNeeded no space = %q", got)
	}
}
