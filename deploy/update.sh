#!/usr/bin/env bash
# NetLab'ı günceller: git pull, yeniden derleme, imajları yenileme, servisi yeniden başlatma.
# Not: servis yeniden başlayınca açık lab'lar kapanır.
#
# Kullanım: sudo ./deploy/update.sh [--yes] [--dry-run]
set -euo pipefail

# Tüm betik main() içinde: git pull sırasında bu dosya değişse bile bash yarım okumasın.
main() {
    here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
    repo="$(dirname "$here")"
    # shellcheck source=deploy/lib.sh
    # shellcheck disable=SC1091
    . "$here/lib.sh"

    DRY=0
    YES=0
    for a in "$@"; do
        case "$a" in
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

    step "Kaynak kod güncelleniyor (git pull)"
    if [ -n "$(git -C "$repo" -c safe.directory="$repo" status --porcelain --untracked-files=no 2>/dev/null)" ]; then
        die "Yerel değişiklikler var, güncelleme yapılamıyor. Değişiklikleri saklamak için: git stash   —   atmak için: git checkout .   (sonra betiği tekrar çalıştırın)"
    fi
    # root ile çalışırken depo başka kullanıcıya aitse git "dubious ownership" der; yalnızca bu komut için izin ver.
    run git -C "$repo" -c safe.directory="$repo" pull --ff-only

    step "Yeniden derleniyor ve imajlar güncelleniyor"
    if [ "$DRY" = 1 ]; then
        info "[dry-run] install.sh --yes ile aynı derleme/imaj adımları"
    fi
    cfg_runtime=docker
    grep -q '"runtime"[[:space:]]*:[[:space:]]*"netns"' /etc/netlab/config.json 2>/dev/null && cfg_runtime=netns
    # install.sh idempotenttir: paketler/yapılandırma/parola korunur; binary + imajlar yenilenir; servis yeniden başlar.
    args=(--yes --runtime "$cfg_runtime")
    [ "$DRY" = 1 ] && args+=(--dry-run)
    "$here/install.sh" "${args[@]}"
}

main "$@"
exit
