#!/usr/bin/env bash
# NetLab kurulumu (Ubuntu 24.04). İdempotenttir: tekrar çalıştırmak güvenlidir
# (mevcut yapılandırma ve parola korunur).
#
# Kullanım: sudo ./deploy/install.sh [seçenekler]
#   --dry-run          hiçbir şeyi değiştirmeden ne yapılacağını göster
#   --yes, -y          soru sorma (varsayılan cevaplar)
#   --runtime docker|netns   cihaz çalışma ortamı (varsayılan docker)
#   --no-images        cihaz imajlarını derleme
#   --no-qemu          QEMU paketlerini (qemu-system-x86 qemu-utils ovmf genisoimage dosfstools mtools) kurma
#   --no-memtune       bellek ayarını (KSM + zram) yapma
#   --listen ADRES     dinleme adresi (varsayılan 0.0.0.0:8080; yalnızca yeni config için)
#   --help
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo="$(dirname "$here")"
# shellcheck source=lib.sh
. "$here/lib.sh"

DRY=0
YES=0
RUNTIME=docker
NO_IMAGES=0
NO_QEMU=0
NO_MEMTUNE=0
LISTEN=0.0.0.0:8080
BIN=/usr/local/bin/netlab
CONF_DIR=/etc/netlab
CONF=$CONF_DIR/config.json
DATA_DIR=/var/lib/netlab
UNIT=/etc/systemd/system/netlab.service
PW_FILE=/root/netlab-ilk-parola.txt

usage() { sed -n '2,13p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; }

while [ $# -gt 0 ]; do
    case "$1" in
        --dry-run) DRY=1 ;;
        --yes | -y) YES=1 ;;
        --no-images) NO_IMAGES=1 ;;
        --no-qemu) NO_QEMU=1 ;;
        --no-memtune) NO_MEMTUNE=1 ;;
        --runtime)
            [ $# -ge 2 ] || die "--runtime için değer gerekli (docker|netns)"
            RUNTIME=$2
            shift
            ;;
        --listen)
            [ $# -ge 2 ] || die "--listen için değer gerekli (ör. 0.0.0.0:8080)"
            LISTEN=$2
            shift
            ;;
        -h | --help)
            usage
            exit 0
            ;;
        *) die "Bilinmeyen seçenek: $1 (yardım: --help)" ;;
    esac
    shift
done
case "$RUNTIME" in docker | netns) ;; *) die "--runtime docker veya netns olmalı" ;; esac
[[ "$LISTEN" =~ ^[^[:space:]]*:[0-9]{1,5}$ ]] || die "--listen biçimi ADRES:PORT olmalı (ör. 0.0.0.0:8080)"
PORT=${LISTEN##*:}

printf '%sNetLab kurulumu%s%s\n' "$C_BLD" "$C_OFF" "$([ "$DRY" = 1 ] && echo ' (--dry-run: hiçbir şey değiştirilmeyecek)')"

# ---------------------------------------------------------------- 1. Denetimler
step "Sistem denetimleri"
need_root
if [ ! -f "$repo/go.mod" ] || [ ! -d "$repo/cmd/netlab" ]; then
    die "Depo dizini bulunamadı ($repo); betiği klonlanmış netlab deposundan çalıştırın."
fi

# shellcheck disable=SC1091
os_id=$(. /etc/os-release 2>/dev/null && echo "${ID:-?}")
# shellcheck disable=SC1091
os_ver=$(. /etc/os-release 2>/dev/null && echo "${VERSION_ID:-?}")
if [ "$os_id" = ubuntu ] && [ "$os_ver" = 24.04 ]; then
    ok "Ubuntu 24.04"
else
    warn "Bu betik Ubuntu 24.04 için yazıldı; bulunan: $os_id $os_ver"
    confirm "Yine de devam edilsin mi?" || die "İptal edildi."
fi

arch=$(uname -m)
X86=0
case "$arch" in
    x86_64)
        ok "Mimari: amd64"
        X86=1
        ;;
    aarch64 | arm64)
        warn "Mimari arm64: kurulum çalışır ama x86 VM imajları (QEMU/VM cihazları) çalışmaz; QEMU paketleri kurulmayacak."
        ;;
    *) warn "Bilinmeyen mimari: $arch" ;;
esac

KVM_MSG="KVM yok — sanal sunucuda iç içe sanallaştırma (nested virtualization) açılmalı; VM'ler çok yavaş çalışır, Juniper vJunos/vSRX çalışmaz"
if [ -e /dev/kvm ]; then
    ok "/dev/kvm var"
else
    warn "$KVM_MSG"
    info "VMware'de VT-x/EPT'yi açın — docs/vmware-hazirlik.md"
