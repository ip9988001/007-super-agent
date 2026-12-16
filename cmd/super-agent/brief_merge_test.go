package main

import "testing"

// 任务书里「已核」的合并口径：前置事实优先，模型抄一遍不能变成两条。

func TestMergeFactsDedupe(t *testing.T) {
	facts := []string{"路径 /root/a.go 存在（315 行，9852 字节）"}

	// 模型原样抄一遍 + 补一条新事实。
	got := mergeFacts(facts, "路径 /root/a.go 存在（315 行，9852 字节）；data/trash 现有 0 个条目")
	if len(got) != 2 {
		t.Fatalf("应只留一条重复去掉后的两条，得到 %d 条：%v", len(got), got)
	}
	if got[0] != facts[0] {
		t.Fatalf("前置事实应保持在最前：%v", got)
	}
	if got[1] != "data/trash 现有 0 个条目" {
		t.Fatalf("新事实应保留：%v", got)
	}
}

func TestMergeFactsEmptyAndNone(t *testing.T) {
	facts := []string{"端口 127.0.0.1:6262 可连通"}
	if got := mergeFacts(facts, "无"); len(got) != 1 {
		t.Fatalf("「无」不该加进去：%v", got)
	}
	if got := mergeFacts(facts, "  "); len(got) != 1 {
		t.Fatalf("空串不该加进去：%v", got)
	}
}

func TestMergeFactsPartialDuplicate(t *testing.T) {
	facts := []string{"路径 /root/a.go 存在（315 行，9852 字节）"}
	// 模型把事实缩短了一点（包含关系），也算重复。
	if got := mergeFacts(facts, "路径 /root/a.go 存在"); len(got) != 1 {
		t.Fatalf("包含关系应判重：%v", got)
	}
}

func TestMergeFactsRewordedSameObject(t *testing.T) {
	facts := []string{"路径 /root/a.go 存在（315 行，9852 字节）"}
	// 模型换个说法指向同一个文件：字面不同，仍是同一件事，不该再加一条。
	if got := mergeFacts(facts, "/root/a.go 存在，共 315 行、9852 字节"); len(got) != 1 {
		t.Fatalf("同一路径换个说法应判重：%v", got)
	}
	// 不同文件照常保留。
	if got := mergeFacts(facts, "路径 /root/b.go 存在（10 行）"); len(got) != 2 {
		t.Fatalf("不同路径不该误判重复：%v", got)
	}
}
