#!/bin/bash
# ShadowSpray TrevorSpray entrypoint.
#
# Differences from the original o365spray run.sh:
#   - instance id: uses SHADOWSPRAY_INSTANCE_ID (injected by the orchestrator)
#     and persists it to /u01/instance_id for the lifetime of the container.
#   - public IP: fetched by get_ip.py (audited) instead of curl.
#   - Tor is conditional on USE_TOR (1 = via Tor/proxychains, 0 = direct).
#   - every Python HTTP call is recorded into $SHADOWSPRAY_AUDIT_DB by the shim
#     (sitecustomize.py on PYTHONPATH).
set -u

TOR_PID=""
USE_TOR="${USE_TOR:-1}"
export SHADOWSPRAY_AUDIT_DB="${SHADOWSPRAY_AUDIT_DB:-/u01/audit.db}"

# Persist a stable instance id for this container run.
if [ -z "${SHADOWSPRAY_INSTANCE_ID:-}" ]; then
  SHADOWSPRAY_INSTANCE_ID="$(cat /proc/sys/kernel/random/uuid)"
fi
export SHADOWSPRAY_INSTANCE_ID
echo "${SHADOWSPRAY_INSTANCE_ID}" > /u01/instance_id

# Make the audit shim auto-load for every python process.
export PYTHONPATH="/opt/shadowspray:${PYTHONPATH:-}"

cleanup() {
  echo "[*] Caught signal, cleaning up..."
  if [ -n "${TOR_PID}" ] && kill -0 "${TOR_PID}" 2>/dev/null; then
    kill "${TOR_PID}" 2>/dev/null || true
    sleep 1
    kill -9 "${TOR_PID}" 2>/dev/null || true
  fi
  killall trevorspray 2>/dev/null || true
}
trap cleanup INT TERM

if [ "$#" -eq 0 ]; then
  echo "[!] No args provided."
  exit 1
fi

export PYTHONUNBUFFERED=1

# The user trevorspray runs as, and its HOME (TrevorSpray writes ~/.trevorspray;
# the shim writes tenant_*.json there too). ~/.trevorspray is symlinked to the
# collected results dir so everything the backend needs is copied out.
RUN_USER="root"
RUN_HOME="/root"
if [ "${UID:-0}" != "0" ] && [[ "${UID:-0}" =~ ^[0-9]+$ ]]; then
  useradd -m -u "${UID}" -s /bin/bash runuser 2>/dev/null || true
  RUN_USER="runuser"
  RUN_HOME="$(getent passwd runuser | cut -d: -f6)"
  [ -n "${RUN_HOME}" ] || RUN_HOME="/home/runuser"
fi
RESULT_DIR="/u01/trevorspray_result"
mkdir -p "${RESULT_DIR}" "${RUN_HOME}"
ln -sfn "${RESULT_DIR}" "${RUN_HOME}/.trevorspray"
# The non-root runuser must own the workdir/audit DB/results it writes to.
if [ "${RUN_USER}" != "root" ]; then
  chown -R "${RUN_USER}" /u01 "${RUN_HOME}/.trevorspray" 2>/dev/null || true
fi

# runSprayer runs trevorspray as RUN_USER, inheriting the parent environment
# (PYTHONPATH so the audit shim loads, the Tor proxy vars, SHADOWSPRAY_*). As
# root we exec directly (no sudo env-reset); otherwise we pass the env explicitly.
runSprayer() {
  if [ "${RUN_USER}" = "root" ]; then
    HOME="${RUN_HOME}" exec trevorspray "$@"
  fi
  exec sudo -u "${RUN_USER}" -H env \
    HOME="${RUN_HOME}" \
    PYTHONUNBUFFERED=1 \
    PYTHONPATH="${PYTHONPATH}" \
    ALL_PROXY="${ALL_PROXY:-}" HTTPS_PROXY="${HTTPS_PROXY:-}" HTTP_PROXY="${HTTP_PROXY:-}" \
    SHADOWSPRAY_INSTANCE_ID="${SHADOWSPRAY_INSTANCE_ID}" \
    SHADOWSPRAY_AUDIT_DB="${SHADOWSPRAY_AUDIT_DB}" \
    TREVOR_userenum_method="${TREVOR_userenum_method:-}" \
    trevorspray "$@"
}

if [ "${USE_TOR}" = "1" ]; then
  echo "[+] Starting Tor..."
  su -s /bin/sh -c "tor -f /etc/tor/torrc" debian-tor &
  TOR_PID=$!
  LOG=/var/log/tor/notices.log
  deadline=$(( $(date +%s) + 120 ))
  while :; do
    if [ -f "$LOG" ] && grep -q "Bootstrapped 100% (done)" "$LOG"; then
      echo "[+] Tor is ready."; break
    fi
    if [ "$(date +%s)" -ge "$deadline" ]; then
      echo "[!] Tor did not bootstrap within 120s."; cleanup; exit 2
    fi
    sleep 1
  done
  # Route all Python HTTP through Tor's SOCKS (TrevorSpray's httpx/requests and
  # get_ip.py); socks5h resolves DNS through Tor too (no DNS leak). This is
  # reliable, unlike proxychains' LD_PRELOAD which Python HTTP clients bypass.
  export ALL_PROXY="socks5h://127.0.0.1:9050" HTTPS_PROXY="socks5h://127.0.0.1:9050" HTTP_PROXY="socks5h://127.0.0.1:9050"
  python3 /opt/shadowspray/get_ip.py --tor || true
  cat tor_info.json 2>/dev/null || true
  runSprayer "$@"
else
  echo "[+] Direct mode (no Tor)."
  python3 /opt/shadowspray/get_ip.py || true
  cat tor_info.json 2>/dev/null || true
  runSprayer "$@"
fi
