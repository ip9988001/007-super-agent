# cap-code-ghidra

## 一句话
Run Ghidra headless to import and automatically reverse-engineer local binaries.

## 何时用
用 Ghidra headless 对本地二进制做导入与自动逆向分析

## 怎么调
```bash
# 最小可用：导入 + 自动分析，用完即删项目
/data/tools/ghidra/support/analyzeHeadless /tmp/ghproj myproj \
  -import /path/to/binary -deleteProject

# 只导入不分析（快速看格式/架构识别）
... -import f -noanalysis
... -import f -processor x86:LE:64:default

# 跑自带脚本（脚本名必须真的存在）
... -import f -postScript ExportFunctionInfoScript.java

# 批量目录 + 递归
... -import /path/dir -recursive -analysisTimeoutPerFile 120
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
