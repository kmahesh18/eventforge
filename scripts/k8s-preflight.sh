#!/usr/bin/env bash
set -euo pipefail

# Preflight check before starting local k3d Kubernetes cluster.
# Protects host stability instead of weakening kubelet eviction thresholds.

AVAIL_PCT=$(df -P . | awk 'NR==2 { gsub("%","",$5); print 100 - $5 }')
AVAIL_GB=$(df -BG . | awk 'NR==2 { gsub("G","",$4); print $4 }')
AVAIL_RAM_MB=$(free -m | awk '/^Mem:/ { print $7 }')

echo "EventForge Kubernetes Preflight:"
echo "  Disk free : ${AVAIL_GB} GB (${AVAIL_PCT}% free)"
echo "  RAM avail : ${AVAIL_RAM_MB} MB"

if [ "$AVAIL_PCT" -lt 15 ] && [ "$AVAIL_GB" -lt 25 ]; then
  echo ""
  echo "ERROR: Insufficient free disk space for safe Kubernetes scheduling."
  echo "kubelet applies a node.kubernetes.io/disk-pressure taint when free disk is below 15%."
  echo "Reclaim safe build cache first (preserves all database/artifact volumes):"
  echo "  docker builder prune --filter \"until=24h\""
  echo "  rm -rf workers/rust/target/debug"
  echo "See docs/operations/STORAGE_AND_CLEANUP.md for details."
  exit 1
fi

if [ "$AVAIL_RAM_MB" -lt 1500 ]; then
  echo ""
  echo "ERROR: Less than 1.5 GB available RAM (${AVAIL_RAM_MB} MB)."
  echo "Stop optional Docker profiles first: make kafka-down monitoring-down tracing-down aws-local-down"
  exit 1
fi

echo "Preflight passed."
