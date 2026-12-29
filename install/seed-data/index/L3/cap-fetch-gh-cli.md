# cap-fetch-gh-cli

## 一句话
GitHub CLI for authenticated API queries and repo search; currently unusable without GH_TOKEN.

## 何时用
仅设 GH_TOKEN 后用于 GitHub API 抓取或仓库搜索

## 怎么调
```bash
# 当前唯一能用的是"不需要 API"的子命令（本地/纯 git）
gh --version
gh --help
gh completion -s bash

# 登录后才可用（现在跑会报错）
gh auth login --with-token < token.txt      # 或 export GH_TOKEN=ghp_xxx
gh api repos/OWNER/REPO --jq '.stargazers_count'
gh search repos "关键词" --limit 10
gh repo clone OWNER/REPO

# 不想登录时的等价替代（已验证可用）
agent-reach github read OWNER/REPO          # 走 github-api，无需 token
agent-reach github search "关键词" --limit 5
curl -s https://api.github.com/repos/OWNER/REPO | python3 -m json.tool | head -30
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
