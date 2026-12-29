# PUBLISHING.md — 发布到 GitHub：步骤与发布前检查

本文件只写发布流程与检查清单，**本次会话没有执行任何 `git push`**，也没有改动 `main`。

## 1. 分支现状（审计时）

| 分支 | 指向 | 说明 |
| --- | --- | --- |
| `main` | `a51139f` | 原始基线（用户提供的源码，无 Windows 原生适配） |
| `feat/windows-native` | `37c957d` + 本轮发布收尾提交 | Windows 原生版：L1 执行层 / L2 安装 / L3 服务化·计划任务·升级回滚·恢复脚本 + CI |

- 本地**没有 remote**（`git remote -v` 为空）。
- `main` 是 `feat/windows-native` 的祖先，可直接快进合并（`git merge-base --is-ancestor main HEAD` 退出 0，领先 32 个提交）。

## 2. 发布前检查清单

| 检查项 | 状态 | 说明 |
| --- | --- | --- |
| 跟踪文件里无 `.env` / `data/` / `memories/` / `secrets/` / `credentials/` / `*.db*` / `*.exe` / `bin/` / `.smoke-data/` / `.codegraph/` / `dl/` | ✅ | `git ls-files` 逐条核对；仅有模板 `install/super-agent.env.example`、`install/env-snapshot.example.json` |
| 密钥扫描（工作树 + 全部历史提交） | ✅ 0 真实命中 | 仅测试夹具里的假 key：`internal/sanitize/*_test.go`、`internal/llm/prompt_dump_test.go`、`verify-windows.ps1`（`sk-verify-…` 假值，历史里同样只有这一条假值） |
| `.gitignore` 覆盖敏感/运行期产物 | ✅ | `.env`、`.env.*`、`data/`、`memories/`、`secrets/`、`credentials/`、`*.db*`、`*.sqlite*`、`*.pem`、`*.key`、`*.p12`、`*.pfx`、`.codegraph/`、`bin/`、`.smoke-data/`、`dl/`、`*.exe`、`install/env-snapshot.json`、`env-snapshot.json` |
| `LICENSE` | ✅ | MIT License |
| `README.md` Windows 快速开始 | ✅ | clone → `install-windows.ps1` → 填 `.env`（`PROMPT_KEY` / `DEEPSEEK_API_KEY`）→ `install-service.ps1` → `install-tasks.ps1` / `install-ollama.ps1` → `http://127.0.0.1:6262/`；附参数表与 `-Tools core`（10 项）/ `-Tools all`（39 项）说明 |
| `.github/workflows/ci.yml` | ✅ | `windows-latest` + `ubuntu-latest`：`go build ./...` / `go vet ./...` / `go test ./... -count=1`；与当前 HEAD 兼容（OS 专属测试均带 `//go:build windows` / `!windows`） |
| 本地回归 | ✅ | windows + linux 交叉 `go build ./...`、`go vet`、`go test ./... -count=1`（23 包 0 FAIL）、`verify-windows.ps1`（25 PASS / 0 FAIL） |
| 全新 clone 安装冒烟 | ✅ | 见第 5 节 |
| 仓库体积与 `tools/` 入库决策 | ⚠️ 待确认 | 见第 4 节 |

## 3. 推送到 GitHub

### 3.1 创建仓库

在 GitHub 网页 **New repository** 建一个**空仓库**（不要勾选 Add README / .gitignore / LICENSE，避免首次推送冲突）；或用 CLI：

```powershell
gh repo create ip9988001/007Agent-Win --public   # 如用其它 owner/repo 可替换
```

### 3.2 绑定 remote 并推送

```powershell
git remote add origin https://github.com/ip9988001/007Agent-Win.git
git push -u origin main
git push -u origin feat/windows-native
```

鉴权：先 `gh auth login`，或使用 Git credential manager / PAT。**不要把 token 写进 remote URL 或仓库文件。**

### 方案 A（推荐）：把 Windows 版合并进 `main`

`main` 是 `feat/windows-native` 的祖先，可直接快进，无合并提交：

```powershell
git checkout main
git merge --ff-only feat/windows-native
git push -u origin main
git push -u origin feat/windows-native   # 可选：保留分支
```

### 方案 B：`main` 保持原始基线，把 `feat/windows-native` 设为默认分支

```powershell
git push -u origin feat/windows-native
git push -u origin main
gh api -X PATCH repos/ip9988001/007Agent-Win -f default_branch=feat/windows-native
# 或 GitHub 网页：Settings → Branches → Default branch → feat/windows-native
```

