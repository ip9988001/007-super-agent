# cap-ops-jq

## 一句话
Command-line JSON processor for slicing, filtering, and aggregating JSON data.

## 何时用
命令行解析、过滤、聚合 JSON 数据

## 怎么调
```
jq -c '.a.b|add'                 # 紧凑输出 + 聚合
jq -r '.items[].name'            # 裸字符串（无引号，可进 shell 管道）
jq '.[] | select(.score>0.8)'    # 过滤
jq -s '.'                        # slurp：把多行 JSON 合成数组
curl -s URL | jq -r '.data[].id' # 抓取链标配（见 01-取数与抓取/C-curl-jq.md）
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
