#!/bin/bash
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
# 能力全集穷举扫描：不靠回忆，只看文件系统
CAP="$ROOT/tools/capabilities"
LISTED=""
# 已收录的命令名（从所有 md 里抽文件名和反引号命令）
KNOWN=$(cat "$CAP"/*/*.md 2>/dev/null | grep -oE '^[a-z0-9_-]+$|`[a-z0-9_-]+' | tr -d '`' | sort -u)

cand() {  # $1=来源标签
  local tag="$1"; shift
  for f in "$@"; do
    [ -e "$f" ] || continue
    b=$(basename "$f")
    case "$b" in *.py|*.js|*.mjs|*.sh|*.txt|*.json|*.md) continue;; esac
    [ -x "$f" ] || continue
    printf "%s|%s\n" "$tag" "$b"
  done
}

{
  cand "local" /usr/local/bin/*
  cand "rootbin" /root/.local/bin/*
  for d in /data/tools/*/bin "$ROOT"/tools/*/bin; do [ -d "$d" ] && cand "tools" "$d"/*; done
  [ "${SCAN_USRBIN:-0}" = "1" ] && cand "usrbin" /usr/bin/*   # SCAN_USRBIN=1 才扫系统包（噪声大）
} | sort -u > /tmp/cand.txt

echo "## 扫描到的可执行入口：$(wc -l < /tmp/cand.txt) 个（SCAN_USRBIN=${SCAN_USRBIN:-0}）"

# 排除系统基础命令
BASE="bash sh dash env ls cp mv rm mkdir cat echo printf test true false sleep date grep sed awk find xargs sort head tail wc tr cut tee chmod chown ln touch tar gzip gunzip which whereis kill ps printf install stat du df free uname id whoami hostname pwd dirname basename readlink realpath seq yes more less stty tty mktemp timeout nohup setsid sync uniq diff cmp patch zip unzip bzip2 xz zstd openssl perl python3 python pip3 git curl wget ssh scp ssh-keygen apt apt-get dpkg dpkg-query gpg chattr lsattr mount umount fdisk su sudo passwd login bashbug"

# NOISE_RE：JDK 全家桶 / python 包入口 / 别名，不单独成条
NOISE_RE='^(j|jar|jarsigner|java|javac|javadoc|javap|jcmd|jconsole|jdb|jdeprscan|jdeps|jfr|jhsdb|jimage|jinfo|jlink|jmap|jmod|jnativescan|jpackage|jps|jrunscript|jshell|jstack|jstat|jstatd|keytool|rmiregistry|serialver|jaccessinspector|jaccesswalker|cffi-gen-src|dotenv|glom|idna|jsonschema|markdown-it|normalizer|pygmentize|pwiz|uvicorn|opentelemetry-bootstrap|opentelemetry-instrument|nodejs|npx|yarnpkg|pysemgrep|bandit-baseline|bandit-config-generator|mcp|pip|pip3)$'
echo
echo "## 未收录的非基础命令（= 真实缺口）"
n=0
while IFS='|' read -r tag b; do
  echo "$BASE" | grep -qw "$b" && continue
  echo "$b" | grep -qE "$NOISE_RE" && continue
  echo "$KNOWN" | grep -qx "$b" && continue
  v=$("$b" --version 2>&1 | head -1 | cut -c1-52)
  [ -z "$v" ] && v=$("$b" -V 2>&1 | head -1 | cut -c1-52)
  [ -z "$v" ] && v="(no --version)"
  printf "  %-22s [%s] %s\n" "$b" "$tag" "$v"
  n=$((n+1))
done < /tmp/cand.txt
[ "$n" = 0 ] && echo "  无缺口"
echo
echo "## 缺口总数：$n"