注意：默认分支改成 `feat/windows-native` 后，`git clone` 默认拿到的就是 Windows 原生版；`main` 仍停在 `a51139f` 基线。

> 两种方案都**尚未执行**。需要你提供：GitHub 仓库 URL、可用的推送凭据（`gh auth` 登录或 PAT），并确认选 A 还是 B。

## 4. 发布前需要拍板：`tools/` 与 `tools-seed/` 是否留在公开仓库

当前 `git ls-files` 统计（审计时）：

- 跟踪文件 **4642** 个，总计约 **79.6 MB**；
- 其中 `tools/` **2940** 个文件、约 65.5 MB；`tools-seed/` **862** 个文件、约 13.2 MB（两者大量重复：skills、seo-toolkit、design-md、capabilities、parked-extensions）；
- 最大跟踪文件 `tools/ctxread`（5,146,972 字节，无扩展名的已编译二进制）；其后是 `tools/…/demo.gif`（约 1.5 MB）、`tools/skills/design-taste-frontend/…` 图片与脚本等；
- `README.md` 的「公开库里有什么、没有什么」仍写着「工具种子（`tools/`）不在公开库里」，与当前跟踪状态**不一致**。

两种处理，二选一（发布前决定）：

1. **不把种子放进公开库**：`git rm -r --cached tools tools-seed`（同时从工作树移除需另行确认），README 保持原口径；
2. **保留种子**：更新 README 该节，并确认 `tools/` 内第三方 skill 素材/图片的许可证与来源允许再分发。

## 5. 全新 clone 安装冒烟（2026-12-27 实跑）

全部在 `C:\_007_fresh` 临时目录实跑：非默认路径、非默认端口 `127.0.0.1:6299`、`-SkipOllama`，未触碰 `C:\sa007` 与生产服务；测完已清理。

- **克隆**：`git clone X:\000777\win-007 C:\_007_fresh\repo` → HEAD `e356066`，4643 个文件，无 `.env` / `data/` / `bin/` 等未跟踪物，耗时 7.9 s。
- **安装（run1，宿主 PATH 已含全部工具）**：`install-windows.ps1 -InstallDir C:\_007_fresh\sa007 -ToolsDir C:\_007_fresh\tools -DataDir C:\_007_fresh\data -EnvFile C:\_007_fresh\env\sa007.env -PlaywrightDir C:\_007_fresh\ms-playwright -OllamaDir C:\_007_fresh\ollama -OllamaModelsDir C:\_007_fresh\ollama-models -SkipOllama -Tools core` → exit 0，约 45 s；`super-agent.exe` 19,746,304 字节；种子 `131:131`（复制 143 个文件）；`.env` 模板生成（`-EnvFile` 目录不存在时脚本自动建目录）；`install-report.json` 13 项 = ok 3 / present 10（工具检测到已在 PATH，未下载）。
- **安装（run2，干净 PATH 只留 Go + 系统目录，走真实下载）**：exit 0，约 2 分钟。下载并安装 7 项：git 57.3 MB / 20.5 s（2.80 MB/s）、node 34.0 MB / 13.4 s（2.53 MB/s）、uv 14.6 MB / 6.4 s（2.29 MB/s）、yt-dlp 17.1 MB / 6.2 s（2.73 MB/s）、gitleaks 8.0 MB / 3.1 s（2.60 MB/s）、rg 1.7 MB / 1.4 s（1.21 MB/s）、jq 3.4 MB / 2.0 s（1.72 MB/s）；python3 安装包 24.2 MB / 8.7 s 下载成功但安装跳过；present 2（curl、npm）；**failed 1：python3**（`C:\_007_fresh\tools\python311` 下没有 python.exe）。原因：本机 HKCU `Software\Python\PythonCore\3.11` 已注册到 `X:\000777\tools\python311`，python.org 安装器识别到已有 3.11 后直接返回 0；真正干净的机器没有这个注册表项。安装报告如实标了 failed。
- **启动（run1 exe）**：临时 env 由 `X:\000777\super-agent.env` 静默拷贝（只覆盖 `DATA_DIR`、`LISTEN_ADDR=127.0.0.1:6299`、`CHROME_PATH`、`OLLAMA_MODELS`、`BACKUP_ENABLED=0`、`BACKUP_REPO_DIR`，不打印值）；`SUPER_AGENT_ENV`/`SUPER_AGENT_ENV_FILE` 指向临时 env、`SUPER_AGENT_REPO_ROOT` 指向 clone；`GET /` → 200、`GET /sessions` → 200（`[]`）；日志 `registry ready: 131 entries`、`gateway ready: listening 127.0.0.1:6299`、`llm ready: model=deepseek-flash (key found, value never logged)`；`watchdog check: 105 checked, 105 ok, 0 broken, 26 skipped`（宿主 PATH 有 X: 工具）。未调 `POST /wake`（避免真实模型调用）。
- **启动（run2 exe，干净 PATH、仅临时目录工具）**：同样 `GET /` 200、`/sessions` 200；`registry ready: 131 entries`、`gateway ready: listening 127.0.0.1:6299`；`watchdog check: 105 checked, 61 ok, 44 broken, 26 skipped`（只装 core 10 项且 python3 缺失，非核心工具未装 → broken 属预期）；`registry probe: 71 checked, 27 ok, 44 failed`。
- **清理**：两个临时 exe 已 `Stop-Process`，端口 6299 无监听；机器/用户级环境变量按安装前快照恢复（14 项，PATH 已无 `_007_fresh`）；`C:\_007_fresh` 与备份文件删除；无临时计划任务/服务残留；`X:\000777\restore-session.ps1 -Check` → `[restore RESULT] CHECK_OK`；生产 `http://127.0.0.1:6262/` → 200。

