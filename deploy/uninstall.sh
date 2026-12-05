#!/usr/bin/env bash
# NetLab'ı kaldırır: servis, binary (ve --purge ile yapılandırma, veri, imajlar).
#
# Kullanım: sudo ./deploy/uninstall.sh [--purge] [--yes] [--dry-run]
#   --purge   /etc/netlab, /var/lib/netlab (kayıtlı lab'lar!) ve netlab imajlarını da siler (onay ister)
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
. "$here/lib.sh"

DRY=0
YES=0
PURGE=0
for a in "$@"; do
    case "$a" in
        --purge) PURGE=1 ;;
        --yes | -y) YES=1 ;;
        --dry-run) DRY=1 ;;
        -h | --help)
            sed -n '2,6p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
            exit 0
            ;;
        *) die "Bilinmeyen seçenek: $a" ;;
    esac
done
need_root

if [ "$PURGE" = 1 ]; then
    warn "--purge: yapılandırma (parola), kayıtlı tüm lab'lar ve netlab imajları SİLİNECEK."
    confirm "Emin misiniz?" || die "İptal edildi."
fi

step "Servis durduruluyor"
if have_systemd && [ -f /etc/systemd/system/netlab.service ]; then
    # Servis durunca netlab açık lab'ları yıkar (TimeoutStopSec=60).
    run systemctl disable --now netlab || true
    run rm -f /etc/systemd/system/netlab.service
    run systemctl daemon-reload
    ok "netlab servisi kaldırıldı"
else
    info "systemd servisi yok"
fi
if have_systemd && [ -f /etc/systemd/system/netlab-memtune.service ]; then
    run systemctl disable --now netlab-memtune.service || true
    run rm -f /etc/systemd/system/netlab-memtune.service
    run systemctl daemon-reload
    ok "netlab-memtune (KSM) birimi kaldırıldı"
fi
if [ -f /etc/default/zramswap ] && grep -qsF "# NetLab tarafından yönetilir" /etc/default/zramswap; then
    if have_systemd; then run systemctl disable --now zramswap || true; fi
    run rm -f /etc/default/zramswap
    ok "zramswap kapatıldı ve NetLab yapılandırması silindi (zram-tools paketi korundu)"
fi
# Elle başlatılmış süreç varsa SIGTERM ile kapanmasını (lab temizliğini) bekle.
if pgrep -x netlab >/dev/null 2>&1; then
    info "Çalışan netlab süreci kapatılıyor (lab'lar yıkılıyor)..."
    run pkill -TERM -x netlab || true
    if [ "$DRY" = 0 ]; then
        for _ in $(seq 1 60); do pgrep -x netlab >/dev/null 2>&1 || break; sleep 1; done
        pgrep -x netlab >/dev/null 2>&1 && warn "netlab süreci hâlâ çalışıyor"
    fi
fi

step "Binary siliniyor"
run rm -f /usr/local/bin/netlab
ok "/usr/local/bin/netlab silindi"

if [ "$PURGE" = 1 ]; then
    step "Yapılandırma, veri ve imajlar siliniyor"
    run rm -rf /etc/netlab /var/lib/netlab
    run rm -f /root/netlab-ilk-parola.txt
    if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
        mapfile -t ids < <(docker ps -aq --filter label=netlab.lab 2>/dev/null || true)
        [ ${#ids[@]} -gt 0 ] && run docker rm -f "${ids[@]}" >/dev/null
        run docker rmi -f netlab/alpine-pc:latest netlab/alpine-pc:0.1.0 netlab/frr-router:latest netlab/frr-router:0.1.0 >/dev/null 2>&1 || true
    else
        info "Docker çalışmıyor; imajlar silinemedi (gerekirse: docker rmi netlab/alpine-pc netlab/frr-router)"
    fi
    ok "Temizlendi"
else
    if [ -f /root/netlab-ilk-parola.txt ]; then
        warn "/root/netlab-ilk-parola.txt düz metin parola içeriyor; ilk girişten sonra silinmelidir."
        if confirm "Bu dosya şimdi silinsin mi?"; then
            run rm -f /root/netlab-ilk-parola.txt
            ok "Parola dosyası silindi"
        fi
    fi
    info "Yapılandırma (/etc/netlab) ve veri (/var/lib/netlab) korundu; tamamen silmek için --purge."
fi
info "Paketler (docker.io, nftables, ...) silinmedi; başka işler için kullanılıyor olabilir."
printf '\n%s== Kaldırma tamam ==%s\n' "$C_GRN$C_BLD" "$C_OFF"
