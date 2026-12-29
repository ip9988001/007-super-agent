#!/bin/bash
# install-linux.sh — 007-super-agent Linux 一行式安装（拉 GitHub Release 二进制）
#
# 用法（root）：
#   curl -fsSL https://raw.githubusercontent.com/ip9988001/007-super-agent/main/install-linux.sh | sudo bash
#   sudo bash install-linux.sh [选项]
#
# 选项：
#   --version <tag>      指定 release tag（默认取 latest）
#   --repo <owner/repo>  默认 ip9988001/007-super-agent
#   --install-dir <dir>  安装目录（默认 /root/super-agent-007）
#   --env-file <path>    环境文件（默认 /etc/super-agent/.env）
#   --skip-tools         跳过 39 工具链（install-toolchain.sh）
#   --skip-ollama        跳过 Ollama + qwen3-embedding:0.6b
#   --no-service         只装文件，不装 systemd
#   --dry-run            只打印解析到的版本与目录，不做改动
#   -h, --help           显示本帮助
# 环境变量：DEEPSEEK_API_KEY=sk-... （非交互安装时必须给）
#
# 做的事：
#   1) 从 GitHub Releases 取 tag（默认 latest）的 007-super-agent-linux-amd64 + .sha256 并校验
#   2) 取同 tag 的源码归档，拿 install/seed-data（registry + index 种子）与 tools/
#   3) 装到 $INSTALL_DIR：super-agent、data/、tools/、deploy/、step1/、文档与 install-toolchain.sh
#   4) apt 基础依赖 + Ollama/embedding 模型（可跳过）+ install-toolchain.sh（可跳过）
#   5) 写 /etc/super-agent/.env（0600，已有不覆盖）+ systemd 单元 + enable/restart
#   6) 自检：systemd is-active、6262 监听、GET / 状态码、journalctl 关键行
set -euo pipefail

REPO="${REPO:-ip9988001/007-super-agent}"
VERSION="${VERSION:-}"
INSTALL_DIR="${INSTALL_DIR:-/root/super-agent-007}"
ENV_FILE="${ENV_FILE:-/etc/super-agent/.env}"
ASSET_NAME="007-super-agent-linux-amd64"
SKIP_TOOLS=0
SKIP_OLLAMA=0
NO_SERVICE=0
DRY_RUN=0

log() { printf '[install-linux] %s\n' "$*"; }
die() { printf '[install-linux] ERROR: %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --version) VERSION="${2:?--version 需要参数}"; shift 2 ;;
    --version=*) VERSION="${1#*=}"; shift ;;
    --repo) REPO="${2:?--repo 需要参数}"; shift 2 ;;
    --repo=*) REPO="${1#*=}"; shift ;;
    --install-dir) INSTALL_DIR="${2:?--install-dir 需要参数}"; shift 2 ;;
    --install-dir=*) INSTALL_DIR="${1#*=}"; shift ;;
    --env-file) ENV_FILE="${2:?--env-file 需要参数}"; shift 2 ;;
    --env-file=*) ENV_FILE="${1#*=}"; shift ;;
    --skip-tools) SKIP_TOOLS=1; shift ;;
    --skip-ollama) SKIP_OLLAMA=1; shift ;;
    --no-service) NO_SERVICE=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h|--help) sed -n '2,26p' "$0"; exit 0 ;;
    *) die "未知参数: $1（--help 看用法）" ;;
  esac
done

[ "$(id -u)" -eq 0 ] || die "必须 root 运行（sudo）"
case "$(uname -m)" in
  x86_64|amd64) : ;;
  *) die "当前只支持 Linux x86_64（amd64）" ;;
esac

if ! command -v curl >/dev/null 2>&1; then
  log "安装 curl ..."
  apt-get update -qq
  apt-get install -y -qq curl ca-certificates
fi
command -v tar >/dev/null 2>&1 || { apt-get update -qq; apt-get install -y -qq tar; }

if [ -z "$VERSION" ]; then
  log "解析 $REPO 的 latest release ..."
  VERSION="$(curl -fsSL -H 'Accept: application/vnd.github+json' \
    "https://api.github.com/repos/$REPO/releases/latest" \
    | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n1 || true)"
fi
[ -n "$VERSION" ] || die "拿不到 release tag（可加 --version <tag>）"
log "目标版本: $VERSION   仓库: $REPO"
log "安装目录: $INSTALL_DIR   env: $ENV_FILE"
if [ "$DRY_RUN" -eq 1 ]; then
  log "dry-run：不做任何改动"
  exit 0
fi

TMP="$(mktemp -d /tmp/007-install.XXXXXX)"
cleanup() { rm -rf "$TMP"; }
trap cleanup EXIT

BASE="https://github.com/$REPO/releases/download/$VERSION"
log "下载二进制 + sha256 ..."
curl -fL --retry 3 -o "$TMP/$ASSET_NAME" "$BASE/$ASSET_NAME"
curl -fL --retry 3 -o "$TMP/$ASSET_NAME.sha256" "$BASE/$ASSET_NAME.sha256"
( cd "$TMP" && sha256sum -c "$ASSET_NAME.sha256" ) || die "sha256 校验失败"
log "sha256 OK"

log "下载同 tag 源码归档（取 seed-data / tools）..."
curl -fL --retry 3 -o "$TMP/src.tar.gz" "https://github.com/$REPO/archive/refs/tags/$VERSION.tar.gz"
mkdir -p "$TMP/src"
tar -xzf "$TMP/src.tar.gz" -C "$TMP/src" --strip-components=1
SRC="$TMP/src"
[ -f "$SRC/install/seed-data/registry/registry.json" ] || die "源码归档里没找到 install/seed-data"

