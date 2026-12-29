# cap-code-git

## 一句话
Git VCS for auditing code changes, commit history, blame, and symbol provenance.

## 何时用
审计代码变更、提交历史和行归属，定位哪次提交引入符号

## 怎么调
```bash
git -C /path status --short        # 只看变更
git -C /path diff --stat           # 改了哪些文件、多少行
git -C /path log --oneline -20     # 近期提交
git -C /path log -S"REA_JADX_MCP_JAR" --oneline   # 哪次提交引入/删掉了这个符号（审计神器）
git -C /path blame -L 280,305 src/application/Doctor.ts   # 某段行的归属
git -C /path show --stat HEAD      # 看单次提交内容
git -C /path diff HEAD~1 --name-only
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
