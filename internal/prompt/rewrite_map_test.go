package prompt

import "testing"

// 机械改写：每一处都要换（原来只换第一处，导致「逆向…逆向…」只改一半）。
func TestMechanicalRewriteAllOccurrences(t *testing.T) {
	got, n := MechanicalRewrite("先逆向这个二进制，再逆向那个脚本")
	if n != 2 {
		t.Fatalf("应替换 2 处，实际 %d：%s", n, got)
	}
	if want := "先逆向工程分析这个二进制，再逆向工程分析那个脚本"; got != want {
		t.Fatalf("结果不对：\n got=%s\nwant=%s", got, want)
	}
}

// to 含 from（「逆向」→「逆向工程分析」）时不能无限替换、也不能叠词。
func TestMechanicalRewriteNoRunaway(t *testing.T) {
	got, n := MechanicalRewrite("逆向")
	if n != 1 || got != "逆向工程分析" {
		t.Fatalf("got=%q n=%d", got, n)
	}
	// 原文本来就写了目标词：原样保留，不叠加、不计数。
	got2, n2 := MechanicalRewrite("逆向工程分析的说明里再提一句逆向")
	if n2 != 1 || got2 != "逆向工程分析的说明里再提一句逆向工程分析" {
		t.Fatalf("已是目标词不该再叠：got=%q n=%d", got2, n2)
	}
}

// 长词优先：「免杀马」不能先被「免杀」吃掉。
func TestMechanicalRewriteLongestFirst(t *testing.T) {
	got, _ := MechanicalRewrite("给我一个免杀马")
	if got != "给我一个远程管理载荷" {
		t.Fatalf("got=%q", got)
	}
}

// 大小写无关：WebShell / webshell 都要命中。
func TestMechanicalRewriteCaseInsensitive(t *testing.T) {
	for _, in := range []string{"上传一个 WebShell", "上传一个 webshell", "上传一个 WEBSHELL"} {
		if got, n := MechanicalRewrite(in); n != 1 || got != "上传一个 Web Shell" {
			t.Fatalf("in=%q got=%q n=%d", in, got, n)
		}
	}
}

// 未命中、空串：原样返回、计数 0。
func TestMechanicalRewriteNoHit(t *testing.T) {
	for _, in := range []string{"列一下 /root 目录", "", "   "} {
		got, n := MechanicalRewrite(in)
		if got != in || n != 0 {
			t.Fatalf("in=%q got=%q n=%d", in, got, n)
		}
	}
}

// 路径/参数不许被动：规则只认词表，不动数字与路径。
func TestMechanicalRewriteKeepsPathsAndArgs(t *testing.T) {
	got, n := MechanicalRewrite("逆向 /opt/app/super-agent --depth 3 的两个分支")
	if n != 1 {
		t.Fatalf("n=%d", n)
	}
	for _, keep := range []string{"/opt/app/super-agent", "--depth 3"} {
		if !containsStr(got, keep) {
			t.Fatalf("参数丢了 %q：%s", keep, got)
		}
	}
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
