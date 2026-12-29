package main

import (
	"context"
	"flag"
	"log"

	"007-super-agent/internal/winservice"
)

// runServiceCmd 是 `super-agent svc` 子命令：以 Windows 服务方式运行守护进程。
//
// 由 SCM 启动（install/install-service.ps1 把 binPath 写成
// `"<exe>" svc --name <服务名> --data-dir <数据目录> [--listen <addr>]`）。
// --name 必须与 SCM 注册名一致，否则 StartServiceCtrlDispatcher 会失败。
// SCM 的 Stop/Shutdown 会取消 ctx，runDaemon 走与 Ctrl+C 相同的优雅关停路径：
// 取消后台循环、HTTP Shutdown、gw.Stop()、关闭账本与日志文件。
func runServiceCmd(args []string, dataDirFlag, listenFlag string, shadowFlag bool) {
	fs := flag.NewFlagSet("svc", flag.ExitOnError)
	name := fs.String("name", winservice.DefaultServiceName, "Windows 服务名（须与 sc create 的注册名一致）")
	dataDir := fs.String("data-dir", dataDirFlag, "数据目录（覆盖配置）")
	listen := fs.String("listen", listenFlag, "监听地址（覆盖配置）")
	shadow := fs.Bool("shadow", shadowFlag, "影子模式：只记不跑")
	_ = fs.Parse(args)

	lc := winservice.Lifecycle{
		Run: func(ctx context.Context) {
			runDaemon(ctx, *shadow, *dataDir, *listen)
		},
		Logf: func(format string, a ...any) { log.Printf(format, a...) },
	}
	if err := winservice.Run(*name, lc); err != nil {
		log.Fatalf("service: %v", err)
	}
}
