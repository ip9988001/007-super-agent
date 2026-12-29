; 007 Agent (Windows Native) single-file installer.
; Built by Inno Setup 6.3+ (x64compatible). The payload is the same
; 007Agent-Win-win64.zip published as the Release zip; install.ps1 is bundled
; separately so the installer can launch the already verified bootstrap flow.

#define MyAppName "007 Agent (Windows Native)"
#ifndef MyAppVersion
  #define MyAppVersion "1.0.2"
#endif
#ifndef MyOutputDir
  #define MyOutputDir "..\dist"
#endif

[Setup]
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher=ip9988001
DefaultDirName=C:\sa007
DefaultGroupName=007 Agent
DisableDirPage=no
DisableProgramGroupPage=yes
DisableReadyPage=no
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
PrivilegesRequired=admin
; The payload's install.ps1 manages a Windows service and scheduled tasks, which
; Inno's generic uninstaller cannot remove safely. Uninstall with the project's
; scripts instead of registering a misleading Apps & Features entry.
Uninstallable=no
OutputBaseFilename=007Agent-Win-Setup
OutputDir={#MyOutputDir}
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
SetupLogging=no
VersionInfoVersion={#MyAppVersion}.0
VersionInfoProductName={#MyAppName}
VersionInfoProductVersion={#MyAppVersion}

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Files]
; Same payload as the Release zip. dontcopy keeps both files embedded in Setup;
; PrepareToInstall extracts them to {tmp} (ExtractTemporaryFile), runs the
; bootstrap, and Inno removes the temporary copies when Setup exits. This lets
; PrepareToInstall return a real error (and a non-zero exit code) on failure
; instead of reaching the Finish page.
Source: "..\dist\007Agent-Win-win64.zip"; DestDir: "{tmp}"; Flags: dontcopy
Source: "..\install.ps1"; DestDir: "{tmp}"; Flags: dontcopy

[Run]
; Finish-page check box, checked by default. Hidden for silent installs, /NoOpen,
; or /SkipService (see CanOpenWebUI below).
Filename: "http://127.0.0.1:6262/"; Description: "打开 007 Agent WebUI (http://127.0.0.1:6262/)"; Flags: postinstall shellexec nowait skipifsilent; Check: CanOpenWebUI

[Code]
var
  WorkspacePage: TInputDirWizardPage;
  ToolsPage: TInputOptionWizardPage;
  OllamaPage: TInputOptionWizardPage;
  KeyPage: TInputQueryWizardPage;
  CmdWorkspace: String;
  CmdTools: String;
  CmdDeepSeekKey: String;
  CmdToolsDir: String;
  CmdDataDir: String;
  CmdEnvFile: String;
  CmdPlaywrightDir: String;
  CmdTaskPrefix: String;
  CmdListen: String;
  CmdSkipOllama: Boolean;
  CmdSkipService: Boolean;
  CmdSkipTasks: Boolean;
  CmdNoOpen: Boolean;

function StripSwitch(const S: String): String;
begin
  Result := S;
  if (Length(Result) > 0) and ((Result[1] = '/') or (Result[1] = '-')) then
    Delete(Result, 1, 1);
  if (Length(Result) > 0) and (Result[1] = '-') then
    Delete(Result, 1, 1);
end;

function GetCmdValue(const Name, DefaultValue: String): String;
var
  I, P: Integer;
  Body: String;
begin
  Result := DefaultValue;
  for I := 1 to ParamCount do begin
    Body := StripSwitch(ParamStr(I));
    if CompareText(Body, Name) = 0 then begin
      Result := '';
      Exit;
    end;
    P := Pos('=', Body);
    if (P > 0) and (CompareText(Copy(Body, 1, P - 1), Name) = 0) then begin
      Result := Copy(Body, P + 1, Length(Body));
      Exit;
    end;
  end;
end;

function HasCmdFlag(const Name: String): Boolean;
var
  I, P: Integer;
  Body, Value: String;
begin
  Result := False;
  for I := 1 to ParamCount do begin
    Body := StripSwitch(ParamStr(I));
    P := Pos('=', Body);
    if P > 0 then begin
      if CompareText(Copy(Body, 1, P - 1), Name) = 0 then begin
        Value := Copy(Body, P + 1, Length(Body));
        Result := (Value <> '0') and (CompareText(Value, 'false') <> 0) and
          (CompareText(Value, 'no') <> 0);
        Exit;
      end;
    end else if CompareText(Body, Name) = 0 then begin
      Result := True;
      Exit;
    end;
  end;
end;

function Q(const S: String): String;
begin
  Result := '"' + S + '"';
end;

procedure InitializeWizard;
begin
  CmdWorkspace := Trim(GetCmdValue('Workspace', ''));
  CmdTools := LowerCase(Trim(GetCmdValue('Tools', 'all')));
  CmdDeepSeekKey := Trim(GetCmdValue('DeepSeekKey', ''));
  CmdToolsDir := Trim(GetCmdValue('ToolsDir', ''));
  CmdDataDir := Trim(GetCmdValue('DataDir', ''));
  CmdEnvFile := Trim(GetCmdValue('EnvFile', ''));
  CmdPlaywrightDir := Trim(GetCmdValue('PlaywrightDir', ''));
  CmdTaskPrefix := Trim(GetCmdValue('TaskPrefix', ''));
  CmdListen := Trim(GetCmdValue('Listen', ''));
  CmdSkipOllama := HasCmdFlag('SkipOllama');
  CmdSkipService := HasCmdFlag('SkipService');
  CmdSkipTasks := HasCmdFlag('SkipTasks');
  CmdNoOpen := HasCmdFlag('NoOpen');

  WorkspacePage := CreateInputDirPage(wpSelectDir,
    '选择工作区目录', '007 Agent 的工作区放在哪里？',
    '默认留空 = 不启用工作区（不切 cwd、不做路径围栏，整机可用）。填写目录时安装脚本会创建该目录并写入 .env 的 WORKSPACE_DIR。',
    False, '新建文件夹');
  WorkspacePage.Add('工作区目录（可留空）：');
  WorkspacePage.Values[0] := '';
  if CmdWorkspace <> '' then
    WorkspacePage.Values[0] := CmdWorkspace;

  ToolsPage := CreateInputOptionPage(WorkspacePage.ID,
    '选择工具范围', '要安装哪些 Windows 工具？',
    '全部工具包含 39 项（默认）；核心工具只安装 10 项（yt-dlp、curl、gitleaks、rg、git、python3、node、npm、uv、jq）。',
    True, False);
  ToolsPage.Add('全部工具（39 项，推荐）');
  ToolsPage.Add('仅核心工具（10 项）');
  ToolsPage.SelectedValueIndex := 0;
  if CmdTools = 'core' then
    ToolsPage.SelectedValueIndex := 1;

  OllamaPage := CreateInputOptionPage(ToolsPage.ID,
    'Ollama 嵌入模型', '是否安装 Ollama + qwen3-embedding:0.6b？',
    '安装 Ollama 与嵌入模型需要下载约 2GB+，耗时较长。取消勾选可跳过，之后可手动运行 install\install-ollama.ps1。',
    False, False);
  OllamaPage.Add('安装 Ollama + qwen3-embedding:0.6b');
  OllamaPage.Values[0] := True;
  if CmdSkipOllama then
    OllamaPage.Values[0] := False;

  KeyPage := CreateInputQueryPage(OllamaPage.ID,
    'DEEPSEEK_API_KEY', '配置 DeepSeek API Key',
    '可留空，装完到 WebUI 设置里填并重启服务。');
  KeyPage.Add('DEEPSEEK_API_KEY（留空则稍后在 WebUI 设置）：', True);
  KeyPage.Values[0] := CmdDeepSeekKey;
end;

function NextButtonClick(CurPageID: Integer): Boolean;
begin
  Result := True;
  if CurPageID = WorkspacePage.ID then begin
    if Trim(WorkspacePage.Values[0]) = '' then begin
      MsgBox('请选择工作区目录。', mbError, MB_OK);
      Result := False;
    end else
      WorkspacePage.Values[0] := Trim(WorkspacePage.Values[0]);
  end else if CurPageID = KeyPage.ID then begin
    KeyPage.Values[0] := Trim(KeyPage.Values[0]);
  end;
end;

function BuildInstallParams: String;
var
  Params, Workspace, Tools, Key: String;
begin
  Workspace := Trim(WorkspacePage.Values[0]);
  if ToolsPage.SelectedValueIndex = 1 then
    Tools := 'core'
  else
    Tools := 'all';

  Params := '-NoProfile -ExecutionPolicy Bypass -File ' +
    Q(ExpandConstant('{tmp}\install.ps1')) +
    ' -ReleaseZipPath ' + Q(ExpandConstant('{tmp}\007Agent-Win-win64.zip')) +
    ' -InstallDir ' + Q(WizardDirValue) +
    ' -WorkspaceDir ' + Q(Workspace) +
    ' -Tools ' + Tools +
    ' -NoElevate -NonInteractive';

  if CmdToolsDir <> '' then
    Params := Params + ' -ToolsDir ' + Q(CmdToolsDir);
  if CmdDataDir <> '' then
    Params := Params + ' -DataDir ' + Q(CmdDataDir);
  if CmdEnvFile <> '' then
    Params := Params + ' -EnvFile ' + Q(CmdEnvFile);
  if CmdPlaywrightDir <> '' then
    Params := Params + ' -PlaywrightDir ' + Q(CmdPlaywrightDir);

  if not OllamaPage.Values[0] then
    Params := Params + ' -SkipOllama';

  Key := Trim(KeyPage.Values[0]);
  if Key = '' then
    Params := Params + ' -SkipKeys'
  else
    Params := Params + ' -DeepSeekApiKey ' + Q(Key);

  if CmdSkipService then
    Params := Params + ' -SkipService';
  if CmdSkipTasks then
    Params := Params + ' -SkipTasks';
  if CmdTaskPrefix <> '' then
    Params := Params + ' -TaskPrefix ' + Q(CmdTaskPrefix);
  if CmdListen <> '' then
    Params := Params + ' -Listen ' + Q(CmdListen);

  Result := Params;
end;

function CanOpenWebUI: Boolean;
begin
  Result := (not CmdSkipService) and (not CmdNoOpen);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Params: String;
  ResultCode: Integer;
  Started: Boolean;
  ErrorMsg: String;
begin
  NeedsRestart := False;
  Result := '';

  ExtractTemporaryFile('007Agent-Win-win64.zip');
  ExtractTemporaryFile('install.ps1');

  Params := BuildInstallParams;
  WizardForm.PageNameLabel.Caption := '正在安装 007 Agent';
  WizardForm.StatusLabel.Caption := '安装可能需要 20 分钟到 1 小时：请在弹出的 PowerShell 窗口查看进度，不要关闭该窗口。';
  try
    WizardForm.Refresh;
  except
  end;

  ErrorMsg := '';
  ResultCode := -1;
  Started := Exec(ExpandConstant('{sys}\WindowsPowerShell\v1.0\powershell.exe'),
    Params, '', SW_SHOWNORMAL, ewWaitUntilTerminated, ResultCode);
  if not Started then
    ErrorMsg := '无法启动 PowerShell 安装进程。'
  else if ResultCode <> 0 then
    ErrorMsg := '安装失败：install.ps1 退出码 ' + IntToStr(ResultCode) +
      '。请查看 PowerShell 窗口中的错误，修正后重新运行安装器。'
  else if not FileExists(ExpandConstant('{app}\bin\super-agent.exe')) then
    ErrorMsg := '安装完成但未找到 {app}\bin\super-agent.exe；安装可能不完整。'
  else if not FileExists(ExpandConstant('{app}\repo\install\install-007.ps1')) then
    ErrorMsg := '安装完成但未找到持久仓库 {app}\repo；安装可能不完整。';

  if ErrorMsg <> '' then begin
    MsgBox(ErrorMsg, mbError, MB_OK);
    Result := ErrorMsg;
  end;
end;

procedure CurPageChanged(CurPageID: Integer);
var
  Msg: String;
begin
  if CurPageID <> wpFinished then
    Exit;

  Msg := '007 Agent (Windows Native) 已安装完成。';
  if CmdSkipService then
    Msg := Msg + #13#10 + '已按参数跳过 Windows 服务。请手动运行 ' +
      WizardDirValue + '\bin\super-agent.exe 后再访问 WebUI。'
  else
    Msg := Msg + #13#10 + 'WebUI: http://127.0.0.1:6262/';
  if Trim(KeyPage.Values[0]) = '' then
    Msg := Msg + #13#10 + 'DEEPSEEK_API_KEY 留空：请到 WebUI 设置里填写并重启服务。';
  WizardForm.FinishedLabel.Caption := Msg;
end;
