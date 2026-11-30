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

RUN_USER="root"
if [ "${UID:-0}" != "0" ] && [[ "${UID:-0}" =~ ^[0-9]+$ ]]; then
  useradd -m -u "${UID}" -s /bin/bash runuser 2>/dev/null || true
  RUN_USER="runuser"
fi

sudo -u "${RUN_USER}" mkdir -p /u01/trevorspray_result
sudo -u "${RUN_USER}" bash -c 'ln -sf /u01/trevorspray_result "$HOME/.trevorspray"'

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
  # Audited public-IP lookup THROUGH Tor (same egress path as the spray, so the
  # reported IP/IsTor actually reflect what the target will see).
  proxychains4 -q python3 /opt/shadowspray/get_ip.py --tor || true
  cat tor_info.json 2>/dev/null || true
  exec sudo -u "${RUN_USER}" -H -E bash -c 'proxychains4 -q trevorspray "$@"' bash "$@"
else
  echo "[+] Direct mode (no Tor)."
  python3 /opt/shadowspray/get_ip.py || true
  cat tor_info.json 2>/dev/null || true
  exec sudo -u "${RUN_USER}" -H -E bash -c 'trevorspray "$@"' bash "$@"
fi
