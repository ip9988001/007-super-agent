#!/bin/sh
# cap-code-ghidra 的入口包装器（2026-12-04）。
#
# 为什么需要：analyzeHeadless 要求前两个位置参数（项目目录、项目名），模型照
# 文档拼经常漏掉 → 直接打 usage 退出 1；项目目录不存在还会 Abort。包装器把
# 这两个位置参数固定下来，模型只需给动作参数（-import / -process / -postScript…）。
#
# 环境变量：GHIDRA_INSTALL_DIR 指定 ghidra 根目录；GHIDRA_PROJ_DIR / GHIDRA_PROJ_NAME
# 可覆盖项目位置与名字（默认 /tmp/ghproj + job，同名项目可复用）。
set -eu

GH=${GHIDRA_INSTALL_DIR:-/data/tools/ghidra/ghidra_12.2_PUBLIC}
PROJ=${GHIDRA_PROJ_DIR:-/tmp/ghproj}
NAME=${GHIDRA_PROJ_NAME:-job}

if [ ! -x "$GH/support/analyzeHeadless" ]; then
  echo "ghidra-headless: 找不到 $GH/support/analyzeHeadless（GHIDRA_INSTALL_DIR=$GH）" >&2
  exit 127
fi
mkdir -p "$PROJ"
exec "$GH/support/analyzeHeadless" "$PROJ" "$NAME" "$@"
