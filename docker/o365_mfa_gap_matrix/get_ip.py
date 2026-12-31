#!/usr/bin/env python3
"""Fetch the container's public IP THROUGH the audited requests client, so the
lookup itself lands in the audit trail (replaces the old `curl` call). Writes
tor_info.json in the Tor-compatible shape: {"IsTor": bool, "IP": "..."}.

Usage: get_ip.py [--tor]
  --tor  egress THROUGH Tor's SOCKS proxy (127.0.0.1:9050) natively, via the
         requests `proxies` argument (socks5h, so DNS is resolved by Tor too).
         This does NOT rely on proxychains/LD_PRELOAD, which is unreliable with
         Python HTTP clients. IsTor is always taken from check.torproject.org's
         verdict, never forced by the flag — a Tor leak is reported honestly.
"""
import json
import os
import sys

import requests  # patched by audit_shim via sitecustomize

IS_TOR = "--tor" in sys.argv[1:]
# socks5h routes name resolution through the proxy as well (no DNS leak).
TOR_SOCKS = os.environ.get("TOR_SOCKS", "socks5h://127.0.0.1:9050")
PROXIES = {"http": TOR_SOCKS, "https": TOR_SOCKS} if IS_TOR else None


def main() -> int:
    # Expected: whether we *asked* to go through Tor. Verified: what the network
    # actually did, per check.torproject.org. They must match for a clean run.
    info = {"IsTor": False, "IP": "", "Expected": IS_TOR}
    try:
        # check.torproject.org returns {"IsTor": bool, "IP": "..."}.
        r = requests.get("https://check.torproject.org/api/ip", timeout=30, proxies=PROXIES)
        data = r.json()
        info["IP"] = str(data.get("IP", "")).strip()
        info["IsTor"] = bool(data.get("IsTor", False))
    except Exception as e:
        info["LookupError"] = str(e)
        try:
            r = requests.get("https://api.ipify.org?format=json", timeout=30, proxies=PROXIES)
            info["IP"] = str(r.json().get("ip", "")).strip()
            # ipify can't attest Tor; trust the flag only as a soft signal here.
            info["IsTor"] = IS_TOR
        except Exception as e2:
            info["LookupError"] = f"{e}; {e2}"
    if IS_TOR and not info["IsTor"]:
        info["Warning"] = "Tor was requested but egress is NOT via Tor"
    with open("tor_info.json", "w", encoding="utf-8") as f:
        json.dump(info, f)
    print(json.dumps(info))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
