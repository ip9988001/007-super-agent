# cap-ops-python

## 一句话
System Python 3.11.2 for running scripts and pip installs; no pyenv/conda.

## 何时用
运行Python脚本、安装pip包或做json格式化兜底

## 怎么调
```
python3 -V
pip3 install --break-system-packages <pkg>   # Debian 12 PEP668，必须带这个开关
python3 -m json.tool                          # 没 jq 时的兜底（本机已有 jq，见 J-jq.md）
python3 script.py --help
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
