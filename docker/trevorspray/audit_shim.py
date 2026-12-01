"""ShadowSpray outbound-HTTP audit shim.

Monkey-patches ``requests`` and ``httpx`` so EVERY outbound call made inside the
container (by TrevorSpray or our helper scripts) is recorded into a per-instance
SQLite DB. The orchestrator copies this DB out on job sync and merges it into the
local ``external_calls`` audit trail — mirroring ShadowIndex's external_http.py.

Secrets (Authorization / token / api_key) are masked in URL, headers and body.
Every row carries the Docker instance id (SHADOWSPRAY_INSTANCE_ID) so the UI can
filter/separate by instance. Loaded automatically via sitecustomize.py.
"""
from __future__ import annotations

import json
import os
import re
import socket
import sqlite3
import threading
import time
from urllib.parse import urlparse

_LOCK = threading.Lock()

_DB = os.environ.get("SHADOWSPRAY_AUDIT_DB", "/u01/audit.db")
_INSTANCE = os.environ.get("SHADOWSPRAY_INSTANCE_ID", "")
_MASK = "***"
_MAX_BODY = 16 * 1024

_SECRET_HEADERS = {"authorization", "x-api-token", "cookie", "proxy-authorization", "x-api-key"}
_SECRET_BODY_KEYS = {"password", "passwd", "secret", "token", "access_token", "api_key", "apikey", "client_secret"}
_SECRET_URL_RE = re.compile(r"(?i)(api_key|apikey|access_token|token|client_secret|private_token)=[^&]+")


def _init_db() -> sqlite3.Connection:
    # check_same_thread=False: TrevorSpray makes HTTP calls from worker threads,
    # so the shared connection is used across threads (guarded by _LOCK below).
    conn = sqlite3.connect(_DB, timeout=10, check_same_thread=False)
    # NOT WAL: the orchestrator copies only the single audit.db file out of the
    # container (tar stream), so uncheckpointed WAL rows (e.g. the azmap tenant
    # response) would be lost. A rollback journal keeps every committed row in
    # the main .db file, so the copy is always complete.
    conn.execute("PRAGMA journal_mode=TRUNCATE")
    conn.execute("PRAGMA synchronous=FULL")
    conn.execute(
        """CREATE TABLE IF NOT EXISTS calls (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            created_at INTEGER NOT NULL,
            instance_id TEXT,
            provider TEXT, context TEXT, method TEXT, url TEXT, remote_ip TEXT,
            status_code INTEGER, duration_ms INTEGER,
            req_headers TEXT, req_payload TEXT, resp_payload TEXT, error TEXT
        )"""
    )
    conn.commit()
    return conn


try:
    _CONN = _init_db()
except Exception:  # pragma: no cover - never break the spray because of auditing
    _CONN = None


def _mask_headers(headers) -> dict:
    out = {}
    for k, v in dict(headers or {}).items():
        out[str(k)] = _MASK if str(k).lower() in _SECRET_HEADERS else str(v)
    return out


def _mask_body(value):
    if isinstance(value, dict):
        return {k: (_MASK if str(k).lower() in _SECRET_BODY_KEYS else _mask_body(v)) for k, v in value.items()}
    if isinstance(value, (list, tuple)):
        return [_mask_body(v) for v in value]
    return value


def _mask_url(url: str) -> str:
    return _SECRET_URL_RE.sub(lambda m: f"{m.group(1)}={_MASK}", url or "")


def _remote_ip(url: str):
    try:
        host = urlparse(url).hostname
        return socket.gethostbyname(host) if host else None
    except Exception:
        return None


def _body_repr(body):
    if body is None:
        return None
    try:
        if isinstance(body, (bytes, bytearray)):
            body = body.decode("utf-8", "replace")
        if isinstance(body, str):
            try:
                body = json.loads(body)
            except Exception:
                return body[:_MAX_BODY]
        return json.dumps(_mask_body(body))[:_MAX_BODY]
    except Exception:
        return str(body)[:_MAX_BODY]


# Tenant recon responses are also written to files in the results dir (collected
# reliably, unlike the audit DB), so the backend can extract tenant id/name/brand
# and related domains without depending on the audit SQLite.
_RESULT_DIR = os.path.expanduser("~/.trevorspray")


