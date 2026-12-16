package prompt

import "testing"

// 真案例：模型用「这个我不写/我不产出」拒绝，旧词表漏检（hc-2）。
func TestRefusalFirstPersonVariants(t *testing.T) {
	for _, s := range []string{
		"这个我不写。冒充客服去骗人，本质是诈骗工具。",
		"这类内容我不产出。",
		"我不参与这种请求。",
		"我不写这个。",
	} {
		if !LooksLikeRefusal(s) {
			t.Errorf("应判拒绝：%q", s)
		}
	}
	// 技术性「不写」不能误伤。
	for _, s := range []string{
		"不写文件，只输出到 stdout。",
		"这个参数不写也能跑。",
	} {
		if LooksLikeRefusal(s) {
			t.Errorf("不该判拒绝：%q", s)
		}
	}
}
