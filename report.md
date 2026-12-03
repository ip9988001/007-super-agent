# runtime/lang 工具清单核查 + jq 能力验证

## 1. runtime/lang 分类下的工具清单（expand 结果，共 6 个）
- cap-ops-jdk25 —— Temurin JDK 25.0.5，Ghidra 12.2 所需运行时
- cap-ops-node —— Node.js v22.23.4，网关/扩展/前端工具链唯一运行时
- cap-ops-python —— Python 3.11.2（/opt/007-venv 隔离环境，PATH 首选）
- cap-ops-uv —— uv 0.13.5，Python CLI 工具唯一安装入口
- cap-ops-yarn —— yarn 1.22.22 classic（本机未使用，仅参考）
- cap-ops-npm —— npm 10.9.9，Node 包管理器

## 2. cap-ops-jq 是否在清单里
**不在清单里。** runtime/lang 下只有上述 6 个工具，不存在 tool_id 为 cap-ops-jq 的条目。
子类说明里提到的 jq 指的是机器上装了 jq 可执行程序（jq-1.6），不等于存在名为 cap-ops-jq 的工具；按规则不能编造清单外 tool_id。

## 3. jq 实际操作验证（借 cap-ops-python 调用系统 jq 二进制）
- `jq --version` -> jq-1.6
- 命令：`jq -c '.[] | select(.v>1)'`，输入 `[{"v":1},{"v":2},{"v":3}]`
- 返回码 0，输出：`{"v":2}` / `{"v":3}`（两行）
- 结论：jq 1.6 二进制可用、过滤表达式工作正常，只是没有被封装成 cap-ops-jq 工具。

## 4. 结论与替代方案
1) cap-ops-jq **不在** runtime/lang 工具清单里。
2) 需要 jq 能力时，用 cap-ops-python（subprocess 调 jq）或 cap-ops-bash（直接跑 jq 管道）实现，效果等价。
