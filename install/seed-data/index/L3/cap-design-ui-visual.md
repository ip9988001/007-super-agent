# cap-design-ui-visual

## 一句话
Capture screenshots and compare visual regressions across viewports.

## 何时用
对页面截图并做多视口视觉回归比对

## 怎么调
```bash
# ① 最省事：一屏截图（不写脚本）
/root/super-agent-007/tools/scripts/chrome-with-nosandbox --headless=new --hide-scrollbars \
  --window-size=1280,800 --screenshot=/tmp/shot.png "https://target"

# ② 多视口 / 全页（Playwright，必须指定内核路径）
export PLAYWRIGHT_BROWSERS_PATH=/root/.cache/ms-playwright
/usr/local/bin/playwright - <<'PY'
from playwright.sync_api import sync_playwright
with sync_playwright() as p:
    b = p.chromium.launch(args=["--no-sandbox","--disable-dev-shm-usage"])
    for w,h,tag in [(390,844,"mobile"),(1280,800,"desktop")]:
        pg = b.new_page(viewport={"width":w,"height":h})
        pg.goto("https://target", timeout=30000)
        pg.screenshot(path=f"/tmp/{tag}.png", full_page=True)
PY
```
- 基线比对（同视口、同 full_page 才有意义）：`python3 -c "from PIL import Image,ImageChops as C;a=Image.open('/tmp/desktop.png').convert('RGB');b=Image.open('/tmp/desktop.new.png').convert('RGB');print(C.difference(a,b).getbbox())"`
- 回归流程：基线存 `/tmp/base/<page>-<viewport>.png` → 改样式 → 重拍 → `getbbox()` 非空即"有像素变化"（**不等于变坏**，仍要人眼过）
- 和 `/ui` 配合：先 `detect --json` 拿 `selector`，再同 viewport `pg.locator(sel).screenshot()` 精确定位

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
