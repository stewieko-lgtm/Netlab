#!/usr/bin/env bash
# NetLab cihaz imajlarını derler: netlab/alpine-pc ve netlab/frr-router
# (:latest ve :VERSION etiketleriyle). İdempotenttir; docker katman önbelleği kullanır.
#
# Ortam değişkenleri:
#   HTTPS_PROXY / HTTP_PROXY / NO_PROXY  varsa build-arg olarak geçirilir (imaja gömülmez).
#   NETLAB_BUILD_CA   proxy CA sertifikası (PEM); yoksa SSL_CERT_FILE/CURL_CA_BUNDLE denenir.
#                     Build sırasında geçici secret olarak verilir, imaja KALMAZ.
#   NETLAB_IMAGE_VERSION  sürüm etiketi (varsayılan 0.1.0)
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
version="${NETLAB_IMAGE_VERSION:-0.1.0}"
images=(alpine-pc frr-router)

if ! command -v docker >/dev/null 2>&1; then
    echo "hata: docker bulunamadı" >&2
    exit 1
fi
if ! docker info >/dev/null 2>&1; then
    echo "hata: docker daemon'a erişilemiyor (dockerd çalışıyor mu?)" >&2
    exit 1
fi

args=()
proxy_set=0
for v in HTTPS_PROXY HTTP_PROXY NO_PROXY https_proxy http_proxy no_proxy; do
    if [ -n "${!v:-}" ]; then
        args+=(--build-arg "$v=${!v}")
        case "$v" in HTTPS_PROXY | https_proxy | HTTP_PROXY | http_proxy) proxy_set=1 ;; esac
    fi
done

# Proxy yerel (loopback) bir adresteyse build konteyneri ona ancak host ağıyla ulaşır.
for v in HTTPS_PROXY https_proxy HTTP_PROXY http_proxy; do
    case "${!v:-}" in
        *://127.* | *://localhost* | *://\[::1\]*) args+=(--network host); break ;;
    esac
done

if [ "$proxy_set" = 1 ]; then
    ca="${NETLAB_BUILD_CA:-${SSL_CERT_FILE:-${CURL_CA_BUNDLE:-}}}"
    if [ -n "$ca" ] && [ -r "$ca" ]; then
        args+=(--secret "id=ca,src=$ca")
    fi
fi

export DOCKER_BUILDKIT=1
for name in "${images[@]}"; do
    tag="netlab/$name"
    echo "==> $tag:$version"
    docker build "${args[@]}" \
        -t "$tag:latest" -t "$tag:$version" \
        "$here/$name"
done

echo
docker images --format '{{.Repository}}:{{.Tag}}\t{{.Size}}' | grep -E '^netlab/(alpine-pc|frr-router):' || true
