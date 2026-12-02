# NetLab PC imajı: Alpine + ağ tanılama araçları.
FROM alpine:3.20

LABEL org.opencontainers.image.title="netlab/alpine-pc" \
      org.opencontainers.image.description="NetLab sanal bilgisayar imajı (Alpine 3.20, ağ araçları)" \
      org.opencontainers.image.version="0.1.0" \
      org.opencontainers.image.base.name="docker.io/library/alpine:3.20" \
      org.opencontainers.image.licenses="MIT"

# Geçici proxy CA'sı (yalnızca build sırasında, secret olarak): apk'nin güven
# deposu bu RUN içinde genişletilir ve aynı RUN'da eski hâline döndürülür; CA
# imaja KALMAZ. Secret verilmezse adım normal çalışır.
RUN --mount=type=secret,id=ca,required=false \
    set -eu; \
    bundle=/etc/ssl/certs/ca-certificates.crt; \
    if [ -s /run/secrets/ca ]; then cp "$bundle" /tmp/ca.orig; cat /run/secrets/ca >> "$bundle"; fi; \
    apk add --no-cache \
        iproute2 iputils traceroute tcpdump bash curl bind-tools iperf3 mtr busybox-extras nano; \
    if [ -s /tmp/ca.orig ]; then cp /tmp/ca.orig "$bundle"; rm -f /tmp/ca.orig; fi

COPY netlab-pc-init /usr/local/bin/netlab-pc-init
COPY bashrc /root/.bashrc
COPY motd /etc/motd
RUN chmod 0755 /usr/local/bin/netlab-pc-init \
 && printf '[ -f ~/.bashrc ] && . ~/.bashrc\n' > /root/.bash_profile \
 && sed -i 's#^root:\(.*\):/bin/ash$#root:\1:/bin/bash#' /etc/passwd

ENV TERM=xterm-256color
CMD ["/usr/local/bin/netlab-pc-init"]
