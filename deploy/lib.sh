# shellcheck shell=bash
# NetLab kurulum betiklerinin ortak yardımcıları (install.sh, uninstall.sh, update.sh `source` eder).
# Beklenen değişkenler: DRY (1 = hiçbir şey değiştirme), YES (1 = soru sorma).

if [ -t 1 ]; then
    C_RED=$'\033[31m' C_GRN=$'\033[32m' C_YEL=$'\033[33m' C_BLU=$'\033[34m' C_BLD=$'\033[1m' C_OFF=$'\033[0m'
else
    C_RED='' C_GRN='' C_YEL='' C_BLU='' C_BLD='' C_OFF=''
fi

STEP_NO=0
step() { STEP_NO=$((STEP_NO + 1)); printf '\n%s[%s] %s%s\n' "$C_BLU$C_BLD" "$STEP_NO" "$*" "$C_OFF"; }
info() { printf '    %s\n' "$*"; }
ok() { printf '    %s✓%s %s\n' "$C_GRN" "$C_OFF" "$*"; }
warn() { printf '    %s⚠ %s%s\n' "$C_YEL" "$*" "$C_OFF" >&2; }
die() {
    printf '\n%s✗ %s%s\n' "$C_RED" "$*" "$C_OFF" >&2
    exit 1
}

# run komutu çalıştırır; --dry-run'da yalnızca yazdırır.
run() {
    if [ "${DRY:-0}" = 1 ]; then
        printf '    %s[dry-run]%s %s\n' "$C_YEL" "$C_OFF" "$*"
        return 0
    fi
    "$@"
}

# confirm "soru": --yes ise evet; terminal yoksa hayır; aksi halde sorar (varsayılan: hayır).
confirm() {
    [ "${YES:-0}" = 1 ] && return 0
    [ -t 0 ] || return 1
    local a
    read -r -p "    $1 [e/H] " a || return 1
    case "$a" in e | E | evet | Evet | y | Y) return 0 ;; esac
    return 1
}

# systemd PID 1 mi? (konteyner/WSL gibi ortamlarda değildir)
have_systemd() { [ -d /run/systemd/system ]; }

need_root() {
    if [ "$(id -u)" -ne 0 ]; then
        if [ "${DRY:-0}" = 1 ]; then
            warn "root değilsiniz; --dry-run olduğu için devam ediliyor (gerçek kurulumda: sudo ./deploy/$(basename "$0"))"
        else
            die "Bu betik root olarak çalışmalı: sudo ./deploy/$(basename "$0")"
        fi
    fi
}
