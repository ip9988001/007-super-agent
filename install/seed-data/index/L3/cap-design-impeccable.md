# cap-design-impeccable

## 一句话
Offline deterministic design anti-pattern detector for HTML, CSS, JSX, TSX, files, and URLs.

## 何时用
检测页面 UI 设计反模式并输出问题清单

## 怎么调
```bash
IMP=/root/.pi/agent/skills/impeccable/scripts/impeccable
export IMPECCABLE_BROWSER=/usr/local/bin/chrome-nosandbox   # root 跑 chromium 必须走这个 wrapper（内含 --no-sandbox --disable-dev-shm-usage）
$IMP detect --json README.html                  # 静态，0.06s
$IMP detect --json --viewport 390x844 <目标>     # 移动端 pass（同一 URL 结果会变：example.com 桌面 2 条 → 390 宽 0 条）
$IMP detect --json --scope type|layout <目标>    # 只有这两个 scope（无 quality，加了反而漏报）
$IMP detect --json --no-design-system <目标>     # 屏蔽本地 DESIGN.md 的 tokens 比对
$IMP ignores list|add-value overused-font Inter  # 逐条豁免（写 .impeccable/config.json）
$IMP context                                     # 输出 NO_PRODUCT_MD / RESOLVED_CONTEXT 等结构化指令
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
