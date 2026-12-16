#!/usr/bin/env bash
set -euo pipefail

export PATH="$(pwd)/.bin:$HOME/.cargo/bin:$PATH"

echo "=== EventForge Environment Doctor ==="

check_cmd() {
  local name="$1"
  local required="$2"
  local ver_cmd="$3"
  if command -v "$name" >/dev/null 2>&1; then
    local ver
    ver=$(eval "$ver_cmd" 2>/dev/null | head -n 1 || echo "installed")
    printf "  [OK]   %-10s %s\n" "$name" "$ver"
  else
    if [ "$required" = "required" ]; then
      printf "  [FAIL] %-10s missing (required)\n" "$name"
      MISSING_REQUIRED=1
    else
      printf "  [WARN] %-10s missing (optional)\n" "$name"
    fi
  fi
}

MISSING_REQUIRED=0
check_cmd go       required "go version"
check_cmd docker   required "docker --version"
check_cmd node     required "node --version"
check_cmd pnpm     required "pnpm --version"
check_cmd rustc    optional "rustc --version"
check_cmd cargo    optional "cargo --version"
check_cmd python3  optional "python3 --version"
check_cmd tmux     optional "tmux -V"
check_cmd kubectl  optional "kubectl version --client"
check_cmd k3d      optional "k3d version | head -n 1"
check_cmd helm     optional "helm version --short"
check_cmd tofu     optional "tofu version | head -n 1"
check_cmd k6       optional "k6 version"

echo ""
echo "=== System Resources ==="
AVAIL_GB=$(df -BG . | awk 'NR==2 { gsub("G","",$4); print $4 }')
USE_PCT=$(df -P . | awk 'NR==2 { print $5 }')
AVAIL_RAM=$(free -h | awk '/^Mem:/ { print $7 " / " $2 }')
echo "  Disk free : ${AVAIL_GB} GB (${USE_PCT} used)"
echo "  RAM avail : ${AVAIL_RAM}"

echo ""
echo "=== Configuration ==="
if [ -f .env ]; then
  echo "  [OK]   .env present"
else
  echo "  [WARN] .env missing — run 'make setup' to generate local credentials"
fi

if docker info >/dev/null 2>&1; then
  echo "  [OK]   Docker daemon reachable"
else
  echo "  [FAIL] Docker daemon unreachable"
  MISSING_REQUIRED=1
fi

echo ""
if [ "$MISSING_REQUIRED" -ne 0 ]; then
  echo "Doctor found missing required dependencies. Install them before running 'make setup'."
  exit 1
fi
echo "Environment check passed."
