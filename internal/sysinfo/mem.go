package sysinfo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrUnsupported bilgi bu sistemde okunamadığında (ör. çekirdekte KSM yok) döner.
var ErrUnsupported = errors.New("sysinfo: desteklenmiyor")

// KSMInfo çekirdek KSM (Kernel Samepage Merging) durumudur.
type KSMInfo struct {
	Enabled     bool   // run == 1
	SharedBytes uint64 // pages_shared × sayfa boyutu
	SavedBytes  uint64 // pages_sharing × sayfa boyutu
}

// SwapInfo takas (swap) durumudur.
type SwapInfo struct {
	Total, Free uint64 // bayt
	Zram        bool   // en az bir /dev/zram* takas aygıtı var
}

// pageSize KSM sayfa sayısını bayta çevirir (testte değiştirilebilir).
var pageSize = uint64(os.Getpagesize())

// ReadKSM sysRoot altındaki (ör. "/sys") kernel/mm/ksm değerlerini okur.
// kernel/mm/ksm dizini yoksa ErrUnsupported döner.
func ReadKSM(sysRoot string) (KSMInfo, error) {
	dir := filepath.Join(sysRoot, "kernel", "mm", "ksm")
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return KSMInfo{}, ErrUnsupported
	}
	read := func(name string) (uint64, error) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return 0, err
		}
		return strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	}
	run, err := read("run")
	if err != nil {
		return KSMInfo{}, err
	}
	shared, err := read("pages_shared")
	if err != nil {
		return KSMInfo{}, err
	}
	sharing, err := read("pages_sharing")
	if err != nil {
		return KSMInfo{}, err
	}
	return KSMInfo{Enabled: run == 1, SharedBytes: shared * pageSize, SavedBytes: sharing * pageSize}, nil
}

// ReadSwap procRoot altındaki (ör. "/proc") meminfo'dan takas toplamını/boşunu,
// swaps'tan zram aygıtı olup olmadığını okur. swaps okunamazsa Zram=false kalır.
func ReadSwap(procRoot string) (SwapInfo, error) {
	var si SwapInfo
	b, err := os.ReadFile(filepath.Join(procRoot, "meminfo"))
	if err != nil {
		return si, err
	}
	var gotT, gotF bool
	for _, ln := range strings.Split(string(b), "\n") {
		f := strings.Fields(ln)
		if len(f) < 2 {
			continue
		}
		var dst *uint64
		switch f[0] {
		case "SwapTotal:":
			dst, gotT = &si.Total, true
		case "SwapFree:":
			dst, gotF = &si.Free, true
		default:
			continue
		}
		v, perr := strconv.ParseUint(f[1], 10, 64)
		if perr != nil {
			return SwapInfo{}, perr
		}
		if len(f) > 2 && strings.EqualFold(f[2], "kB") {
			v *= 1024
		}
		*dst = v
	}
	if !gotT || !gotF {
		return SwapInfo{}, fmt.Errorf("sysinfo: meminfo'da SwapTotal/SwapFree yok")
	}
	if sb, err := os.ReadFile(filepath.Join(procRoot, "swaps")); err == nil {
		for _, ln := range strings.Split(string(sb), "\n") {
			if strings.HasPrefix(ln, "/dev/zram") {
				si.Zram = true
				break
			}
		}
	}
	return si, nil
}
