package memory

// 真实 Ollama 语义召回验收测试（L3 收尾验收 阶段 B）。
// 默认跳过：go test ./... 不依赖本机 Ollama。
// 手动跑：
//
//	ollama serve + ollama pull qwen3-embedding:0.6b
//	SA007_LIVE_OLLAMA=1 go test ./internal/memory -run TestLiveSemanticRecall -v -count=1
//
// 断言：Rebuild 后 Dim()==1024；与文档零词法重叠的问句走 Recall 能命中语义最近的那篇，
// 说明召回确实来自 /api/embed 的向量，而不是关键词匹配。

import (
	"os"
	"path/filepath"
	"testing"
)

func writeLiveDocs(t *testing.T, root string) {
	t.Helper()
	docs := map[string]string{
		filepath.Join("wiki", "concepts", "向量检索.md"):    "# 向量检索\n\nSummary: 把陈述句编码为高维浮点数组，通过比较两个数组的夹角大小，把措辞不同但主题一致的资料排到前面。\n\nembedding 会把一句话压成一串固定长度的浮点数，方向接近的句子在空间里也挨得近。检索时先对问题做同样的编码，再按夹角排序。本地服务默认监听 127.0.0.1:11434，模型是 qwen3-embedding:0.6b，输出 1024 个维度。\n",
		filepath.Join("wiki", "entities", "差旅报销.md"):    "# 差旅报销\n\nSummary: 出差产生的交通与住宿发票需在回到公司后十个工作日内提交财务审批。\n\n报销单需要附发票原件照片、行程单和审批邮件。金额超过五千元要部门负责人二次确认。\n",
		filepath.Join("wiki", "concepts", "无头浏览器抓取.md"): "# 无头浏览器抓取\n\nSummary: 在命令行里启动不显示界面的 Chromium，加载动态网页并导出渲染后的正文或截图。\n\nPlaywright 可以驱动浏览器打开页面，等待异步脚本执行完毕后读取 DOM。服务器环境要加 --no-sandbox 与 --disable-gpu。\n",
		filepath.Join("wiki", "synthesis", "午夜巡检.md"):   "# 午夜巡检\n\nSummary: 每日零点检查磁盘剩余空间、监听端口与错误日志，发现异常先重启对应服务再记录工单。\n\n巡检顺序：磁盘、进程、端口、日志。连续两次失败才升级为故障。\n",
	}
	for rel, body := range docs {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLiveSemanticRecall(t *testing.T) {
	if os.Getenv("SA007_LIVE_OLLAMA") != "1" {
		t.Skip("live Ollama 语义召回验收：设 SA007_LIVE_OLLAMA=1 且本机 ollama 已 pull qwen3-embedding:0.6b 后运行")
	}
	root := t.TempDir()
	writeLiveDocs(t, root)
	st, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	sem, err := OpenSemantic(filepath.Join(root, "vectors.db"), SemanticDefaultURL, SemanticDefaultModel)
	if err != nil {
		t.Fatalf("OpenSemantic: %v", err)
	}
	defer sem.Close()
	n, err := sem.Rebuild(root)
	if err != nil {
		t.Fatalf("Rebuild（ollama 必须已就绪）: %v", err)
	}
	if n != 4 || sem.Count() != 4 {
		t.Fatalf("Rebuild 向量化 %d 篇 / Count=%d，want 4/4", n, sem.Count())
	}
	if sem.Dim() != 1024 {
		t.Fatalf("Dim=%d，want 1024（qwen3-embedding:0.6b）", sem.Dim())
	}
	st.WithSemantic(sem.Search)

	// 该问句与 4 篇文档没有任何 2 字以上中文词重叠（keywords 只按空白/ASCII 标点切分 +
	// 中文二字滑窗，实测零命中）——词法一路必然 0 命中，能命中就只可能来自向量相似度。
	// 注意：早先用的“两段文字意思相近可以用什么办法自动分辨”里“可以”被
	// Playwright 那篇的“可以驱动浏览器”词法命中，词法 40 分 + 语义 18 分反超，
	// 不能证明纯语义排序，所以换成下面这句零词法重叠的问句。
	q := "如何度量两段表述的含义是否相同"
	kw := keywords(q)
	if len(kw) == 0 {
		t.Fatalf("测试前提失败：关键词为空")
	}
	for _, d := range []struct{ name, text string }{
		{"向量检索", "把陈述句编码为高维浮点数组，通过比较两个数组的夹角大小，把措辞不同但主题一致的资料排到前面。embedding 会把一句话压成一串固定长度的浮点数，方向接近的句子在空间里也挨得近。检索时先对问题做同样的编码，再按夹角排序。本地服务默认监听 127.0.0.1:11434，模型是 qwen3-embedding:0.6b，输出 1024 个维度。"},
		{"无头浏览器抓取", "在命令行里启动不显示界面的 Chromium，加载动态网页并导出渲染后的正文或截图。Playwright 可以驱动浏览器打开页面，等待异步脚本执行完毕后读取 DOM。服务器环境要加 --no-sandbox 与 --disable-gpu。"},
		{"差旅报销", "出差产生的交通与住宿发票需在回到公司后十个工作日内提交财务审批。报销单需要附发票原件照片、行程单和审批邮件。金额超过五千元要部门负责人二次确认。"},
		{"午夜巡检", "每日零点检查磁盘剩余空间、监听端口与错误日志，发现异常先重启对应服务再记录工单。巡检顺序：磁盘、进程、端口、日志。连续两次失败才升级为故障。"},
	} {
		if sc := score(d.text, kw); sc > 0 {
			t.Fatalf("测试前提失败：问句关键词在 %s 文档词法命中 %d 次，无法证明纯语义召回", d.name, sc)
		}
	}
	res, err := st.Recall(q)
	if err != nil {
		t.Fatalf("Recall: %v", err)
	}
	if len(res) == 0 {
		t.Fatalf("语义召回 0 命中（query=%q）", q)
	}
	if res[0].Source != "wiki/concepts/向量检索" {
		t.Fatalf("语义召回首位=%q（score=%d），want wiki/concepts/向量检索；全部=%+v", res[0].Source, res[0].Score, res)
	}
	if res[0].Score <= 0 || res[0].Score > SemanticScoreScale*semWeight/SemanticScoreScale {
		t.Fatalf("首位 score=%d 超出 0–%d", res[0].Score, semWeight)
	}

	// Search 直接看相似度：向量检索那篇必须 ≥ SemanticMinSim。
	semRes, err := sem.Search(q)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(semRes) == 0 || semRes[0].Source != "wiki/concepts/向量检索" {
		t.Fatalf("Search 结果=%+v，want 首位 wiki/concepts/向量检索", semRes)
	}
	if semRes[0].Score < int(SemanticMinSim*SemanticScoreScale) {
		t.Fatalf("相似度分 %d 低于阈值 %d", semRes[0].Score, int(SemanticMinSim*SemanticScoreScale))
	}
}
