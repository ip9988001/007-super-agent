package main

import (
	"strings"
	"testing"
)

func TestAbsolutizeBrief(t *testing.T) {
	in := "产物：data/workspace/t-9/ 下的源码\n验收：能编译"
	got := absolutizeBrief(in, "/root/super-agent-007/data", "t-9")
	if !strings.Contains(got, "/root/super-agent-007/data/workspace/t-9") {
		t.Fatalf("应改写成绝对路径：%s", got)
	}
	if strings.Contains(got, "产物：data/workspace/t-9/") {
		t.Fatalf("相对路径应被替换：%s", got)
	}
	if got2 := absolutizeBrief(in, "", "t-9"); got2 != in {
		t.Fatalf("无 dataDir 时应原样返回：%s", got2)
	}
}