**结论**：从仓库 clone → 按参数（与默认 `C:` 布局同构）安装 → `go build` 出 exe → 启动 WebUI 全链路通过。两个注意点：① 干净机器需要 Go 1.26+（README 已补前置）；② 本机复测时 python3 因既有 PythonCore 注册表被安装器跳过，干净机器无此问题。

## 6. 发布流程（阶段 8：预编译 Release + 一行式安装）

预编译版让终端用户**免 Go、免 Git、免 PROMPT_KEY**：CI 在 Windows runner 上用仓库 Secret `PROMPT_KEY` 作为 ldflags 注入内置兜底（`var builtinPromptKey string`），再打出 `007Agent-Win-win64.zip` 挂到 GitHub Release。运行时优先级：环境变量 `PROMPT_KEY` → 内置 `builtinPromptKey` → 都没有则启动报错（源码构建的原行为不变）。

### 6.1 一次性准备：配置仓库 Secret `PROMPT_KEY`

值 = `scripts/seal-prompts` 封存 `internal/prompt/assets_gen.go` 时用的那把 `PROMPT_KEY`（与本机 `super-agent.env` 里的相同；换了 key 必须重封资产、更新 Secret、重新发 tag，否则旧 exe 解不开新密文）。

```powershell
# 方式 A：gh CLI（交互粘贴，别写进命令行历史/脚本）
gh secret set PROMPT_KEY --repo ip9988001/007Agent-Win
# 方式 B：GitHub 网页 → Settings → Secrets and variables → Actions → New repository secret
#    Name: PROMPT_KEY     Secret: <PROMPT_KEY 真值>
```

Secret 只被 workflow 以环境变量 `$env:PROMPT_KEY` 传给 `go build -ldflags "-s -w -X 007-super-agent/internal/prompt.builtinPromptKey=$env:PROMPT_KEY"`；日志不 echo 值，`RELEASE-WIN64.txt` 只写 `builtin_prompt_key=yes|no`。**注意**：`-X` 注入的值会以明文字符串出现在 exe 里（Go ldflags 的已知妥协），所以 Release 资产只应发到可信的私有/受控仓库；公开分发前请评估。

### 6.2 发布步骤

1. **配置 Secret**：见 6.1（缺 Secret 也能构建成功，但 `builtin_prompt_key=no`，workflow 会打 warning）。
2. **推 `main`**：把 `feat/windows-native` 合并进 `main` 并推送（见 §3），确认 `.github/workflows/ci.yml` 与 `release.yml` 都已在 `main` 上。
3. **打 tag 触发发布**：

   ```powershell
   git checkout main
   git pull --ff-only
   git tag -a v1.0.0 -m "007Agent-Win v1.0.0"
   git push origin v1.0.0
   ```

   `release.yml` 在 `windows-latest` 上：checkout → setup-go（`go-version-file: go.mod`）→ `go build -ldflags ... -o dist/super-agent.exe ./cmd/super-agent`（+ `ctxread.exe`）→ 组装 `007Agent-Win-win64/`（`git archive HEAD` 工作树 + `bin/super-agent.exe` + `bin/ctxread.exe` + `RELEASE-WIN64.txt`）→ `Compress-Archive` 出 `dist/007Agent-Win-win64.zip` → `softprops/action-gh-release@v2` 建 Release（`generate_release_notes: true`，`permissions: contents: write`）。
   演练流水线可用 `workflow_dispatch`（手动触发）：产物挂到 `v0.0.0-dev-build<N>` 的 prerelease。
