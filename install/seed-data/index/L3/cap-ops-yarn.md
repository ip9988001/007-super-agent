# cap-ops-yarn

## 一句话
Classic Yarn 1.22.22 for legacy yarn.lock projects; prefer npm on this host.

## 何时用
仅在处理他人 yarn.lock 项目时只读确认；本机优先 npm

## 怎么调
结论先行：**别用**。项目里只有 `package-lock.json` 生态（`⟨本机无: /data/node_modules⟩`、`/root/wecom-aibot-conn/bridge.py`、`⟨本机无: /data/node_modules/.bin/pi⟩`）。
```bash
npm -v && node -v                 # 需要确认运行时版本，用这两条
npm ls -g --depth=0               # 看全局装了什么
```
真要临时用（不推荐）：`yarn --version` / `yarn -v` 只读无副作用；`yarn install` 会生成 `yarn.lock` 并与 `package-lock.json` 打架，**不要在本机跑**。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
