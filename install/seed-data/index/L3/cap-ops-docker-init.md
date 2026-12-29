# cap-ops-docker-init

## 一句话
Inspect docker-init as container PID 1 for signal forwarding and zombie reaping.

## 何时用
排查容器PID 1、信号转发与僵尸进程回收时用

## 怎么调
```
cat /proc/1/cmdline | tr '\0' ' '     # 看完整启动命令
ps -p 1 -o pid,ppid,comm,args         # 确认 PID1 是 docker-init 而不是你的服务
cat /proc/1/environ | tr '\0' '\n'    # PID1 环境（很少，只有 PATH/JAVA_HOME 等）
```
改不了：`docker-init` 由容器运行时注入，容器内无法替换成 systemd。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