fi

SYSTEMD=0
if have_systemd; then
    SYSTEMD=1
    ok "systemd çalışıyor"
else
    warn "systemd çalışmıyor (konteyner/WSL?): servis adımları atlanacak, NetLab'ı elle başlatmanız gerekir."
fi

# --------------------------------------------------------------- 2. Paketler
step "Paketler (apt)"
pkgs=(nftables iptables dnsmasq-base iproute2 iputils-ping traceroute ca-certificates util-linux)
if [ "$RUNTIME" = docker ]; then
    # Docker başka yoldan (Docker CE / get.docker.com) kurulmuşsa docker.io ile çakışır; dokunma.
    if command -v dockerd >/dev/null 2>&1 && command -v docker >/dev/null 2>&1; then
        info "Docker zaten kurulu ($(command -v dockerd)); docker.io kurulmayacak"
        # images/build.sh BuildKit (--secret) kullanır; buildx eksikse Docker'ın kaynağına uygun paketi ekle.
        if ! docker buildx version >/dev/null 2>&1; then
            if dpkg -s docker-ce-cli >/dev/null 2>&1; then
                pkgs+=(docker-buildx-plugin)
            else
                pkgs+=(docker-buildx)
            fi
        fi
    else
        # Ubuntu'nun docker.io paketi buildx'i getirmez; imaj derlemesi için ayrıca gerekir.
        pkgs+=(docker.io docker-buildx)
    fi
fi

if [ "$NO_QEMU" = 1 ]; then
    info "--no-qemu: QEMU paketleri atlandı (VM cihazları çalışmaz)"
elif [ "$X86" = 1 ]; then
    pkgs+=(qemu-system-x86 qemu-utils ovmf) # ovmf: UEFI isteyen cihazlar (Nexus 9000v vb.)
    pkgs+=(genisoimage dosfstools mtools)   # VM day-0 medyası (ISO ve FAT)
else
    warn "x86_64 değil: QEMU paketleri (qemu-system-x86 qemu-utils) atlandı; VM cihazları çalışmaz."
fi

go_ok() { # PATH'teki go >= 1.22 mi?
    command -v go >/dev/null 2>&1 || return 1
    local v
    v=$(go env GOVERSION 2>/dev/null | sed 's/^go//') || return 1
    [[ "$v" =~ ^1\.([0-9]+) ]] && [ "${BASH_REMATCH[1]}" -ge 22 ]
}
if ! go_ok; then
    pkgs+=(golang-go)
fi

missing=()
for p in "${pkgs[@]}"; do
    dpkg -s "$p" >/dev/null 2>&1 || missing+=("$p")
