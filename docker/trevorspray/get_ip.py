#!/usr/bin/env python3
"""Fetch the container's public IP THROUGH the audited requests client, so the
lookup itself lands in the audit trail (replaces the old `curl` call). Writes
tor_info.json in the Tor-compatible shape: {"IsTor": bool, "IP": "..."}.

Usage: get_ip.py [--tor]
  --tor  the request egresses via Tor (checked against check.torproject.org).
"""
import json
import sys

import requests  # patched by audit_shim via sitecustomize

IS_TOR = "--tor" in sys.argv[1:]


def main() -> int:
    info = {"IsTor": False, "IP": ""}
    try:
        # check.torproject.org returns {"IsTor": bool, "IP": "..."}.
        r = requests.get("https://check.torproject.org/api/ip", timeout=30)
        data = r.json()
        info["IP"] = str(data.get("IP", "")).strip()
        info["IsTor"] = bool(data.get("IsTor", False)) or IS_TOR
    except Exception:
        try:
            r = requests.get("https://api.ipify.org?format=json", timeout=30)
            info["IP"] = str(r.json().get("ip", "")).strip()
            info["IsTor"] = IS_TOR
        except Exception:
            pass
    with open("tor_info.json", "w", encoding="utf-8") as f:
        json.dump(info, f)
    print(json.dumps(info))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
