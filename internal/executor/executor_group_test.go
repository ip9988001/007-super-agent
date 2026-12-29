//go:build !windows

package executor

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// 超时只杀主进程的话，孙进程（这里用 sleep 冒充）会变孤儿继续跑。
// 这条用例盯的就是「整组杀掉」：主进程超时后，孙进程必须也死。

func TestTimeoutKillsGrandchildren(t *testing.T) {
	l := openTestLedger(t)
	ex := newTestExecutor(l)

	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	// 父进程起一个 300 秒的孙进程，把 pid 写下来，然后 wait。
	script := "sleep 300 & echo $! > " + pidFile + "; wait"

	old := MaxTimeout
	MaxTimeout = 1500 * time.Millisecond
	defer func() { MaxTimeout = old }()

	r, h, err := ex.Run(RunRequest{
		TaskID: "t-group", SessionID: "s1",
		Argv: []string{"sh", "-c", script}, Timeout: 60 * time.Second,
	})
	if err != nil {
		t.Fatalf("执行返回错误：%v", err)
	}
	if h != nil {
		t.Fatal("截到 1.5 秒应走内联")
	}
	if !r.Killed || r.Status != "failure" {
		t.Fatalf("应判超时杀掉，得到 killed=%v status=%s", r.Killed, r.Status)
	}

	raw, rerr := os.ReadFile(pidFile)
	if rerr != nil {
		t.Fatalf("没拿到孙进程 pid（%v）——脚本可能没跑起来", rerr)
	}
	pid, cerr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if cerr != nil || pid <= 0 {
		t.Fatalf("pid 解析失败：%q", raw)
	}

	// 给 SIGTERM/SIGKILL 留落地时间；僵尸也算死。
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("孙进程 %d 还活着——超时只杀了主进程，没杀进程组", pid)
}

// processAlive：ESRCH 算死；状态 Z（僵尸）也算死。
func processAlive(pid int) bool {
	if err := syscall.Kill(pid, 0); err != nil {
		return false
	}
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	// 格式：pid (comm) state ...
	s := string(stat)
	if i := strings.LastIndex(s, ")"); i >= 0 && i+2 < len(s) {
		return s[i+2] != 'Z'
	}
	return true
}
