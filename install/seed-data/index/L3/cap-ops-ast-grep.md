# cap-ops-ast-grep

## 一句话
AST-based code search and rewrite for security pattern audits and bulk fixes.

## 何时用
按AST结构搜索或批量改写代码，审计危险模式

## 怎么调
```
ast-grep run -p 'pattern' -l <lang> <path>              # 结构搜索
ast-grep run -p 'eval($A)' -r 'safe($A)' -l py --update-all .   # 批量改写
ast-grep run -p 'console.log($$$)' -l js -A             # -A/-B/-C 带上下文
ast-grep run -p 'pattern' -l ts --json=stream           # 机器可读
ast-grep new                                            # 建项目（scan 才需要）
ast-grep scan                                           # 按 sgconfig.yml 跑规则集
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
