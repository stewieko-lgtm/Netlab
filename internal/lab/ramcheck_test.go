package lab

import (
	"errors"
	"strings"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/sysinfo"
)

func ramMgr(free uint64, factor float64, ksm func() (sysinfo.KSMInfo, error)) (*Manager, *entry) {
	m := New(nil, nil, "eth0")
	m.VM = &VMSupport{RAMCheck: true, RAMOvercommit: factor, KSM: ksm,
		MemAvailable: func() (uint64, error) { return free, nil }}
	return m, &entry{}
}

func TestCheckRAM(t *testing.T) {
	on := func() (sysinfo.KSMInfo, error) { return sysinfo.KSMInfo{Enabled: true, SavedBytes: 3 << 29}, nil }
	off := func() (sysinfo.KSMInfo, error) { return sysinfo.KSMInfo{}, nil }
	bad := func() (sysinfo.KSMInfo, error) { return sysinfo.KSMInfo{}, errors.New("x") }

	// 10 GiB boş: sınır 9 GiB (çarpan 1), 18 GiB (çarpan 2).
	m, e := ramMgr(10<<30, 0, off)
	if err := m.checkRAM(e, 9*1024); err != nil {
		t.Fatalf("kabul: %v", err)
	}
	err := m.checkRAM(e, 10*1024)
	if err == nil || !strings.HasPrefix(err.Error(), "Yetersiz RAM: 10.0 GB gerekli, 10.0 GB boş") ||
		!strings.Contains(err.Error(), "KSM kapalı — sudo ./deploy/install.sh ile açılabilir") {
		t.Fatalf("ret: %v", err)
	}
	if len(e.state.Warnings) != 0 {
		t.Fatalf("uyarı olmamalı: %v", e.state.Warnings)
	}

	m, e = ramMgr(10<<30, 0, on)
	if err := m.checkRAM(e, 10*1024); err == nil || !strings.Contains(err.Error(), "KSM açık (şu an 1.5 GB tasarruf)") {
		t.Fatalf("ksm açık: %v", err)
	}
	m, e = ramMgr(10<<30, 0, bad)
	if err := m.checkRAM(e, 10*1024); err == nil || !strings.Contains(err.Error(), "KSM durumu okunamadı") {
		t.Fatalf("ksm hata: %v", err)
	}

	// Çarpan 2: 12 GiB sınır içinde ama 9 GiB üstü -> uyarı; 19 GiB -> ret.
	m, e = ramMgr(10<<30, 2, off)
	if err := m.checkRAM(e, 12*1024); err != nil {
		t.Fatalf("aşırı tahsis kabul: %v", err)
	}
	if len(e.state.Warnings) != 1 || !strings.Contains(e.state.Warnings[0], "RAM aşırı tahsisli (12.0 GB gerekli, 10.0 GB boş)") {
		t.Fatalf("uyarı: %v", e.state.Warnings)
	}
	if err := m.checkRAM(e, 19*1024); err == nil || !strings.Contains(err.Error(), "aşırı tahsis 2") {
		t.Fatalf("ret: %v", err)
	}
	// Çarpan 2 ama sığıyor: uyarı yok.
	m, e = ramMgr(10<<30, 2, off)
	if err := m.checkRAM(e, 8*1024); err != nil || len(e.state.Warnings) != 0 {
		t.Fatalf("uyarısız kabul: %v %v", err, e.state.Warnings)
	}
}
