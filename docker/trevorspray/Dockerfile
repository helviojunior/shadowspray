# ShadowSpray TrevorSpray image.
# Based on the o365spray image, plus: the outbound-HTTP audit shim, a stable
# per-instance id, and an audited (Python) public-IP lookup. Tor is optional at
# runtime via USE_TOR (built in either way).
FROM python:3.11-slim

USER root
WORKDIR /u01/

RUN apt-get update && apt-get install -y --no-install-recommends \
    tor proxychains4 curl ca-certificates coreutils procps tini sudo \
    git gcc python3-dev \
  && rm -rf /var/lib/apt/lists/*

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

# TrevorSpray + SOCKS support for native Tor routing (requests=PySocks,
# httpx=socksio) so we never depend on proxychains/LD_PRELOAD.
RUN python3 -m pip install -U git+https://github.com/blacklanternsecurity/trevorspray \
 && python3 -m pip install -U pysocks socksio

# ShadowSpray audit shim + helpers (sitecustomize auto-loads the shim for every
# python process via PYTHONPATH).
RUN mkdir -p /opt/shadowspray
COPY audit_shim.py sitecustomize.py get_ip.py /opt/shadowspray/
ENV PYTHONPATH=/opt/shadowspray

COPY run.sh /usr/local/bin/run.sh
RUN chmod +x /usr/local/bin/run.sh /opt/shadowspray/get_ip.py

ENTRYPOINT ["/usr/bin/tini","--","/usr/local/bin/run.sh"]
