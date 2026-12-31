#!/bin/bash
# ShadowSpray O365 MFA gap-matrix entrypoint.
#
# Mirrors the TrevorSpray run.sh scaffolding (instance id, optional Tor via
# USE_TOR, audited public-IP lookup, the requests/httpx audit shim), but runs
# o365_mfa_gap_matrix.py instead of trevorspray. The credential password comes
# from O365_PASSWORD (injected by the orchestrator); it never appears in argv.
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
  exit 143
}
trap cleanup INT TERM

if [ "$#" -eq 0 ]; then
  echo "[!] No args provided."
  exit 1
fi

export PYTHONUNBUFFERED=1

# The script writes its JSON report into this dir (the Plan passes --report into
# it); the orchestrator collects the whole dir back.
RESULT_DIR="/u01/mfa_result"
mkdir -p "${RESULT_DIR}"

# runCheck runs the script, inheriting the environment (PYTHONPATH so the audit
# shim loads, the Tor proxy vars, O365_PASSWORD, SHADOWSPRAY_*). It is NOT exec'd
# so the post-run log-flush grace can run before the container exits.
runCheck() {
  python3 /opt/shadowspray/o365_mfa_gap_matrix.py "$@"
  return $?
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
  # Route Python HTTP(S) through Tor's SOCKS (socks5h resolves DNS through Tor
  # too, no DNS leak). We do NOT set HTTP_PROXY/HTTPS_PROXY: the script uses raw
  # urllib, whose default opener would treat a socks5h:// value as an HTTP proxy
  # and send HTTP bytes to the SOCKS port ("Socks version 67 not recognized").
  # Instead get_ip.py reads TOR_SOCKS (requests + PySocks) and the gap-matrix
  # script reads SHADOWSPRAY_HTTP_PROXY (urllib + PySocks handler).
  # NOTE: SMTP/IMAP/POP use raw sockets that bypass both, so the legacy
  # mail-protocol probes go out directly even under Tor; that is acceptable for a
  # validity/MFA-gap check.
  export TOR_SOCKS="socks5h://127.0.0.1:9050"
  export SHADOWSPRAY_HTTP_PROXY="socks5h://127.0.0.1:9050"
  python3 /opt/shadowspray/get_ip.py --tor || true
  runCheck "$@"
  rc=$?
else
  echo "[+] Direct mode (no Tor)."
  python3 /opt/shadowspray/get_ip.py || true
  runCheck "$@"
  rc=$?
fi

# Log-flush grace: the container's stdout is streamed to the live console and
# the result files are copied back when it stops; wait a moment so the tail of
# the output is not truncated. Overridable via SHADOWSPRAY_FLUSH_GRACE.
echo "[*] Execution finished (exit ${rc}). Waiting ${SHADOWSPRAY_FLUSH_GRACE:-5}s for logs to flush..."
sleep "${SHADOWSPRAY_FLUSH_GRACE:-5}"
exit "${rc}"
