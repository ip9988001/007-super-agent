# cap-ops-logs

## 一句话
Inspect and troubleshoot service logs, including boot, watcher, refine, and container stdout logs.

## 何时用
排查故障时定位并查看引导、监控、精炼及容器日志

## 怎么调
```
tail -40 ⟨本机无: /data/logs/boot.log⟩            # 引导结果（每段都有"就绪"行）
tail -f ⟨本机无: /data/logs/l1-watcher.log⟩       # L1 采集是否活着（心跳 5s 一次）
grep -c "就绪" ⟨本机无: /data/logs/boot.log⟩      # 数成功段
docker logs <ctr> --tail 100            # 网关日志只能从容器外拿
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
