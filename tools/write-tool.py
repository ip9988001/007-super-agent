#!/usr/bin/env python3
"""007 write 工具：把内容写进文件（Pi write 的对位工具）。
用法：write-tool <文件绝对路径> <内容>
内容整段当一个参数传。父目录不存在时自动建。覆盖写。
输出：写了多少字节到哪。
"""
import os
import sys


def main():
    if len(sys.argv) < 3:
        print("write-tool: 缺参数。用法：write-tool <文件绝对路径> <内容>", file=sys.stderr)
        return 2
    path = sys.argv[1]
    content = sys.argv[2]
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)
    try:
        with open(path, "w", encoding="utf-8") as f:
            f.write(content)
    except OSError as e:
        print(f"write-tool: 写失败：{e}", file=sys.stderr)
        return 1
    print(f"write-tool: 已写 {len(content.encode('utf-8'))} 字节到 {path}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
