package lab

import (
	"fmt"

	"github.com/stewieko-lgtm/netlab/internal/sysinfo"
)

// ksmNote KSM durumunu hata metnine eklenecek kısa nota çevirir.
func (m *Manager) ksmNote() string {
	read := m.VM.KSM
	if read == nil {
		read = func() (sysinfo.KSMInfo, error) { return sysinfo.ReadKSM("/sys") }
	}
	k, err := read()
	switch {
	case err != nil:
		return "KSM durumu okunamadı"
	case k.Enabled:
		return fmt.Sprintf("KSM açık (şu an %.1f GB tasarruf)", float64(k.SavedBytes)/gib)
	default:
		return "KSM kapalı — sudo ./deploy/install.sh ile açılabilir"
	}
}

// checkRAM toplam vm RAM'inin (MB) boş RAM × 0,9 × aşırı tahsis çarpanını aşıp
// aşmadığını denetler; aşıyorsa deploy reddedilir. VMSupport.RAMCheck kapalıysa
// denetlenmez.
func (m *Manager) checkRAM(e *entry, totalMB int) error {
	if !m.VM.RAMCheck {
		return nil
	}
	avail := m.VM.MemAvailable
	if avail == nil {
		avail = MemAvailableFromProc
	}
	free, err := avail()
	if err != nil {
		m.warn(e, "boş RAM okunamadı, RAM denetimi atlandı: %v", err)
		return nil
	}
	factor := m.VM.RAMOvercommit
	if factor <= 0 {
		factor = 1
	}
	need := float64(uint64(totalMB) * mib)
	base := float64(free) * 0.9
	limit := base * factor
	if need > limit {
		return fmt.Errorf("Yetersiz RAM: %.1f GB gerekli, %.1f GB boş (sınır %.1f GB = boş × 0,9 × aşırı tahsis %.2g). %s. Düğüm RAM'lerini düşürün ya da config.json'da vm.ramOvercommit (1.0–4.0) değerini artırın.",
			need/gib, float64(free)/gib, limit/gib, factor, m.ksmNote())
	}
	if factor > 1 && need > base {
		m.warn(e, "RAM aşırı tahsisli (%.1f GB gerekli, %.1f GB boş); KSM/swap yoksa OOM riski", need/gib, float64(free)/gib)
	}
	return nil
}
