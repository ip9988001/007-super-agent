# cap-ops-node

## 一句话
Node.js v22 runtime for gateway, pi extensions, and frontend toolchain.

## 何时用
运行 JavaScript/Node.js 服务、CLI 与前端工具链

## 怎么调
```
node -v
npm ls -g --depth=0        # 看全局装了什么
npm i -g @ast-grep/cli     # 全局 CLI（不持久，见坑）
node /root/wecom-aibot-conn/bridge.py  # 容器主进程（start.sh 5 段 exec 它）
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
