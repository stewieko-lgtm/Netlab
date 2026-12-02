# VMware Workstation (Windows) hazırlığı

Bu belge, Windows bilgisayarınızda VMware Workstation Pro ile NetLab için bir Ubuntu 24.04 Server sanal makinesi
(VM) hazırlamayı anlatır. Sonra [README](../README.md#hızlı-kurulum)'deki 4 komutla NetLab'ı kurarsınız.

## 1. Ubuntu Server'ı indirin

[ubuntu.com/download/server](https://ubuntu.com/download/server) adresinden **Ubuntu Server 24.04 LTS** ISO
dosyasını indirin (yaklaşık 2 GB).

## 2. Yeni VM oluşturun

File → New Virtual Machine → **Typical** → "Installer disc image file (iso)" olarak indirdiğiniz ISO'yu seçin.
Ayarlar:

| Ayar | Değer |
|---|---|
| İşlemci | **2 veya daha fazla vCPU** |
| Bellek | **4–8 GB** |
| Disk | **30 GB** (tek dosya olabilir) |
| Ağ | **NAT** (aşağıya bakın) |

### Ağ: NAT seçin, Bridged değil

Bilgisayarınız WiFi ile bağlıysa **NAT** en sorunsuz yoldur. Bridged (köprü) modu WiFi'de çoğu zaman çalışmaz:
WiFi kartları kendi MAC adresi dışındaki çerçeveleri kabul etmez, bu yüzden VM ağdan IP alamayabilir ya da
bağlantı kesilip durur. NAT'ta VM, Windows'un bağlantısını paylaşır; WiFi'de de kablolu ağda da aynı çalışır.
(NetLab zaten lab'ların İnternet çıkışı için kendi NAT'ını kullanır.)

VM ayarlarında: Edit virtual machine settings → Network Adapter → **NAT: Used to share the host's IP address**.

## 3. Sanallaştırmayı açın (Aşama 2 için, şimdilik isteğe bağlı)

NetLab Aşama 1 (konteyner cihazlar) bunu gerektirmez. İleride Cisco vb. VM imajlarını çalıştırmak için VM
içinde donanım sanallaştırma gerekir:

VM kapalıyken: Edit virtual machine settings → Hardware → **Processors** → **Virtualize Intel VT-x/EPT or AMD-V/RVI**
kutusunu işaretleyin.

Bu kutu işaretlenemiyor ya da VM açılırken "VT-x is not available" benzeri bir hata veriyorsa, Windows'un Hyper-V
özellikleri sanallaştırmayı kendisi için tutuyordur:

1. BIOS/UEFI'de Intel VT-x / AMD-V'nin açık olduğundan emin olun.
2. Windows'ta **Çekirdek yalıtımı → Bellek bütünlüğü** (Memory Integrity) özelliğini kapatın (Windows Güvenliği → Cihaz güvenliği).
3. "Windows özelliklerini aç/kapat" bölümünden **Hyper-V**, **Sanal Makine Platformu**, **Windows Hipervizör Platformu**
   işaretlerini kaldırın.
4. Yönetici komut isteminde `bcdedit /set hypervisorlaunchtype off` çalıştırıp bilgisayarı yeniden başlatın.

> **Güvenlik uyarısı:** Bellek bütünlüğü ve Hyper-V/VBS, Windows'u çekirdek düzeyi saldırılara karşı korur.
> Bunları kapatmak güvenliği azaltır; WSL2, Docker Desktop ve bazı güvenlik özellikleri de etkilenebilir.
> Yalnızca Aşama 2 için gerçekten gerekirse yapın. Geri almak için `bcdedit /set hypervisorlaunchtype auto`
> ve özellikleri yeniden açın.

## 4. Ubuntu'yu kurun

VM'i açın ve kurulum sihirbazını izleyin. Önemli noktalar:

- Dil English kalabilir; klavyenizi seçin.
- Ağ: otomatik (DHCP) bırakın.
- Disk: varsayılan ("Use an entire disk") yeterli.
- **"Install OpenSSH server" seçeneğini işaretleyin** (Windows'tan PuTTY/Terminal ile bağlanıp komutları yapıştırabilirsiniz).
- Kullanıcı adı ve parola belirleyin; kurulum bitince yeniden başlatın ve giriş yapın.

## 5. VM'in IP adresini bulun

```
ip a
```

`ens33` (veya benzeri) arayüzünde `inet 192.168.x.y/24` biçiminde bir adres görürsünüz; `192.168.x.y` VM'in IP'sidir.
Windows'tan SSH: `ssh kullanici@192.168.x.y`. Sonra README'deki kurulum komutlarını çalıştırın.

## 6. Windows tarayıcısından erişim

NAT'ta Windows, VM'in IP adresine doğrudan erişebilir. Windows'ta tarayıcıyı açıp
`http://192.168.x.y:8080` adresine gidin.

## 7. Ev ağındaki başka cihazdan erişim (isteğe bağlı)

Telefon/başka bilgisayardan açmak için Windows'ta bir port yönlendirmesi gerekir:

1. VMware: **Edit → Virtual Network Editor** → **Change Settings** (yönetici onayı) → **VMnet8** (NAT) →
   **NAT Settings…** → **Add…**
2. Host port: **8080**, Type: TCP, Virtual machine IP address: **VM'in IP'si**, VM port: **8080** → OK.
3. **Windows Defender Güvenlik Duvarı**'nda gelen bağlantıya izin verin: yönetici PowerShell'de
   `New-NetFirewallRule -DisplayName "NetLab 8080" -Direction Inbound -Protocol TCP -LocalPort 8080 -Action Allow -Profile Private`
4. Diğer cihazdan `http://<Windows-bilgisayarın-WiFi-IP'si>:8080` adresini açın.

NetLab parola korumalıdır ama yalnızca güvendiğiniz ağda açın; İnternet'e yönlendirmeyin.

## KVM / virt-manager (Linux)

- Ağ: varsayılan **NAT (default)** ağını kullanın; VM IP'sine ana makineden doğrudan erişirsiniz.
- Nested (iç içe) sanallaştırma (Aşama 2): `cat /sys/module/kvm_intel/parameters/nested` çıktısı `Y` olmalı. Değilse:
  `echo "options kvm_intel nested=1" | sudo tee /etc/modprobe.d/kvm-nested.conf`, ardından `kvm_intel` modülünü
  yeniden yükleyin ya da yeniden başlatın (AMD için `kvm_amd`). virt-manager'da VM'in CPU ayarında
  **Copy host CPU configuration (host-passthrough)** seçin.

## VMware ESXi

Aşama 2 için: ESXi'de VM'in CPU ayarlarında **Hardware virtualization → Expose hardware assisted virtualization**
kutusunu işaretleyin. Bu olmazsa VM kapalıyken `.vmx` dosyasına `vhv.enable = "TRUE"` satırını ekleyin.
Sanal anahtarın "Promiscuous mode" ayarına NetLab Aşama 1'de ihtiyaç yoktur.
