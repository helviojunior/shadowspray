#!/usr/bin/env python3
"""Fetch the container's public IP THROUGH the audited requests client, so the
lookup itself lands in the audit trail (replaces the old `curl` call). Writes
tor_info.json in the Tor-compatible shape: {"IsTor": bool, "IP": "..."}.

Usage: get_ip.py [--tor]
  --tor  this process is expected to egress via Tor. The flag is only a hint;
         IsTor is always taken from check.torproject.org's verdict, never forced
         by the flag — otherwise a Tor leak would be reported as a Tor success.
"""
import json
import sys

import requests  # patched by audit_shim via sitecustomize

IS_TOR = "--tor" in sys.argv[1:]


def main() -> int:
    # Expected: whether we *asked* to go through Tor. Verified: what the network
    # actually did, per check.torproject.org. They must match for a clean run.
    info = {"IsTor": False, "IP": "", "Expected": IS_TOR}
    try:
        # check.torproject.org returns {"IsTor": bool, "IP": "..."}.
        r = requests.get("https://check.torproject.org/api/ip", timeout=30)
        data = r.json()
        info["IP"] = str(data.get("IP", "")).strip()
        info["IsTor"] = bool(data.get("IsTor", False))
    except Exception:
        try:
            # Fallback resolver cannot attest Tor, so IsTor stays False here.
            r = requests.get("https://api.ipify.org?format=json", timeout=30)
            info["IP"] = str(r.json().get("ip", "")).strip()
        except Exception:
            pass
    if IS_TOR and not info["IsTor"]:
        info["Warning"] = "Tor was requested but egress is NOT via Tor"
    with open("tor_info.json", "w", encoding="utf-8") as f:
        json.dump(info, f)
    print(json.dumps(info))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
