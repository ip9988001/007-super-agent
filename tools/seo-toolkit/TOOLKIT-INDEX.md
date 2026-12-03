# seo-toolkit 工具索引（按需路由，零常驻）

- 生成时间: 2026-10-25T22:47:45
- 根目录: `/data/workspace/seo-toolkit`
- claude-seo: `v2.5.0` · 26 个 skill · 19 个 agent · 60 个 py 脚本
- geo-seo-aeo-skill: `003b514` · `scripts/audit.py`（纯标准库，零依赖）

## 环境变量（已写入 start.sh）

```
CLAUDE_PLUGIN_ROOT=/data/workspace/seo-toolkit/claude-seo
CLAUDE_SEO_DATA_DIR=/data/state/claude-seo   # 托管 venv 落这里（持久）
PLAYWRIGHT_BROWSERS_PATH=/data/cache/ms-playwright
```

## 入口命令

```bash
# 环境体检（Runtime / Python / Chromium）
/data/workspace/seo-toolkit/claude-seo/scripts/claude-seo doctor

# 跑任意内置脚本（走托管 venv，不污染系统 python）
/data/workspace/seo-toolkit/claude-seo/scripts/claude-seo run <script.py> [args]

# 零依赖确定性打分（秒级，输出 JSON）
cd /data/workspace/seo-toolkit/geo-seo-aeo-skill
python3 scripts/audit.py <url>
python3 scripts/audit.py --file <本地.html> --base-url https://example.com
```

## 26 个 skill 路由表（按需读 SKILL.md，勿全量常驻）

