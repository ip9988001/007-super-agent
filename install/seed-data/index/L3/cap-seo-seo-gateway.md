# cap-seo-seo-gateway

## 一句话
SEO gateway that audits a URL or local path and generates a fix package via chat.

## 何时用
通过TG/企微执行SEO链接或本地路径审计并生成修复包

## 怎么调
```bash
# 想复现网关那两段（不经过网关）
cd /root/super-agent-007/tools/seo-toolkit
python3 geo-seo-aeo-skill/scripts/audit.py https://target              # 段一
export CLAUDE_SEO_DATA_DIR=/root/super-agent-007/tools/seo-toolkit/claude-seo-data
python3 claude-seo/scripts/runtime.py doctor                           # 段二的正品，51ms
# 网关侧（需要 TG/企微 入口）
/seo https://example.com            # quick：audit + 一次 pi
/seo --deep https://example.com     # 现在等于 quick 加长版，别指望多跑规程
/seo --write /root/super-agent-007/work/proj   # 会改源码，先复制 .bak-YYYYMMDD-HHMM
```
本地路径目标：先找 `index.html / public/index.html / dist/index.html / src/index.html / out/index.html`，找到就 `--file`，找不到只把目录清单喂给 pi（不打分）。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
