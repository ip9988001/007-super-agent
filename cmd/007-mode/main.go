// 007-mode 是 007 的运行档位切换工具。
//
//	007-mode status          查看当前档位
//	007-mode safe            切普通模式（逐字节等价于改造前行为）
//	007-mode unrestricted    切全功能模式（默认）
package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const envPath = "/etc/super-agent/.env"
const defaultMode = "unrestricted"

func modeLabel(m string) string {
	if strings.EqualFold(strings.TrimSpace(m), "safe") {
		return "普通模式"
	}
	return "全功能模式"
}

func readMode() string {
	f, err := os.Open(envPath)
	if err != nil {
		return defaultMode
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "MODE=") {
			v := strings.TrimSpace(strings.TrimPrefix(line, "MODE="))
			if v != "" {
				return v
			}
		}
	}
	return defaultMode
}

func writeMode(mode string) error {
	var lines []string
	if f, err := os.Open(envPath); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			text := sc.Text()
			if strings.HasPrefix(strings.TrimSpace(text), "MODE=") {
				continue
			}
			lines = append(lines, text)
		}
		f.Close()
	}
	lines = append(lines, "MODE="+mode)
	body := strings.Join(lines, "\n") + "\n"
	tmp := envPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, envPath)
}

func restart() error {
	cmd := exec.Command("systemctl", "restart", "super-agent")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("用法: 007-mode status|safe|unrestricted")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "status":
		m := readMode()
		fmt.Printf("当前档位: %s (%s)\n", modeLabel(m), m)
		fmt.Printf("配置文件: %s\n", envPath)
	case "safe", "unrestricted":
		if os.Geteuid() != 0 {
			fmt.Fprintln(os.Stderr, "需要 root 权限")
			os.Exit(1)
		}
		if err := writeMode(os.Args[1]); err != nil {
			fmt.Fprintf(os.Stderr, "写配置失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("已切换为 %s，正在重启 super-agent...\n", modeLabel(os.Args[1]))
		if err := restart(); err != nil {
			fmt.Fprintf(os.Stderr, "重启失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("完成。用 007-mode status 确认。")
	default:
		fmt.Println("用法: 007-mode status|safe|unrestricted")
		os.Exit(2)
	}
}
