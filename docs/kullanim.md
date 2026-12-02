# NetLab kullanım kılavuzu (taslak)

> Bu dosya Adım 9'da başlatıldı; Adım 10 genişletecek.

## Cihaz imajları

İmajlar `images/build.sh` ile derlenir (`make images`):

| İmaj | Kullanım |
|---|---|
| `netlab/alpine-pc:latest` | PC: ip, ping, traceroute, tcpdump, dig, curl, iperf3, mtr, telnet, nano |
| `netlab/frr-router:latest` | Yönlendirici: FRR (zebra, staticd, ospfd, ospf6d, bgpd, ripd, isisd) |

İmaj yerelde yoksa dağıtım "imajı bulunamadı — `images/build.sh` çalıştırın" hatasıyla durur.

## Konsol

- PC düğümlerinde konsol `bash` açar.
- Yönlendirici düğümlerinde konsol varsayılan olarak **vtysh** açar (imajda vtysh yoksa bash'e düşer).
  vtysh'den `exit` konsol oturumunu kapatır; bash'e geçilmez.
- Yönlendiricide bash kabuğu istiyorsanız düğümün yapılandırmasında (`Config`) `"shell": "bash"`
  ayarlayın. `Config["shell"]` her tür için varsayılanı geçersiz kılar (ör. `"shell": "bash -l"`).
  Bash içinden `vtysh` komutuyla yönlendirici kabuğuna yine ulaşılır.
