# NetLab yönlendirici imajı: Alpine 3.20 + FRR 10.0 (alpine paketi).
FROM alpine:3.20

LABEL org.opencontainers.image.title="netlab/frr-router" \
      org.opencontainers.image.description="NetLab sanal yönlendirici imajı (Alpine 3.20, FRR)" \
      org.opencontainers.image.version="0.1.0" \
      org.opencontainers.image.base.name="docker.io/library/alpine:3.20" \
      org.opencontainers.image.licenses="MIT"

# Geçici proxy CA'sı için alpine-pc/Dockerfile'daki açıklamaya bakın.
RUN --mount=type=secret,id=ca,required=false \
    set -eu; \
    bundle=/etc/ssl/certs/ca-certificates.crt; \
    if [ -s /run/secrets/ca ]; then cp "$bundle" /tmp/ca.orig; cat /run/secrets/ca >> "$bundle"; fi; \
    apk add --no-cache \
        'frr~10.0' iproute2 iputils traceroute tcpdump bash; \
    if [ -s /tmp/ca.orig ]; then cp /tmp/ca.orig "$bundle"; rm -f /tmp/ca.orig; fi

COPY daemons /etc/frr/daemons
COPY vtysh.conf /etc/frr/vtysh.conf
COPY frr.conf /etc/frr/frr.conf
COPY bashrc /root/.bashrc
COPY netlab-router-init /usr/local/bin/netlab-router-init
RUN chmod 0755 /usr/local/bin/netlab-router-init \
 && printf '[ -f ~/.bashrc ] && . ~/.bashrc\n' > /root/.bash_profile \
 && sed -i 's#^root:\(.*\):/bin/ash$#root:\1:/bin/bash#' /etc/passwd \
 && chown frr:frr /etc/frr/frr.conf /etc/frr/daemons \
 && chown frr:frrvty /etc/frr/vtysh.conf \
 && chmod 0640 /etc/frr/frr.conf /etc/frr/vtysh.conf /etc/frr/daemons

ENV TERM=xterm-256color
CMD ["/usr/local/bin/netlab-router-init"]
