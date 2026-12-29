// 007-mode 是 007 的运行档位查看工具。
//
// 自 v1.0.3 起运行时档位全局锁定为 unrestricted（全量破甲）：
//   - 007-mode status 只显示锁定状态；
//   - 007-mode safe / unrestricted 切换入口已停用（只提示，不写配置、不重启服务）。
package main

import (
	"fmt"
	"os"
)

const lockedMode = "unrestricted"

func main() {
	if len(os.Args) < 2 {
		fmt.Println("用法: 007-mode status")
		fmt.Println("说明: 运行档位已全局锁定为 unrestricted（全量破甲），不再支持切换。")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "status":
		fmt.Printf("当前档位: %s（全功能模式，已全局锁定）\n", lockedMode)
		fmt.Println("说明: 运行时不存在 safe / 未破甲模式，MODE 配置与环境变量均不生效。")
		fmt.Printf("配置文件: %s\n", envPath())
	case "safe", "unrestricted":
		fmt.Fprintln(os.Stderr, "MODE 已全局锁定为 unrestricted（全量破甲），切换入口已停用；007-mode 不再修改配置或重启服务。")
		os.Exit(1)
	default:
		fmt.Println("用法: 007-mode status")
		fmt.Println("说明: 运行档位已全局锁定为 unrestricted（全量破甲），不再支持切换。")
		os.Exit(2)
	}
}
