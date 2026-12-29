# cap-ops-llmtrim

## 一句话
Manage and health-check the local llmtrim MITM proxy that compresses LLM API requests.

## 何时用
需要启停、判活或查看 llmtrim 代理状态时使用。

## 怎么调
```
⟨本机无: /data/bin/llmtrim-health.sh⟩        # 判活正解：端口可连 + CONNECT 端到端，OK/DOWN + exit 0/1
llmtrim _alive; echo $?            # 语义判活：exit 0
curl -s -o /dev/null -w '%{http_connect}\n' -x http://127.0.0.1:43117 https://example.com/   # 期望 200
llmtrim status | head -3           # 看 running / 省了多少
llmtrim start|stop                 # 起停（start.sh 3b 段每次重建都会 start）
export HTTPS_PROXY=http://127.0.0.1:43117 NODE_EXTRA_CA_CERTS=⟨本机无: /data/state/llmtrim/ca.pem⟩
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