log "安装到 $INSTALL_DIR ..."
mkdir -p "$INSTALL_DIR/data/registry" "$INSTALL_DIR/data/index" "$INSTALL_DIR/tools"
install -m 0755 "$TMP/$ASSET_NAME" "$INSTALL_DIR/super-agent"

if [ ! -f "$INSTALL_DIR/data/registry/registry.json" ]; then
  cp "$SRC/install/seed-data/registry/registry.json" "$INSTALL_DIR/data/registry/registry.json"
  log "seed registry.json"
else
  log "registry.json 已存在，跳过"
fi
cp -rn "$SRC/install/seed-data/index/." "$INSTALL_DIR/data/index/" 2>/dev/null || true

for sub in skills seo-toolkit scripts; do
  if [ -d "$SRC/tools/$sub" ]; then
    mkdir -p "$INSTALL_DIR/tools/$sub"
    cp -rn "$SRC/tools/$sub/." "$INSTALL_DIR/tools/$sub/" 2>/dev/null || true
  fi
done
for f in install-toolchain.sh README.md CHANGELOG.md LICENSE; do
  [ -f "$SRC/$f" ] && cp -f "$SRC/$f" "$INSTALL_DIR/$f"
done
chmod +x "$INSTALL_DIR/install-toolchain.sh" 2>/dev/null || true
for d in deploy install step1; do
  if [ -d "$SRC/$d" ]; then
    mkdir -p "$INSTALL_DIR/$d"
    cp -rn "$SRC/$d/." "$INSTALL_DIR/$d/" 2>/dev/null || true
  fi
done

# ---------- .env ----------
mkdir -p "$(dirname "$ENV_FILE")"
if [ -f "$ENV_FILE" ] && grep -q '^DEEPSEEK_API_KEY=' "$ENV_FILE" 2>/dev/null; then
  log "$ENV_FILE 已存在（保留）"
else
  KEY="${DEEPSEEK_API_KEY:-}"
  if [ -z "$KEY" ]; then
    if [ -t 0 ]; then
      printf '请输入 DeepSeek API Key（只写进 %s，不回显）: ' "$ENV_FILE"
      read -r -s KEY; echo
    elif [ -r /dev/tty ]; then
      printf '请输入 DeepSeek API Key（只写进 %s，不回显）: ' "$ENV_FILE" > /dev/tty
      read -r -s KEY < /dev/tty; echo > /dev/tty
    fi
  fi
  [ -n "$KEY" ] || die "缺 DEEPSEEK_API_KEY：用 sudo DEEPSEEK_API_KEY=sk-... bash install-linux.sh，或交互运行"
  cat > "$ENV_FILE" <<EOF
DEEPSEEK_API_KEY=$KEY
WORKER_MODEL=deepseek-flash
ADVISOR_MODEL=deepseek-flash
ADVISOR_MODE=off
TIMEOUT_SEC=120
MAX_OUTPUT_CHARS=8000
DATA_DIR=$INSTALL_DIR/data
LISTEN_ADDR=127.0.0.1:6262
EOF
  chmod 600 "$ENV_FILE"
  log "已写 $ENV_FILE (0600)"
fi

# ---------- 依赖 ----------
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq || true
apt-get install -y -qq git jq python3 python3-pip ffmpeg ca-certificates tar xz-utils >/dev/null || log "WARN: apt 基础依赖部分失败（继续）"

if [ "$SKIP_OLLAMA" -eq 0 ]; then
  if ! command -v ollama >/dev/null 2>&1; then
    log "安装 Ollama ..."
    if ! curl -fsSL https://ollama.com/install.sh | sh; then log "WARN: Ollama 安装失败（继续）"; fi
  fi
  if command -v ollama >/dev/null 2>&1; then
    systemctl enable --now ollama >/dev/null 2>&1 || true
    for _ in $(seq 1 30); do ollama list >/dev/null 2>&1 && break; sleep 2; done
    if ! ollama pull qwen3-embedding:0.6b; then log "WARN: 拉取 embedding 模型失败（继续）"; fi
  fi
else
  log "跳过 Ollama（--skip-ollama）"
fi

if [ "$SKIP_TOOLS" -eq 0 ] && [ -f "$INSTALL_DIR/install-toolchain.sh" ]; then
  log "安装 39 工具链（install-toolchain.sh，可能几分钟）..."
  if ! bash "$INSTALL_DIR/install-toolchain.sh"; then log "WARN: 工具链安装部分失败（继续）"; fi
else
  log "跳过工具链（--skip-tools）"
fi

# ---------- systemd ----------
if [ "$NO_SERVICE" -eq 0 ]; then
  cat > /etc/systemd/system/super-agent.service <<EOF
[Unit]
Description=007 Super Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=root
WorkingDirectory=$INSTALL_DIR
ExecStart=$INSTALL_DIR/super-agent
EnvironmentFile=$ENV_FILE
Environment=CHROME_PATH=$INSTALL_DIR/tools/scripts/chrome-with-nosandbox
Restart=always
RestartSec=5
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable super-agent >/dev/null 2>&1 || true
  systemctl restart super-agent
  sleep 8
  log "service: $(systemctl is-active super-agent 2>/dev/null || true)"
  if (ss -ltn 2>/dev/null || netstat -ltn 2>/dev/null) | grep -q ':6262'; then log "listening 6262"; else log "WARN: 6262 未监听（看 journalctl -u super-agent）"; fi
  code="$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 http://127.0.0.1:6262/ || true)"
  log "GET / -> $code"
  journalctl -u super-agent --no-pager -n 10 2>/dev/null | grep -E 'registry ready|gateway ready|agent ready' || true
else
  log "跳过 systemd（--no-service）"
fi

log "DONE  version=$VERSION  install=$INSTALL_DIR"
log "WebUI: http://127.0.0.1:6262/（远程访问请自行反代/隧道）"
