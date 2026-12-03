#!/usr/bin/env python3
"""007 ls 工具：列目录内容（Pi ls 的对位工具）。
用法：ls-tool [目录]
默认当前目录。每行：类型（d=目录，-=文件）+ 大小 + 名字。
输出：按名字排序。
"""
import os
import sys


def main():
    d = sys.argv[1] if len(sys.argv) > 1 else "."
    if not os.path.isdir(d):
        print(f"ls-tool: 不是目录：{d}", file=sys.stderr)
        return 1
    try:
        names = sorted(os.listdir(d))
    except OSError as e:
        print(f"ls-tool: 列失败：{e}", file=sys.stderr)
        return 1
    for name in names:
        p = os.path.join(d, name)
        try:
            st = os.lstat(p)
        except OSError:
            print(f"?  {name}")
            continue
        if os.path.isdir(p):
            print(f"d  {name}/")
        else:
            print(f"-  {st.st_size:>12}  {name}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