done
if [ ${#missing[@]} -eq 0 ]; then
    ok "Gerekli paketlerin hepsi kurulu"
else
    info "Kurulacak: ${missing[*]}"
    run env DEBIAN_FRONTEND=noninteractive apt-get -o DPkg::Lock::Timeout=300 update -qq
    run env DEBIAN_FRONTEND=noninteractive apt-get -o DPkg::Lock::Timeout=300 install -y -qq "${missing[@]}"
    if [ "$DRY" = 1 ]; then info "(dry-run) paketler kurulacaktı"; else ok "Paketler kuruldu"; fi
fi
# dnsmasq-base yalnızca binary getirir; Ubuntu'nun systemd-resolved'ı ile çakışacak bir servis kurulmaz.
if systemctl is-enabled dnsmasq >/dev/null 2>&1; then
    warn "dnsmasq servisi etkin (eskiden kurulmuş); NetLab kendi dnsmasq'ını başlatır, çakışma olursa: sudo systemctl disable --now dnsmasq"
fi

# ---------------------------------------------------------------- 3. Docker
if [ "$RUNTIME" = docker ]; then
    step "Docker"
    if [ "$SYSTEMD" = 1 ]; then
        run systemctl enable --now docker
        ok "Docker etkin ve çalışıyor"
    else
        warn "systemd yok: Docker'ı elle başlatın (ör. dockerd &)."
    fi
fi

# ------------------------------------------------- Çekirdek modülü (netem)
step "Çekirdek modülü (sch_netem: link bozma)"
MODULES_CONF=/etc/modules-load.d/netlab.conf
if [ "$DRY" = 1 ]; then
    info "[dry-run] sch_netem $MODULES_CONF dosyasına yazılacak ve modprobe sch_netem çalıştırılacaktı"
else
    if ! grep -qxs sch_netem "$MODULES_CONF"; then
        install -d -m 0755 "$(dirname "$MODULES_CONF")"
        echo sch_netem >>"$MODULES_CONF"
    fi
    if modprobe sch_netem 2>/dev/null; then
        ok "sch_netem yüklü (açılışta otomatik yüklenir)"
    else
        warn "sch_netem yüklenemedi: link bozma (gecikme/kayıp) çalışmaz. Ubuntu'da: sudo apt install linux-modules-extra-$(uname -r)"
    fi
fi

# ------------------------------------------------- Bellek ayarı (KSM + zram)
step "Bellek ayarı (KSM + zram)"
MEMTUNE_UNIT=/etc/systemd/system/netlab-memtune.service
ZRAM_CONF=/etc/default/zramswap
ZRAM_MARK="# NetLab tarafından yönetilir"
if [ "$NO_MEMTUNE" = 1 ]; then
    info "--no-memtune: bellek ayarı atlandı"
else
    # KSM: aynı içerikli VM sayfalarını birleştirir (RAM tasarrufu).
    if [ ! -e /sys/kernel/mm/ksm/run ]; then
        warn "Çekirdekte KSM yok (/sys/kernel/mm/ksm/run); KSM atlandı."
    elif [ "$SYSTEMD" = 1 ]; then
        run install -m 0644 "$here/netlab-memtune.service" "$MEMTUNE_UNIT"
        run systemctl daemon-reload
        run systemctl enable --now netlab-memtune.service
        if [ "$DRY" = 1 ]; then info "(dry-run) KSM birimi kurulacaktı"; else ok "KSM etkin (netlab-memtune.service; açılışta otomatik)"; fi
    elif [ "$DRY" = 1 ]; then
        info "[dry-run] systemd yok; KSM değerleri doğrudan yazılırdı (kalıcı değil)"
    else
        echo 1000 >/sys/kernel/mm/ksm/pages_to_scan || true
        echo 50 >/sys/kernel/mm/ksm/sleep_millisecs || true
        if echo 1 >/sys/kernel/mm/ksm/run 2>/dev/null; then
            ok "KSM açıldı"
        else
            warn "KSM açılamadı."
        fi
        warn "systemd yok: KSM ayarı kalıcı değil; yeniden başlatınca tekrar çalıştırın."
    fi

    # zram: sıkıştırılmış bellek içi swap.
    if grep -qs '^/dev/zram' /proc/swaps; then
        ok "zram swap zaten etkin; atlandı"
    elif [ -f "$ZRAM_CONF" ] && ! grep -qsF "$ZRAM_MARK" "$ZRAM_CONF" && grep -qsEv '^[[:space:]]*(#|$)' "$ZRAM_CONF"; then
        # Elle düzenlenmiş (yorum dışı satırı olan) dosyaya dokunulmaz; paketin stok (tümü yorum) dosyası aşağıda yedeklenip yazılır.
        warn "$ZRAM_CONF zaten var ve elle düzenlenmiş; üzerine yazılmadı. zram'ı elle yapılandırın (ALGO=zstd PERCENT=50 PRIORITY=100)."
    elif [ "$SYSTEMD" = 0 ]; then
        info "systemd yok: zram atlandı"
    else
        zram_ok=1
        if ! dpkg -s zram-tools >/dev/null 2>&1; then
            run env DEBIAN_FRONTEND=noninteractive apt-get -o DPkg::Lock::Timeout=300 install -y -qq zram-tools || zram_ok=0
        fi
        if [ "$zram_ok" = 0 ]; then
            warn "zram-tools kurulamadı; zram atlandı (RAM aşırı tahsisinde swap olmadan OOM riski)."
        elif [ "$DRY" = 1 ]; then
            info "[dry-run] $ZRAM_CONF <- ALGO=zstd PERCENT=50 PRIORITY=100; systemctl enable --now zramswap"
        else
            if [ -f "$ZRAM_CONF" ] && ! grep -qsF "$ZRAM_MARK" "$ZRAM_CONF"; then
                cp -p "$ZRAM_CONF" "$ZRAM_CONF.netlab-yedek" && info "Stok $ZRAM_CONF yedeklendi: $ZRAM_CONF.netlab-yedek"
            fi
            printf '%s\nALGO=zstd\nPERCENT=50\nPRIORITY=100\n' "$ZRAM_MARK" >"$ZRAM_CONF"
            systemctl enable zramswap >/dev/null 2>&1 || true
            if systemctl restart zramswap; then
                ok "zram swap etkin (zstd, RAM'in %50'si)"
            else
                warn "zramswap başlatılamadı; bakın: sudo journalctl -u zramswap -n 20 --no-pager"
            fi
        fi
    fi
fi

# ------------------------------------------------------------- 4. Derleme
step "NetLab derleniyor"
GO=go
if ! go_ok; then
    for g in /usr/lib/go-1.2*/bin/go /usr/local/go/bin/go; do
        [ -x "$g" ] && GO=$g && break
    done
fi
if [ "$DRY" = 1 ]; then
    info "[dry-run] (cd $repo && GOTOOLCHAIN=local $GO build -trimpath -ldflags \"-s -w\" -o $BIN ./cmd/netlab)"
else
    command -v "$GO" >/dev/null 2>&1 || [ -x "$GO" ] || die "Go bulunamadı (golang-go kurulumu başarısız mı?)"
    info "Go sürümü: $("$GO" version) — ilk derleme bağımlılıkları indirir, birkaç dakika sürebilir"
    # sudo bazen kullanıcının HOME'unu korur; root dosyaları kullanıcı evine düşmesin diye sabitlenir.
    export HOME=/root GOCACHE=/root/.cache/go-build GOPATH=/root/go
    tmpbin=$(mktemp /usr/local/bin/.netlab-build.XXXXXX)
    # GOTOOLCHAIN=local: Go, kendi başına daha yeni bir araç zinciri indirmeye çalışmasın.
    (cd "$repo" && GOTOOLCHAIN=local "$GO" build -trimpath -ldflags "-s -w" -o "$tmpbin" ./cmd/netlab) ||
        {
            rm -f "$tmpbin"
            die "Derleme başarısız. İnternet erişimini (GOPROXY) kontrol edin: curl -sI https://proxy.golang.org"
        }
    chmod 0755 "$tmpbin"
    mv -f "$tmpbin" "$BIN"
    ok "$BIN ($("$BIN" version))"
fi

# --------------------------------------------------------------- 5. İmajlar
if [ "$RUNTIME" = docker ] && [ "$NO_IMAGES" = 0 ]; then
    step "Cihaz imajları (netlab/alpine-pc, netlab/frr-router)"
    if [ "$DRY" = 0 ]; then
        for _ in $(seq 1 30); do
            docker info >/dev/null 2>&1 && break
            sleep 1
        done
        docker info >/dev/null 2>&1 || die "Docker'a ulaşılamıyor; imajlar derlenemedi. Docker'ı başlatıp betiği tekrar çalıştırın."
    fi
    info "İlk derleme birkaç dakika sürer (Alpine paketleri indirilir)"
    run "$repo/images/build.sh"
    if [ "$DRY" = 1 ]; then info "(dry-run) imajlar derlenecekti"; else ok "İmajlar hazır"; fi
else
    step "Cihaz imajları"
    info "Atlandı ($([ "$RUNTIME" = docker ] && echo '--no-images' || echo 'runtime netns'))"
fi

# ----------------------------------------------------------- 6. Yapılandırma
step "Yapılandırma ($CONF)"
if [ -f "$CONF" ]; then
    ok "Mevcut yapılandırma korunuyor"
    [ "$LISTEN" != 0.0.0.0:8080 ] && info "--listen yok sayıldı; değiştirmek için $CONF dosyasındaki \"listen\" alanını düzenleyin."
    run chmod 600 "$CONF"
else
    info "Yeni yapılandırma yazılıyor"
    if [ "$DRY" = 1 ]; then
        info "[dry-run] $CONF <- {runtime: $RUNTIME, listen: $LISTEN, dataDir: $DATA_DIR, uplink: \"\"}"
    else
        install -d -m 0755 "$CONF_DIR"
        (
            umask 077
            cat >"$CONF" <<JSON
{
  "listen": "$LISTEN",
  "dataDir": "$DATA_DIR",
  "runtime": "$RUNTIME",
  "uplink": ""
}
JSON
        )
        chmod 600 "$CONF"
        ok "$CONF oluşturuldu"
    fi
fi
run install -d -m 0755 "$DATA_DIR"

# ---------------------------------------------------------------- 7. Parola
step "Web arayüzü parolası"
GENERATED_PW=""
if [ -f "$CONF" ] && grep -Eq '"passwordHash"[[:space:]]*:[[:space:]]*"[^"]+"' "$CONF"; then
    ok "Parola zaten tanımlı (değiştirmek için: sudo netlab passwd)"
elif [ "$DRY" = 1 ]; then
    info "[dry-run] terminal varsa 'netlab passwd' sorulur; yoksa rastgele parola üretilip $PW_FILE dosyasına yazılır"
elif [ -t 0 ] && [ -t 1 ]; then
    info "Tarayıcıdan giriş için bir parola belirleyin (en az 8 karakter)."
    until "$BIN" passwd -config "$CONF"; do warn "Tekrar deneyin."; done
else
    GENERATED_PW=$(LC_ALL=C tr -dc 'A-HJ-NP-Za-km-z2-9' </dev/urandom | head -c 16 || true)
    [ ${#GENERATED_PW} -eq 16 ] || die "Rastgele parola üretilemedi."
    printf '%s\n' "$GENERATED_PW" | "$BIN" passwd -config "$CONF" >/dev/null
    (
        umask 077
        printf '%s\n' "$GENERATED_PW" >"$PW_FILE"
    )
    chmod 600 "$PW_FILE"
    # Terminal yok (günlüğe/kayda gidebilir): parola ekrana yazılmaz, yalnızca dosya yolu söylenir.
    warn "Terminal olmadığı için rastgele bir parola üretildi ve $PW_FILE dosyasına yazıldı (0600)."
    warn "Görmek için: sudo cat $PW_FILE — girişten sonra parolayı değiştirin (sudo netlab passwd) ve dosyayı silin."
fi

# ------------------------------------------------------------ 8. systemd servisi
step "systemd servisi"
if [ "$SYSTEMD" = 1 ]; then
    run install -m 0644 "$here/netlab.service" "$UNIT"
    run systemctl daemon-reload
    run systemctl enable netlab
    run systemctl restart netlab
    if [ "$DRY" = 0 ]; then
        up=0
        for _ in $(seq 1 20); do
            if (exec 3<>"/dev/tcp/127.0.0.1/$PORT") 2>/dev/null; then
                up=1
                break
            fi
            sleep 1
        done
        if [ "$up" = 1 ]; then
            ok "netlab servisi çalışıyor (açılışta otomatik başlar)"
        else
            warn "Servis $PORT portunda yanıt vermedi; bakın: sudo journalctl -u netlab -n 50 --no-pager"
        fi
    fi
elif [ "$DRY" = 1 ]; then
    info "[dry-run] systemd yok; servis adımı atlanırdı"
else
    warn "systemd yok: servis kurulmadı. Elle başlatmak için:"
    info "sudo $BIN serve -config $CONF"
fi

# ------------------------------------------------------------------- 9. Doctor
step "Ortam denetimi (netlab doctor)"
if [ "$DRY" = 1 ]; then
    info "[dry-run] $BIN doctor -config $CONF"
elif "$BIN" doctor -config "$CONF"; then
    :
else
    warn "Doctor bazı sorunlar buldu; yukarıdaki → satırlarına bakın (docs/sorun-giderme.md)."
fi

# --------------------------------------------------------------- Son mesaj
printf '\n%s== Kurulum tamam ==%s\n' "$C_GRN$C_BLD" "$C_OFF"
# docker0/br-*/veth* gibi sanal arayüzlerin adresleri kullanıcıyı yanıltmasın.
ips=$(ip -4 -o addr show scope global 2>/dev/null | awk '$2 !~ /^(docker|br-|veth|nl-)/ {split($4,a,"/"); print a[1]}' | tr '\n' ' ' || true)
[ -n "${ips// /}" ] || ips=$(hostname -I 2>/dev/null || true)
if [ -n "${ips// /}" ]; then
    for ip in $ips; do
        case "$ip" in *:*) continue ;; esac
        printf '  Tarayıcıdan açın: %shttp://%s:%s%s\n' "$C_BLD" "$ip" "$PORT" "$C_OFF"
    done
else
    printf '  Tarayıcıdan açın: http://<VM-IP-adresi>:%s   (IP için: ip a)\n' "$PORT"
fi
if [ -n "$GENERATED_PW" ]; then
    printf '  Parola: %s dosyasında (sudo cat %s). İlk girişten sonra "sudo netlab passwd" ile değiştirin ve dosyayı silin: sudo rm %s\n' "$PW_FILE" "$PW_FILE" "$PW_FILE"
else
    printf '  Parola: kurulum sırasında belirlediğiniz (unuttuysanız: sudo netlab passwd; çalışan servise hemen yansır)\n'
fi
if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q '^Status: active'; then
    subnet=$(echo "$ips" | awk '{n=split($1,a,"."); if (n==4) printf "%s.%s.%s.0/24", a[1], a[2], a[3]}')
    printf '\n  %sUFW güvenlik duvarı etkin.%s Yerel ağdan erişim için (otomatik yapılmadı):\n' "$C_YEL" "$C_OFF"
    printf '    sudo ufw allow from %s to any port %s proto tcp\n' "${subnet:-<yerel-ağ>/24}" "$PORT"
fi
printf '\n  Kullanım kılavuzu: docs/kullanim.md   Sorun giderme: docs/sorun-giderme.md\n'
