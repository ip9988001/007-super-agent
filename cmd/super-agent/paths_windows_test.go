//go:build windows

package main

import (
	"bytes"
	"errors"
	"testing"
)

type failingWriter struct{}

func (failingWriter) Write(p []byte) (int, error) { return 0, errors.New("invalid handle") }

// TestFanoutWriterIgnoresStderrFailure：服务模式下 stderr 可能是无效句柄，
// 写 stderr 失败必须不能阻断日志文件（旧 io.MultiWriter 会）。
func TestFanoutWriterIgnoresStderrFailure(t *testing.T) {
	var buf bytes.Buffer
	w := fanoutWriter{stderr: failingWriter{}, file: &buf}
	msg := []byte("config ready\n")
	n, err := w.Write(msg)
	if err != nil || n != len(msg) {
		t.Fatalf("Write = (%d, %v), want (%d, nil)", n, err, len(msg))
	}
	if buf.String() != string(msg) {
		t.Fatalf("file log = %q, want %q", buf.String(), msg)
	}
}

func TestFanoutWriterWritesBothSinks(t *testing.T) {
	var errBuf, fileBuf bytes.Buffer
	w := fanoutWriter{stderr: &errBuf, file: &fileBuf}
	if _, err := w.Write([]byte("line\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if errBuf.String() != "line\n" || fileBuf.String() != "line\n" {
		t.Fatalf("fanout mismatch stderr=%q file=%q", errBuf.String(), fileBuf.String())
	}
}

func TestFanoutWriterReportsFileError(t *testing.T) {
	w := fanoutWriter{stderr: &bytes.Buffer{}, file: failingWriter{}}
	if _, err := w.Write([]byte("x")); err == nil {
		t.Fatal("expected file write error to be reported")
	}
}
