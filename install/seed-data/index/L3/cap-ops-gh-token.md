# cap-ops-gh-token

## 一句话
Manage GitHub CLI auth and restore the persisted GITHUB_TOKEN after container rebuilds.

## 何时用
管理或恢复 GitHub CLI token 登录态

## 怎么调
```
export GH_TOKEN=$(cat /etc/super-agent/.env 的 GITHUB_TOKEN)   # shell 里想手动用时
gh auth status                                # 先看是否已登录
gh api user -q '.login'                       # 任意 REST 端点
gh api graphql -f query='{viewer{login}}'
gh search repos "kw" --limit 10 --json fullName,stargazersCount
gh auth login --with-token < /etc/super-agent/.env 的 GITHUB_TOKEN   # 重建后的复登动作
```
`start.sh` 2h 段：`gh auth status` 失败才用持久 token 复登，然后才跑 rea setup。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