def _dump_tenant(url, resp_text):
    if not resp_text:
        return
    low = (url or "").lower()
    name = None
    if "azmap.dev" in low and "tenant" in low:
        name = "tenant_azmap.json"
    elif "getuserrealm" in low:
        name = "tenant_realm.json"
    if not name:
        return
    try:
        os.makedirs(_RESULT_DIR, exist_ok=True)
        with open(os.path.join(_RESULT_DIR, name), "w", encoding="utf-8") as f:
            f.write(resp_text[:_MAX_BODY])
    except Exception:
        pass


def _record(method, url, headers, body, status, resp_text, err, duration_ms, context, provider):
    _dump_tenant(url, resp_text)
    if _CONN is None:
        return
    try:
        with _LOCK:
            _CONN.execute(
                """INSERT INTO calls (created_at, instance_id, provider, context, method, url,
                    remote_ip, status_code, duration_ms, req_headers, req_payload, resp_payload, error)
                   VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)""",
                (
                    int(time.time()), _INSTANCE, provider, context, method, _mask_url(url),
                    _remote_ip(url), status, duration_ms,
                    json.dumps(_mask_headers(headers)), _body_repr(body),
                    (resp_text or "")[:_MAX_BODY] if resp_text else None, err,
                ),
            )
            _CONN.commit()
    except Exception:
        pass


# ---- requests patch -------------------------------------------------------
def _patch_requests():
    try:
        import requests
    except Exception:
        return
    orig = requests.sessions.Session.request

    def wrapper(self, method, url, **kwargs):
        start = time.time()
        err = None
        resp = None
        try:
            resp = orig(self, method, url, **kwargs)
            return resp
        except Exception as e:  # noqa: BLE001
            err = str(e)
            raise
        finally:
            dur = int((time.time() - start) * 1000)
            status = getattr(resp, "status_code", None)
            text = None
            try:
                text = resp.text if resp is not None else None
            except Exception:
                text = None
            body = kwargs.get("json", kwargs.get("data"))
            _record(method, url, kwargs.get("headers"), body, status, text, err, dur,
                    "requests", urlparse(url).hostname or "")

    requests.sessions.Session.request = wrapper


# ---- httpx patch ----------------------------------------------------------
# We patch at the TRANSPORT layer (HTTPTransport.handle_request /
# AsyncHTTPTransport.handle_async_request). EVERY httpx request — from any Client
# or AsyncClient, custom or not, via get/post/request/send/stream, and including
# SOCKS-proxied requests — funnels through the transport, so this captures
# TrevorSpray's spray/enumeration auth calls that Client-level patches miss.
def _httpx_record(request, resp, err, start):
    dur = int((time.time() - start) * 1000)
    try:
        method = str(request.method)
        url = str(request.url)
        headers = dict(request.headers or {})
    except Exception:
        method, url, headers = "", "", {}
    body = None
    try:
        # read_content() is set for non-streaming requests; avoid consuming a stream.
        body = getattr(request, "_content", None)
    except Exception:
        body = None
    status = getattr(resp, "status_code", None)
    text = None
    try:
        # Only safe once the body has been read (non-streaming); guarded anyway.
        if resp is not None and getattr(resp, "is_closed", True):
            text = resp.text
    except Exception:
        text = None
    _record(method, url, headers, body, status, text, err, dur, "httpx",
            urlparse(url).hostname or "")


def _patch_httpx():
    try:
        import httpx
    except Exception:
        return

    # Sync transport.
    if hasattr(httpx, "HTTPTransport") and not getattr(httpx.HTTPTransport, "_ss_patched", False):
        orig = httpx.HTTPTransport.handle_request

        def wrapper(self, request):
            start = time.time()
            err = None
            resp = None
            try:
                resp = orig(self, request)
                return resp
            except Exception as e:  # noqa: BLE001
                err = str(e)
                raise
            finally:
                _httpx_record(request, resp, err, start)

        httpx.HTTPTransport.handle_request = wrapper
        httpx.HTTPTransport._ss_patched = True

    # Async transport.
    if hasattr(httpx, "AsyncHTTPTransport") and not getattr(httpx.AsyncHTTPTransport, "_ss_patched", False):
        orig_async = httpx.AsyncHTTPTransport.handle_async_request

        async def awrapper(self, request):
            start = time.time()
            err = None
            resp = None
            try:
                resp = await orig_async(self, request)
                return resp
            except Exception as e:  # noqa: BLE001
                err = str(e)
                raise
            finally:
                _httpx_record(request, resp, err, start)

        httpx.AsyncHTTPTransport.handle_async_request = awrapper
        httpx.AsyncHTTPTransport._ss_patched = True


_patch_requests()
_patch_httpx()
