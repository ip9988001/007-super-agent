#!/usr/bin/env python3
"""007 find 工具：按名字找文件（Pi find 的对位工具）。
用法：find-tool <目录> [名字模式]
名字模式用 shell 通配（*.go、*.md 等），默认 *。递归找，最多 200 条。
输出：每行一个文件绝对路径。
"""
import fnmatch
import os
import sys


def main():
    if len(sys.argv) < 2:
        print("find-tool: 缺参数。用法：find-tool <目录> [名字模式]", file=sys.stderr)
        return 2
    root = sys.argv[1]
    pat = sys.argv[2] if len(sys.argv) > 2 else "*"
    if not os.path.isdir(root):
        print(f"find-tool: 不是目录：{root}", file=sys.stderr)
        return 1
    hits = []
    for dirpath, dirnames, filenames in os.walk(root):
        # 跳过 .git，减少噪音
        if ".git" in dirnames:
            dirnames.remove(".git")
        for name in filenames:
            if fnmatch.fnmatch(name, pat):
                hits.append(os.path.join(dirpath, name))
                if len(hits) >= 200:
                    print(f"find-tool: 超过 200 条，只列前 200 条", file=sys.stderr)
                    break
        if len(hits) >= 200:
            break
    for h in hits:
        print(h)
    print(f"find-tool: 共 {len(hits)} 条", file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
