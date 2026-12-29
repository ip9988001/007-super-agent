// Package heartbeat 写 <dataDir>/heartbeat.json：计划任务 sa007-heartbeat
// 每 5 分钟调 `super-agent heartbeat-run` 落一次心跳（时间戳 + 进程/版本 +
// 网关探活结果）。只写本机数据目录，不含任何密钥或凭据。
package heartbeat

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// FileName 是心跳文件名（位于数据目录根）。
const FileName = "heartbeat.json"

// Record 是一次心跳的内容。
type Record struct {
	// TS 是写入时刻（RFC3339Nano，本地时区）。
	TS string `json:"ts"`
	// Unix 是写入时刻的 Unix 秒（方便脚本比较新旧）。
	Unix int64 `json:"unix"`
	// PID 是写心跳的 super-agent 进程号。
	PID int `json:"pid"`
	// Version 是 super-agent 版本。
	Version string `json:"version"`
	// GatewayOK 表示写心跳时 GET <listen>/sessions 是否返回 200。
	GatewayOK bool `json:"gateway_ok"`
	// Listen 是探测的网关监听地址（来自配置 LISTEN_ADDR）。
	Listen string `json:"listen"`
}

// NewRecord 用当前时间填一条心跳记录。
func NewRecord(version, listen string, gatewayOK bool) Record {
	now := time.Now()
	return Record{
		TS:        now.Format(time.RFC3339Nano),
		Unix:      now.Unix(),
		PID:       os.Getpid(),
		Version:   version,
		GatewayOK: gatewayOK,
		Listen:    listen,
	}
}

// Write 原子写 <dataDir>/heartbeat.json（临时文件 + rename），返回文件路径。
// dataDir 为空时报错；目录不存在时创建。
func Write(dataDir string, rec Record) (string, error) {
	if dataDir == "" {
		return "", fmt.Errorf("heartbeat: empty data dir")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", fmt.Errorf("heartbeat: mkdir %s: %w", dataDir, err)
	}
	if rec.TS == "" {
		rec.TS = time.Now().Format(time.RFC3339Nano)
	}
	if rec.Unix == 0 {
		if t, err := time.Parse(time.RFC3339Nano, rec.TS); err == nil {
			rec.Unix = t.Unix()
		}
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return "", fmt.Errorf("heartbeat: marshal: %w", err)
	}
	b = append(b, '\n')
	path := filepath.Join(dataDir, FileName)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return "", fmt.Errorf("heartbeat: write tmp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("heartbeat: rename: %w", err)
	}
	return path, nil
}

// Read 读回心跳文件（测试与排障用）。
func Read(dataDir string) (Record, error) {
	var rec Record
	b, err := os.ReadFile(filepath.Join(dataDir, FileName))
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		return rec, fmt.Errorf("heartbeat: decode: %w", err)
	}
	return rec, nil
}
