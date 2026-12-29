# cap-seo-geo-seo-aeo

## 一句话
Deterministic, dependency-free SEO/GEO/AEO page auditor outputs JSON facts for a URL or local HTML.

## 何时用
对单页做SEO/GEO/AEO事实体检并输出JSON

## 怎么调
```bash
cd /root/super-agent-007/tools/seo-toolkit/geo-seo-aeo-skill
python3 scripts/audit.py https://target/page                          # 直连（压缩站点会失真，见坑）
curl -sS --compressed -A "Mozilla/5.0" <url> -o /tmp/p.html           # 唯一可靠姿势：先落地
python3 scripts/audit.py --file /tmp/p.html --base-url https://target
python3 scripts/audit.py --file p.html --base-url https://t/ | python3 -m json.tool
# 只取某一维
python3 scripts/audit.py <url> | python3 -c "import json,sys;d=json.load(sys.stdin);print(d['geo'])"
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
