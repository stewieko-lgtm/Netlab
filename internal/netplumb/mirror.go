package netplumb

import (
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"
)

// forceU32 true ise matchall denenmeden doğrudan u32 filtresi kullanılır (test).
var forceU32 atomic.Bool

// SetMirrorForceU32ForTest matchall yerine u32 geri düşüş yolunu zorlar (yalnızca testler için).
func SetMirrorForceU32ForTest(on bool) { forceU32.Store(on) }

// MirrorPair, ns içindeki a ve b arayüzleri arasında iki yönlü L2 aktarma kurar:
// her ikisine ingress qdisc + matchall filtre + mirred egress redirect (karşı arayüze). İkisini up yapar.
// İdempotent olsun (var olan qdisc/filtreyi değiştirir). VM tap'i (b) ile lab arayüzü (a) için kullanılacak.
// Ortada hata olursa yaptığı kısmi kurulumu (ingress qdisc'ler) geri alır.
func MirrorPair(nsPath string, a, b string) (retErr error) {
	h, err := mirrorHandle(nsPath, a, b)
	if err != nil {
		return err
	}
	defer h.Close()
	la, err := h.LinkByName(a)
	if err != nil {
		return fmt.Errorf("arayüz %s: %w", a, err)
	}
	lb, err := h.LinkByName(b)
	if err != nil {
		return fmt.Errorf("arayüz %s: %w", b, err)
	}
	defer func() {
		if retErr == nil {
			return
		}
		for _, l := range []netlink.Link{la, lb} {
			if err := h.QdiscDel(ingressQdisc(l)); err != nil && !errors.Is(err, unix.ENOENT) && !errors.Is(err, unix.EINVAL) {
				retErr = errors.Join(retErr, fmt.Errorf("geri alma: %s ingress qdisc silinemedi: %w", l.Attrs().Name, err))
			}
		}
	}()
	for _, p := range [][2]netlink.Link{{la, lb}, {lb, la}} {
		if err := mirrorOne(h, p[0], p[1]); err != nil {
			return err
		}
	}
	for _, l := range []netlink.Link{la, lb} {
		if err := h.LinkSetUp(l); err != nil {
			return fmt.Errorf("%s up yapılamadı: %w", l.Attrs().Name, err)
		}
	}
	return nil
}

// UnmirrorPair MirrorPair'in kurduğu ingress qdisc'leri (ve filtreleri) kaldırır.
// Arayüz ya da qdisc yoksa hata vermez.
func UnmirrorPair(nsPath string, a, b string) error {
	h, err := mirrorHandle(nsPath, a, b)
	if err != nil {
		return err
	}
	defer h.Close()
	var errs []error
	for _, n := range []string{a, b} {
		l, err := h.LinkByName(n)
		if err != nil {
			continue
		}
		q := ingressQdisc(l)
		if err := h.QdiscDel(q); err != nil && !errors.Is(err, unix.ENOENT) && !errors.Is(err, unix.EINVAL) {
			errs = append(errs, fmt.Errorf("%s ingress qdisc silinemedi: %w", n, err))
		}
	}
	return errors.Join(errs...)
}

func mirrorHandle(nsPath, a, b string) (*netlink.Handle, error) {
	for _, n := range []string{a, b} {
		if err := checkName(n); err != nil {
			return nil, err
		}
	}
	ns, err := netns.GetFromPath(nsPath)
	if err != nil {
		return nil, fmt.Errorf("netns %s açılamadı: %w", nsPath, err)
	}
	defer ns.Close()
	return nsHandle(ns)
}

func ingressQdisc(l netlink.Link) *netlink.Ingress {
	return &netlink.Ingress{QdiscAttrs: netlink.QdiscAttrs{
		LinkIndex: l.Attrs().Index,
		Handle:    netlink.MakeHandle(0xffff, 0),
		Parent:    netlink.HANDLE_INGRESS,
	}}
}

// mirrorOne src'e gelen her çerçeveyi dst'nin egress'ine yönlendirir.
func mirrorOne(h *netlink.Handle, src, dst netlink.Link) error {
	// ingress qdisc "replace" ikinci kez EINVAL verir; varsa yeniden eklenmez.
	qs, err := h.QdiscList(src)
	if err != nil {
		return fmt.Errorf("%s qdisc listesi: %w", src.Attrs().Name, err)
	}
	has := false
	for _, q := range qs {
		if _, ok := q.(*netlink.Ingress); ok {
			has = true
		}
	}
	if !has {
		if err := h.QdiscAdd(ingressQdisc(src)); err != nil {
			return fmt.Errorf("%s ingress qdisc: %w", src.Attrs().Name, err)
		}
	}
	fa := netlink.FilterAttrs{
		LinkIndex: src.Attrs().Index,
		Parent:    netlink.MakeHandle(0xffff, 0),
		Priority:  1,
		Protocol:  unix.ETH_P_ALL,
	}
	acts := []netlink.Action{netlink.NewMirredAction(dst.Attrs().Index)}
	if forceU32.Load() {
		err = unix.EOPNOTSUPP
	} else {
		err = h.FilterReplace(&netlink.MatchAll{FilterAttrs: fa, Actions: acts})
	}
	if err != nil && (errors.Is(err, unix.ENOENT) || errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.EINVAL)) {
		// Çekirdekte cls_matchall yoksa (CONFIG_NET_CLS_MATCHALL=n) u32 "hepsini
		// eşle" (Sel=nil) filtresi aynı işi görür.
		err = h.FilterReplace(&netlink.U32{FilterAttrs: fa, Actions: acts})
	}
	if err != nil {
		return fmt.Errorf("%s matchall filtresi: %w", src.Attrs().Name, err)
	}
	return nil
}
