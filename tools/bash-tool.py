#!/usr/bin/env python3
"""007 bash 工具：跑一条 shell 命令（Pi bash 的对位工具）。
用法：bash-tool "<命令>"
命令整条当一个参数传（agent 的 inputs 里只放一个字符串），内部走 bash -c。
输出：命令的 stdout+stderr；退出码与命令一致。
"""
import subprocess
import sys


def main():
    if len(sys.argv) < 2:
        print("bash-tool: 缺命令。用法：bash-tool \"<命令>\"", file=sys.stderr)
        return 2
    cmd = " ".join(sys.argv[1:])
    try:
        r = subprocess.run(["bash", "-c", cmd], capture_output=True, text=True, timeout=600)
    except subprocess.TimeoutExpired:
        print("bash-tool: 命令超时（600 秒）", file=sys.stderr)
        return 124
    except Exception as e:
        print(f"bash-tool: 执行失败：{e}", file=sys.stderr)
        return 1
    out = r.stdout
    if r.stderr:
        out += ("\n--- stderr ---\n" + r.stderr) if out else r.stderr
    sys.stdout.write(out)
    if out and not out.endswith("\n"):
        sys.stdout.write("\n")
    return r.returncode


if __name__ == "__main__":
    sys.exit(main())
