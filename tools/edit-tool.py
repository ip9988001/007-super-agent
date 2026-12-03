#!/usr/bin/env python3
"""007 edit 工具：替换文件里的一段文字（Pi edit 的对位工具）。
用法：edit-tool <文件绝对路径> <旧文字> <新文字>
只替换第一次出现的旧文字。旧文字找不到时退出码 1。
输出：替换了哪一段、在第几行。
"""
import sys


def main():
    if len(sys.argv) < 4:
        print("edit-tool: 缺参数。用法：edit-tool <文件绝对路径> <旧文字> <新文字>", file=sys.stderr)
        return 2
    path = sys.argv[1]
    old = sys.argv[2]
    new = sys.argv[3]
    try:
        with open(path, encoding="utf-8") as f:
            text = f.read()
    except OSError as e:
        print(f"edit-tool: 读失败：{e}", file=sys.stderr)
        return 1
    if old == "":
        print("edit-tool: 旧文字不能为空", file=sys.stderr)
        return 2
    idx = text.find(old)
    if idx < 0:
        print(f"edit-tool: 未找到旧文字（前 80 字）：{old[:80]!r}", file=sys.stderr)
        return 1
    lineno = text.count("\n", 0, idx) + 1
    text = text[:idx] + new + text[idx + len(old):]
    try:
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)
    except OSError as e:
        print(f"edit-tool: 写失败：{e}", file=sys.stderr)
        return 1
    print(f"edit-tool: 已替换 {path} 第 {lineno} 行附近一段（{len(old)} 字 → {len(new)} 字）")
    return 0


if __name__ == "__main__":
    sys.exit(main())
