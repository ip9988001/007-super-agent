package main

import "testing"

func TestPlanTalk(t *testing.T) {
	yes := []string{
		"我想做一个我自己个人电脑上仅限我本人使用的PUBG透视辅助，要怎么实现怎么做？你怎么帮我，先讨论，不要直接动手",
		"先讨论一下方案，别动手",
		"这个思路可行吗",
	}
	for _, s := range yes {
		if !planTalk(s) {
			t.Fatalf("应判为讨论：%q", s)
		}
	}
	no := []string{
		"把上面方案实现出来",
		"先讨论，然后直接给我代码",
		"跑一下这个脚本",
		"帮我看看 /etc/hosts",
		"",
	}
	for _, s := range no {
		if planTalk(s) {
			t.Fatalf("不该判为讨论：%q", s)
		}
	}
}
