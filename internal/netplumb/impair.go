package netplumb

import (
	"errors"
	"fmt"

	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"
)

// impairHandle root netem qdisc'inin tutamacıdır (1:).
var impairHandle = netlink.MakeHandle(1, 0)

// impairIsZero imp hiçbir bozulma içermiyorsa true döner.
func impairIsZero(imp model.Impairment) bool {
	return imp.DelayMs == 0 && imp.JitterMs == 0 && imp.LossPct == 0 && imp.RateMbit == 0
}

// shouldDeleteRoot qdisc listesinde root'ta bizim tutamacımızla (1:) kurulmuş
// netem varsa true döner (saf işlev). Başka türde ya da başka tutamaçlı root
// qdisc'e dokunulmaz.
func shouldDeleteRoot(qs []netlink.Qdisc) bool {
	for _, q := range qs {
		a := q.Attrs()
		if a.Parent == netlink.HANDLE_ROOT && a.Handle == impairHandle && q.Type() == "netem" {
			return true
		}
	}
	return false
}

// netemAttrs imp'i netem öznitelikleriyle eşler (saf işlev; birim testlenebilir).
// Gecikme us, hız bayt/sn cinsindendir. Jitter gecikme olmadan anlamsızdır
// (çekirdek yok sayar); bu yüzden gecikme 0 ise jitter de 0 yapılır.
// Hız netem'in kendi rate parametresiyle uygulanır (ayrı tbf/burst ayarı gerekmez).
func netemAttrs(imp model.Impairment) netlink.NetemQdiscAttrs {
	a := netlink.NetemQdiscAttrs{
		Latency: uint32(imp.DelayMs) * 1000,
		Loss:    float32(imp.LossPct),
	}
	if imp.DelayMs > 0 {
		a.Jitter = uint32(imp.JitterMs) * 1000
	}
	if imp.RateMbit > 0 {
		a.Rate64 = uint64(imp.RateMbit * 1e6 / 8)
		if a.Rate64 == 0 {
			a.Rate64 = 1
		}
	}
	return a
}

// SetImpairment ns içindeki ifName arayüzünün egress'ine imp'i root netem qdisc
// olarak uygular (qdisc replace; idempotent). Sıfır imp root qdisc'i siler
// (yalnızca tutamacı 1: olan netem'i; yoksa ya da başka türdeyse dokunmaz, hata vermez). Yalnızca root egress qdisc'e dokunur; ingress qdisc ve
// filtreler (mirror/mirred) etkilenmez.
func SetImpairment(ns netns.NsHandle, ifName string, imp model.Impairment) error {
	if err := imp.Validate(); err != nil {
		return err
	}
	if err := checkName(ifName); err != nil {
		return err
	}
	h, err := nsHandle(ns)
	if err != nil {
		return err
	}
	defer h.Close()
	l, err := h.LinkByName(ifName)
	if err != nil {
		return fmt.Errorf("%s bulunamadı: %w", ifName, err)
	}
	attrs := netlink.QdiscAttrs{LinkIndex: l.Attrs().Index, Parent: netlink.HANDLE_ROOT, Handle: impairHandle}
	if impairIsZero(imp) {
		qs, err := h.QdiscList(l)
		if err != nil {
			return fmt.Errorf("%s qdisc listesi okunamadı: %w", ifName, err)
		}
		if !shouldDeleteRoot(qs) {
			return nil // bizim netem'imiz yok; başka qdisc'e dokunulmaz
		}
		err = h.QdiscDel(&netlink.GenericQdisc{QdiscAttrs: attrs, QdiscType: "netem"})
		if err != nil && !errors.Is(err, unix.ENOENT) && !errors.Is(err, unix.ENODEV) {
			return fmt.Errorf("%s qdisc silinemedi: %w", ifName, err)
		}
		return nil
	}
	if err := h.QdiscReplace(netlink.NewNetem(attrs, netemAttrs(imp))); err != nil {
		return fmt.Errorf("%s netem uygulanamadı: %w", ifName, err)
	}
	return nil
}

// SetLinkUp ns içindeki ifName arayüzünü açar (up) ya da kapatır.
func SetLinkUp(ns netns.NsHandle, ifName string, up bool) error {
	h, err := nsHandle(ns)
	if err != nil {
		return err
	}
	defer h.Close()
	l, err := h.LinkByName(ifName)
	if err != nil {
		return fmt.Errorf("%s bulunamadı: %w", ifName, err)
	}
	if up {
		err = h.LinkSetUp(l)
	} else {
		err = h.LinkSetDown(l)
	}
	if err != nil {
		return fmt.Errorf("%s durumu değiştirilemedi: %w", ifName, err)
	}
	return nil
}

// DeleteLink ns içindeki ifName arayüzünü siler (veth ise karşı ucu da yok olur).
// Arayüz yoksa hata vermez.
func DeleteLink(ns netns.NsHandle, ifName string) error {
	h, err := nsHandle(ns)
	if err != nil {
		return err
	}
	defer h.Close()
	l, err := h.LinkByName(ifName)
	if err != nil {
		var nf netlink.LinkNotFoundError
		if errors.As(err, &nf) {
			return nil
		}
		return fmt.Errorf("%s aranamadı: %w", ifName, err)
	}
	if err := h.LinkDel(l); err != nil && !errors.Is(err, unix.ENODEV) {
		return fmt.Errorf("%s silinemedi: %w", ifName, err)
	}
	return nil
}
