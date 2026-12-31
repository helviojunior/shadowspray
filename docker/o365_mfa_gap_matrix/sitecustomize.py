"""Auto-loaded by every Python process (sits on PYTHONPATH). It installs the
ShadowSpray outbound-HTTP audit shim so TrevorSpray's own requests/httpx calls
are recorded without touching TrevorSpray's code."""
try:
    import audit_shim  # noqa: F401
except Exception:
    # Auditing must never prevent the spray from running.
    pass
