package netplumb

import (
	"fmt"
	"os/exec"
	"strings"
	"sync"
)

// Bridge güvenlik duvarı kuralları
//
// Docker br_netfilter'ı yükler (net.bridge.bridge-nf-call-iptables=1) ve
// iptables FORWARD politikasını DROP yapar. Bu durumda bir bridge'in
// portları arasında köprülenen (L2) çerçeveler de iptables/nft FORWARD
// kancasından geçer ve iif=oif=<bridge adı> olarak görüldüğü için düşer.
// Global bridge-nf-call-iptables=0 Docker'ı bozacağından, her netlab
// bridge'i için yalnızca o bridge'e özel bir "kabul" kuralı eklenir:
//
//   - nft `ip netlab` tablosu, forward zinciri (priority filter-1):
//     Docker'sız ama FORWARD DROP'lu sistemler için. Başka tablodaki bir DROP
//     paketi yine düşürür, bu yüzden Docker'lı sistemde asıl etkili olan:
//   - iptables DOCKER-USER zinciri (FORWARD'dan önce işlenir): -i br -o br ACCEPT.
//
// Kurallar comment olarak bridge adını taşır; Teardown/InternetHandle.Close
// aynı comment ile siler. Eklemeler idempotenttir.

// fwMu nft/iptables kural değişikliklerini süreç içinde sıralar (tablo
// silme ile ekleme yarışmasın).
var fwMu sync.Mutex

func bridgeNftRule(bridge string) string {
	return fmt.Sprintf(`iifname "%[1]s" oifname "%[1]s" accept comment "%[1]s"`, bridge)
}

// bridgeAllowAdd bridge için köprülenen trafiği kabul eden kuralları ekler.
func bridgeAllowAdd(bridge string) error {
	if err := checkName(bridge); err != nil {
		return err
	}
	fwMu.Lock()
	defer fwMu.Unlock()
	if nftAvailable() {
		out, _ := exec.Command("nft", "list", "table", "ip", nftTable).CombinedOutput()
		if !strings.Contains(string(out), fmt.Sprintf(`iifname "%[1]s" oifname "%[1]s"`, bridge)) {
			script := fmt.Sprintf("add table ip %[1]s\nadd chain ip %[1]s %[2]s { type filter hook forward priority filter - 1; policy accept; }\nadd rule ip %[1]s %[2]s %[3]s\n",
				nftTable, nftFwdChain, bridgeNftRule(bridge))
			if err := runNft(script); err != nil {
				return err
			}
		}
	}
	if !dockerUserPresent() {
		return nil
	}
	r := []string{"-i", bridge, "-o", bridge, "-m", "comment", "--comment", bridge, "-j", "ACCEPT"}
	if exec.Command("iptables", append([]string{"-C", dockerUser}, r...)...).Run() == nil {
		return nil
	}
	if out, err := exec.Command("iptables", append([]string{"-I", dockerUser}, r...)...).CombinedOutput(); err != nil {
		return fmt.Errorf("iptables %s kuralı eklenemedi: %w: %s", dockerUser, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// bridgeAllowRemove bridge'in kurallarını siler (Teardown'dan bağımsız kullanım için).
func bridgeAllowRemove(bridge string) error {
	own := func(c string) bool { return c == bridge }
	fwMu.Lock()
	defer fwMu.Unlock()
	err1 := dockerUserRemove(own)
	err2 := nftDeleteRules(own)
	if err1 != nil {
		return err1
	}
	return err2
}

func nftAvailable() bool {
	_, err := exec.LookPath("nft")
	return err == nil
}

// FirewallWarning iptables FORWARD politikası DROP olduğu halde DOCKER-USER
// zinciri yoksa (ör. Docker henüz başlamadı ya da silindi) bir Türkçe uyarı
// döner; aksi halde "". Bu durumda switch'ler üzerinden köprülenen trafik
// düşebilir. Docker yeniden başladıysa lab yeniden deploy edilince kurallar
// tekrar eklenir.
func FirewallWarning() string {
	if _, err := exec.LookPath("iptables"); err != nil {
		return ""
	}
	out, err := exec.Command("iptables", "-S", "FORWARD").Output()
	if err != nil || !strings.Contains(string(out), "-P FORWARD DROP") {
		return ""
	}
	if dockerUserPresent() {
		return ""
	}
	return "iptables FORWARD politikası DROP ama DOCKER-USER zinciri yok: switch üzerinden köprülenen trafik düşebilir (Docker çalışıyor mu? Docker'ı başlatıp lab'ı yeniden deploy edin)"
}
