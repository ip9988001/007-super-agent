# cap-code-rg

## 一句话
Fast code search with ripgrep, gitignore awareness, glob filters, and regex support.

## 何时用
在代码库中快速搜索文本或正则并过滤文件

## 怎么调
```bash
rg -n "pattern" path                 # 行号 + 内容
rg -l "pattern" path                 # 只要文件路径
rg -c "pattern" path                 # 每文件计数
rg -g '*.ts' -g '!*.test.ts' "p"     # glob 包含 / 排除
rg -t py "pattern"                   # 按文件类型
rg -S "pattern"                      # smart-case（全小写才忽略大小写）
rg -A3 -B3 "pattern"                 # 带上下文
rg -uu "pattern"                     # 连 .gitignore 一起忽略
rg -a "pattern" file                 # 二进制也搜
rg --json "p" | python3 -c "import sys,json;print(json.loads(sys.stdin.readline())['type'])"
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
