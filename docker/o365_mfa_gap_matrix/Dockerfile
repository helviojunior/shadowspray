# ShadowSpray O365 MFA gap-matrix image.
# Runs o365_mfa_gap_matrix.py against a single found credential to confirm it is
# real (vs. a false positive) and to find MFA/Conditional-Access gaps. Same
# scaffolding as the TrevorSpray image: optional Tor via USE_TOR, the outbound-
# HTTP audit shim, a stable per-instance id, and an audited public-IP lookup.
# The gap-matrix script itself speaks raw urllib/smtplib/imaplib/poplib, but the
# audit shim and get_ip.py use `requests`, and urllib needs PySocks to egress via
# Tor's SOCKS proxy — both come from the `requests[socks]` install below.
FROM python:3.11-slim

USER root
WORKDIR /u01/

RUN apt-get update && apt-get install -y --no-install-recommends \
    tor proxychains4 curl ca-certificates coreutils procps tini sudo \
  && rm -rf /var/lib/apt/lists/*

# requests[socks] -> requests + PySocks (urllib SOCKS egress) + the audit shim's
# patch targets. Kept minimal; the script relies on nothing else from pip.
RUN pip install --no-cache-dir 'requests[socks]'

ENV LANG=C.UTF-8
ENV TZ=UTC
RUN ln -snf /usr/share/zoneinfo/$TZ /etc/localtime && echo $TZ > /etc/timezone

RUN echo "ALL ALL=(ALL) NOPASSWD:ALL" >> /etc/sudoers

# Tor config
RUN printf '%s\n' \
  'Log notice stdout' \
  'Log notice file /var/log/tor/notices.log' \
  'SocksPort 127.0.0.1:9050' \
  'RunAsDaemon 0' \
  'DataDirectory /var/lib/tor' \
  > /etc/tor/torrc \
  && mkdir -p /var/lib/tor /var/log/tor \
  && chown -R debian-tor:debian-tor /var/lib/tor /var/log/tor \
  && chmod 700 /var/lib/tor

# ProxyChains: socks5 -> tor
RUN printf '%s\n' \
  'dynamic_chain' 'proxy_dns' 'tcp_read_time_out 15000' 'tcp_connect_time_out 8000' \
  '' '[ProxyList]' 'socks5  127.0.0.1 9050' \
  > /etc/proxychains4.conf

# ShadowSpray audit shim + helpers (sitecustomize auto-loads the shim for every
# python process via PYTHONPATH) + the MFA gap-matrix script.
RUN mkdir -p /opt/shadowspray
COPY audit_shim.py sitecustomize.py get_ip.py o365_mfa_gap_matrix.py /opt/shadowspray/
ENV PYTHONPATH=/opt/shadowspray

COPY run.sh /usr/local/bin/run.sh
RUN chmod +x /usr/local/bin/run.sh /opt/shadowspray/get_ip.py /opt/shadowspray/o365_mfa_gap_matrix.py

ENTRYPOINT ["/usr/bin/tini","--","/usr/local/bin/run.sh"]