| skill | 用途 | SKILL.md 路径 |
|---|---|---|
| `seo` | Comprehensive SEO analysis for any website or business type. Full site audits, single-page analysis, technical SEO (crawlability, indexability, Core W | `claude-seo/skills/seo/SKILL.md` |
| `seo-agentic` | > Audit and fix agent readiness: the Lighthouse Agentic Browsing fraction, accessibility tree for agents, robots.txt and Content-Signal for AI agents, | `claude-seo/skills/seo-agentic/SKILL.md` |
| `seo-audit` | Run a full-site SEO audit and return a scored, prioritized report. Use only for site-wide checks; use seo-page for one URL or seo-technical for a tech | `claude-seo/skills/seo-audit/SKILL.md` |
| `seo-backlinks` | Analyze a site's backlink profile, anchors, toxic signals, competitors, gaps, and disavow candidates. Use only when links or referring domains are the | `claude-seo/skills/seo-backlinks/SKILL.md` |
| `seo-cluster` | > Cluster keywords by SERP overlap and design hub-and-spoke content architecture with internal links. Use for planning; `/seo cluster execute` then wr | `claude-seo/skills/seo-cluster/SKILL.md` |
| `seo-competitor-pages` | > Generate SEO-optimized competitor comparison and alternatives pages. Covers "X vs Y" layouts, "alternatives to X" pages, feature matrices, schema ma | `claude-seo/skills/seo-competitor-pages/SKILL.md` |
| `seo-content` | > Evaluate page content for usefulness, E-E-A-T, readability, thinness, and AI citation readiness, plus last-mile draft cleanup (AI-typical phrasing a | `claude-seo/skills/seo-content/SKILL.md` |
| `seo-content-brief` | > Generate competitive SEO content briefs with per-section word counts, competitor scoring, keyword placement guidance, and page-type templates. Suppo | `claude-seo/skills/seo-content-brief/SKILL.md` |
| `seo-dataforseo` | > Live SEO data via DataForSEO MCP server: SERP analysis, keyword research (volume, difficulty, intent, trends), backlink profiles, on-page analysis,  | `claude-seo/skills/seo-dataforseo/SKILL.md` |
| `seo-drift` | > SEO drift monitoring: capture baselines of SEO-critical elements, detect changes, and track regressions over time. Git for SEO: baseline, diff, and  | `claude-seo/skills/seo-drift/SKILL.md` |
| `seo-ecommerce` | > Analyze ecommerce SEO across product pages, product schema, Shopping visibility, marketplace signals, and keyword gaps. Use only for stores, catalog | `claude-seo/skills/seo-ecommerce/SKILL.md` |
| `seo-flow` | > FLOW framework integration: evidence-led SEO using the Find → Leverage → Optimize → Win loop. Surfaces stage-specific AI prompts from the FLOW knowl | `claude-seo/skills/seo-flow/SKILL.md` |
| `seo-geo` | > Audit and improve content for AI Overviews and answer engines, including citability, entity clarity, crawler access, brand signals, and passage stru | `claude-seo/skills/seo-geo/SKILL.md` |
| `seo-google` | > Google SEO APIs: Search Console (Search Analytics, URL Inspection, Sitemaps), PageSpeed Insights v5, CrUX field data with 25-week history, Indexing  | `claude-seo/skills/seo-google/SKILL.md` |
| `seo-hreflang` | > Hreflang and international SEO audit, validation, and generation. Detects common mistakes, validates language/region codes, and generates correct hr | `claude-seo/skills/seo-hreflang/SKILL.md` |
| `seo-image-gen` | AI image generation for SEO assets: OG/social preview images, blog hero images, schema images, product photography, infographics. Powered by Gemini vi | `claude-seo/skills/seo-image-gen/SKILL.md` |
| `seo-images` | > Image optimization analysis for SEO and performance. Checks alt text, file sizes, formats, responsive images, lazy loading, CLS prevention, image SE | `claude-seo/skills/seo-images/SKILL.md` |
| `seo-local` | > Audit local SEO, including Google Business Profile, NAP consistency, citations, reviews, local schema, location pages, and multi-location structure. | `claude-seo/skills/seo-local/SKILL.md` |
| `seo-maps` | > Maps intelligence for local SEO: geo-grid rank tracking, GBP profile auditing via API, review intelligence across Google/Tripadvisor/Trustpilot, cro | `claude-seo/skills/seo-maps/SKILL.md` |
| `seo-page` | > Analyze one supplied URL across on-page, content, technical metadata, schema, images, and performance. Use only for a single-page review. | `claude-seo/skills/seo-page/SKILL.md` |
| `seo-plan` | > Strategic SEO planning for new or existing websites. Industry-specific templates, competitive analysis, content strategy, and implementation roadmap | `claude-seo/skills/seo-plan/SKILL.md` |
| `seo-programmatic` | > Programmatic SEO planning and analysis for pages generated at scale from data sources. Covers template engines, URL patterns, internal linking autom | `claude-seo/skills/seo-programmatic/SKILL.md` |
| `seo-schema` | > Detect, validate, or generate Schema.org JSON-LD for a supplied page or entity. Use only when structured data or rich-result markup is requested. | `claude-seo/skills/seo-schema/SKILL.md` |
| `seo-sitemap` | > Analyze existing XML sitemaps or generate new ones with industry templates. Validates format, URLs, and structure. Use when user says "sitemap", "ge | `claude-seo/skills/seo-sitemap/SKILL.md` |
| `seo-sxo` | > Diagnose search-experience and intent mismatches using SERP page types, user stories, and persona scoring. Use when ranking problems appear intent-  | `claude-seo/skills/seo-sxo/SKILL.md` |
| `seo-technical` | > Audit technical SEO across crawlability, indexability, security, URLs, mobile, Core Web Vitals, rendering, structured data, and IndexNow. Use when t | `claude-seo/skills/seo-technical/SKILL.md` |

## audit.py 打分维度

- **seo**: title/length/ok、meta_description/length/ok、canonical、robots_meta、h1_count、heading_levels_skipped、images、images_missing_alt、internal_links、external_links、og_tags、twitter_tags
- **geo**: word_count、hedge_words_found（模糊词密度：might/could/possibly/generally/robust/scalable…）、问答/FAQ 结构提取
- **aeo**: Answer-first 前置结构、结构化数据、llms.txt 检测（需 `--base-url`）

## 19 个 agent（注意：pi 无 subagent 机制）

只作角色提示词参考，实际由主 agent 串行执行：

`seo-agentic` · `seo-backlinks` · `seo-cluster` · `seo-content` · `seo-dataforseo` · `seo-drift` · `seo-ecommerce` · `seo-flow` · `seo-geo` · `seo-google` · `seo-image-gen` · `seo-local` · `seo-maps` · `seo-performance` · `seo-schema` · `seo-sitemap` · `seo-sxo` · `seo-technical` · `seo-visual`

## 9 个可选 extension（多需 API Key，默认不启用）

`ahrefs` · `banana` · `bing-webmaster` · `dataforseo` · `firecrawl` · `matomo` · `profound` · `seranking` · `unlighthouse`

## /seo 路由约定

```
/seo <url|本地路径>                 quick（默认，180s）
/seo --deep <url|本地路径>          深度多规程（420s）
/seo --write <本地目录>             落盘改源码（先自动 .bak 备份）
/seo [flags] <目标> <附加说明>       附加说明会拼进研判提示词
```
