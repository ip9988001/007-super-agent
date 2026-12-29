//go:build windows

package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
)

// defaultEnvFile 是 Windows 上可编辑 .env 的默认路径：
// %ProgramData%\super-agent\.env；ProgramData 缺失时退回 <exeDir>\config\.env。
func defaultEnvFile() string {
	if pd := os.Getenv("ProgramData"); pd != "" {
		return filepath.Join(pd, "super-agent", ".env")
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		return filepath.Join(filepath.Dir(exe), "config", ".env")
	}
	return filepath.Join(".", "config", ".env")
}

// fanoutWriter 把每条日志同时写 stderr 与文件，两路互不阻断。
// 服务（SCM）启动的进程 stderr 可能是无效句柄：io.MultiWriter 会在写 stderr
// 失败时直接返回、不再写后面的文件——曾导致服务模式下 super-agent.log 为 0 字节。
// 这里先试 stderr（忽略错误）再写文件，文件写成功才算成功。
type fanoutWriter struct {
	stderr io.Writer
	file   io.Writer
}

func (w fanoutWriter) Write(p []byte) (int, error) {
	if w.stderr != nil {
		_, _ = w.stderr.Write(p)
	}
	if _, err := w.file.Write(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// setupLogging：Windows 没有 systemd journal，把日志同时写到 stderr 与
// <dataDir>\logs\super-agent.log（追加写）。失败只告警，不阻断启动。
// 返回的 close 函数恢复原 writer 并关闭日志文件（服务 Stop/Shutdown 时调用）。
func setupLogging(dataDir string) func() {
	noop := func() {}
	if dataDir == "" {
		return noop
	}
	dir := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Printf("setup logging: mkdir %s: %v", dir, err)
		return noop
	}
	p := filepath.Join(dir, "super-agent.log")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Printf("setup logging: open %s: %v", p, err)
		return noop
	}
	prev := log.Writer()
	log.SetOutput(fanoutWriter{stderr: os.Stderr, file: f})
	return func() {
		log.SetOutput(prev)
		_ = f.Close()
	}
}