4. **确认 `install.ps1` 的 `$Repo` 默认值**：仓库根 `install.ps1` 的 `param([string]$Repo = 'ip9988001/007Agent-Win')` 已指向实际仓库；fork 或改用其它 owner 时改默认值或调用时传 `-Repo <owner>/007Agent-Win`。

   ```powershell
   # 如改用其它 owner（例：acme），替换默认值并保持 UTF-8 BOM
   (Get-Content .\install.ps1 -Raw -Encoding UTF8).Replace("'ip9988001/007Agent-Win'", "'acme/007Agent-Win'") |
     Set-Content .\install.ps1 -Encoding UTF8 -NoNewline
   # 注意：install.ps1 必须保持 UTF-8 with BOM（PS 5.1 读无 BOM 中文脚本会乱码）
   git commit -am "chore(install): point bootstrap to real repo owner"
   git push origin main
   ```
5. **验收一行式命令**（干净 Windows 10/11 64 位，管理员 PowerShell，无需 Go/Git/PROMPT_KEY）：

   ```powershell
   irm https://raw.githubusercontent.com/ip9988001/007Agent-Win/main/install.ps1 | iex
   ```

   验收点：Release 页有 `007Agent-Win-win64.zip`；zip 里 `RELEASE-WIN64.txt` 的 `builtin_prompt_key=yes`；安装日志里 `super-agent.exe prebuilt ...（未调用 go build）`；`.env` 写入 `DEEPSEEK_API_KEY=sk-placeholder-set-in-webui`（或交互输入的真 key）且**没有** `PROMPT_KEY=` 行；服务起来后 `GET http://127.0.0.1:6262/` 返回 200；`%ProgramData%\super-agent\data\logs\super-agent.log` 有 `registry ready: 131 entries` 与 `gateway ready`。

### 6.3 fork / 源码构建的差异

- **fork 仓库**：要自己配 Secret `PROMPT_KEY`（或自己重新封存提示词资产得到新 key），否则打出的 Release exe 没有内置 key；`install.ps1 -Repo <你的owner>/<你的repo>` 可直接指向 fork。
- **源码构建（`git clone` + `install-windows.ps1` / `go build`）**：不带内置 key，必须设环境变量 `PROMPT_KEY`（`.env` 或系统环境变量），与 1b 之前完全一致。
- **源码克隆里有 `bin\super-agent.exe`**：`install-007.ps1` 默认直接复制、不调用 `go build`（改代码后要重装请加 `-ForceBuild`）；也可显式 `-PrebuiltExe <path>`。

## 7. 单文件安装器与 Release 资产（v1.0.2 起）

从 **v1.0.2** 起，每个 Windows Release 同时发布两个资产，原有 `007Agent-Win-win64.zip` 与一行式 `irm ... | iex` 均保留：

| 资产 | 说明 |
| --- | --- |
| `007Agent-Win-win64.zip` | 预编译 zip：完整仓库树 + `bin/super-agent.exe` + 根 `install.ps1` + `RELEASE-WIN64.txt`。供一行式 bootstrap 与手动离线安装使用。 |
| `007Agent-Win-Setup.exe` | Inno Setup 6 单文件安装器：内嵌同一份 zip（`{tmp}` 消费后删除）与根 `install.ps1`，双击后一次 UAC，向导收集工作区/工具范围/Ollama/DeepSeek key，再以可见 PowerShell 窗口调用 `install.ps1 -ReleaseZipPath ...`。 |

### 7.1 CI 构建（`.github/workflows/release.yml`）

`release-windows`（`windows-latest`）在原有 zip 组装步骤之后新增：

1. `Install Inno Setup`：`choco install innosetup -y --no-progress`，并探测 `C:\Program Files (x86)\Inno Setup 6\ISCC.exe`（或 `Program Files` / Chocolatey 目录）。
2. `Build single-file installer (Inno Setup)`：tag 版本去掉前缀 `v`（如 `v1.0.2` → `1.0.2`，workflow_dispatch 用 `0.0.0`），执行
   `ISCC.exe /DMyAppVersion=<version> installer\007Agent-Win-Setup.iss`，脚本的 `OutputDir=..\dist` 解析到仓库 `dist\007Agent-Win-Setup.exe`；断言文件存在且大于 10MB，并打印 SHA256。
3. `Create GitHub Release`：`softprops/action-gh-release@v2` 的 `files` 同时包含
   `dist/007Agent-Win-win64.zip` 与 `dist/007Agent-Win-Setup.exe`（`fail_on_unmatched_files: true`、`overwrite_files: true`），重跑时覆盖同名资产而不删除旧资产。

### 7.2 本地复现构建

