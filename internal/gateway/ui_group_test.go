package gateway

import (
	"strings"
	"testing"
)

// TestSidebarWorkspaceGroupingMarkup：WebUI 左侧按工作区分组的标记存在：
// 工作区容器、可折叠分组、AGENT-协作区 常驻置底 dock、折叠状态持久化。
func TestSidebarWorkspaceGroupingMarkup(t *testing.T) {
	html := string(uiHTML)
	for _, want := range []string{
		"AGENT-协作区", "ws-agent-dock", "ws-scroll", "data-g-toggle",
		"sessGroupCollapsed", "wsLabel", "📁", "🤖",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("ui.html missing %q", want)
		}
	}
	// 对话 / 轨迹 双视图（对齐 DSH）：页签、渲染函数、原话提取与运行中气泡。
	for _, want := range []string{
		`data-vtab="chat"`, `data-vtab="traj"`, `>对话<`, `>轨迹<`,
		"initViewTabs", "setViewTab", "renderChatHtml", "renderTrajHtml",
		"cleanUserText", "original_text", "updateChatRunning", "data-chat-act",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("ui.html missing view-tab marker %q", want)
		}
	}
	// 阶段 17：环境自检/自动修复入口（侧栏按钮 + 弹窗 + API 调用 + SSE 刷新）。
	for _, want := range []string{
		`id="btnDoctor"`, `id="doctorPanel"`, `id="btnDoctorRepair"`, `/env/doctor`, `/env/repair`, `repairEnv`, `type==="env"`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("ui.html missing env doctor marker %q", want)
		}
	}
	// 阶段 18：右上角开灯/关灯按钮 + 全黑背景主题（localStorage 记忆、首屏防白闪）。
	for _, want := range []string{
		`id="btnTheme"`, "theme-black", "toggleTheme", "updateThemeBtn", `localStorage.getItem("theme")`,
		"关灯（全黑背景）", "开灯（恢复浅色背景）",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("ui.html missing black-theme marker %q", want)
		}
	}
	// 阶段 19：会话卡片状态圆点（未读绿/已读白/报错红/执行中蓝）+ 新会话欢迎页
	// （Logo、能力清单、逐字循环变色就绪提示）与已读接口调用。
	for _, want := range []string{
		"sessDot", "dot.unread", "dot.read", "dot.running", "markCurrentRead", "/read",
		"welcomeHtml", "WELCOME_CAPS", "startWelcomeTyping", "stopWelcomeTyping",
		"welcomeReadyText", "一款以您的意志为先的智能体", "007-AGENT",
		"您的007已就绪！正在静候您的任何指令！", "readyColor", "font-size:30px",
		"逆向与破解", "渗透与攻防", "破甲",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("ui.html missing stage19 marker %q", want)
		}
	}
	// 阶段 21：右上角工具配置箱按钮 + 弹窗 + 36 项检测/安装接口 + SSE 进度。
	for _, want := range []string{
		`id="btnToolbox"`, `id="toolboxPanel"`, `id="btnTbxInstallAll"`,
		"loadToolbox", "installToolboxItem", "installToolboxMissing", "installToolboxAll",
		"/toolbox/check", "/toolbox/install", `type==="toolbox"`, "tbx-badge", "tbx-facts",
		"一键补齐缺失（便携工具）", "一键安装全部（含安装器）", "工具配置箱",
		`download_only:true`, `{all:true}`, "install-all-tools.bat",
		"是什么", "功能", "用途",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("ui.html missing toolbox marker %q", want)
		}
	}
	// 对话页不能再直接把整段任务书当用户消息显示。
	if strings.Contains(html, "truncateText(r.task_text, 400)") {
		t.Fatal("chat view still renders raw task_text as user message")
	}
	// AGENT-协作区 必须在渲染模板里位于工作区滚动区之后（置底）。
	start := strings.Index(html, "box.innerHTML = ")
	if start < 0 {
		t.Fatal("renderSessions template not found")
	}
	renderPart := html[start:]
	iScroll := strings.Index(renderPart, "ws-scroll")
	iDock := strings.Index(renderPart, "ws-agent-dock")
	if iScroll < 0 || iDock < 0 || iScroll > iDock {
		t.Fatalf("AGENT dock must come after workspace scroll (scroll=%d dock=%d)", iScroll, iDock)
	}
}