前置：Inno Setup 6.3+（`x64compatible` 需要；本轮本地用 6.7.4 验证）与已构建的 `dist/007Agent-Win-win64.zip`。在仓库根执行：

```powershell
& 'X:\000777\tools\inno\ISCC.exe' '/DMyAppVersion=1.0.2' 'installer\007Agent-Win-Setup.iss'
Get-Item .\dist\007Agent-Win-Setup.exe
Get-FileHash .\dist\007Agent-Win-Setup.exe -Algorithm SHA256
```

`installer\007Agent-Win-Setup.iss` 的 `[Files]` 读取 `..\dist\007Agent-Win-win64.zip` 与 `..\install.ps1`，因此编译前先把 zip 放到 `dist\`；`.gitignore` 已忽略 `/dist/`，构建产物不入库。

### 7.3 向导与静默参数

- 标准 Inno 参数：`/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /DIR=<InstallDir>`。
- 向导自定义页默认值：安装目录 `C:\sa007`（`DefaultDirName`）、工作区**留空（默认不启用工作区，整机可用；填目录才启用）**、工具 `all`（39 项）/ `core`（10 项）、Ollama + `qwen3-embedding:0.6b` 勾选、`DEEPSEEK_API_KEY` 密码框留空、完成页「打开 WebUI」勾选。
- 自定义参数（覆盖向导默认值，亦可用于静默测试）：`/Tools=core|all`、`/Workspace=<dir>`、`/SkipOllama`、`/SkipService`、`/SkipTasks`、`/TaskPrefix=<prefix>`、`/Listen=<addr>`、`/ToolsDir=<dir>`、`/DataDir=<dir>`、`/EnvFile=<path>`、`/PlaywrightDir=<dir>`、`/DeepSeekKey=<key>`、`/NoOpen`。
- 留空 key → 安装器传 `-SkipKeys`，写占位 `sk-placeholder-set-in-webui`；填了 key → 传 `-DeepSeekApiKey`（命令行可见，日常使用向导密码框）。安装器日志/文档不记录 key。
- 安装阶段在 `PrepareToInstall` 中用 `ExtractTemporaryFile` 把 `{tmp}` payload 取出，再用 `Exec(..., SW_SHOWNORMAL, ewWaitUntilTerminated, ResultCode)` 启动 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File "{tmp}\install.ps1" ... -NoElevate -NonInteractive`；退出码非 0 或缺少 `{app}\bin\super-agent.exe` / `{app}\repo\install\install-007.ps1` 时 `MsgBox` 报错并返回错误字符串，Setup 不进入完成页且以非 0 退出。
- `/SkipService` 或 `/NoOpen` 时完成页不显示「打开 WebUI」复选框；正常安装默认勾选，点 Finish 由 `[Run]` 的 `postinstall shellexec nowait` 打开 `http://127.0.0.1:6262/`。
- 安装器由 `install.ps1` 完成实际安装，**未注册 Inno 卸载器**（`Uninstallable=no`），避免通用卸载器误删/漏删服务与计划任务；卸载用项目脚本（`install\install-tasks.ps1 -Uninstall`、`install\uninstall-service.ps1`）。

### 7.4 发布验收

1. 等 `release`（tag）与 `ci`（tag、main）全 `success`；确认 Release 资产同时含 zip 与 Setup.exe。
2. 下载 Release 的 `007Agent-Win-Setup.exe` 到独立目录，记录大小与 `Get-FileHash -Algorithm SHA256`，与 GitHub Release asset 的 `digest` 比对。
3. 用真实 Setup.exe 在隔离目录静默安装（完整覆盖参数示例）：

   ```powershell
   .\007Agent-Win-Setup.exe /VERYSILENT /SUPPRESSMSGBOXES /NORESTART `
     /DIR=C:\_e2e11b\sa007 /Tools=core /Workspace=C:\_e2e11b\workspace `
     /ToolsDir=C:\_e2e11b\tools /DataDir=C:\_e2e11b\data `
     /EnvFile=C:\_e2e11b\sa007.env /PlaywrightDir=C:\_e2e11b\ms-playwright `
     /SkipOllama /SkipService /SkipTasks /SkipKeys /NoOpen
   ```

   验证 `{app}\repo` 持久存在、`{app}\bin\super-agent.exe` 可在临时端口启动、`GET /` 200、日志含 `workspace ready` 与 `registry ready: 131 entries`；停进程、恢复 Machine/User 环境变量快照、删除隔离目录。
4. 复核生产 `http://127.0.0.1:6262/` 与 Ollama `11434` 仍 200、7 个 `sa007` 任务仍在；不要重启机器。
