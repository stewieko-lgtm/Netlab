package netplumb

import (
	"errors"
	"fmt"

	"github.com/stewieko-lgtm/netlab/internal/model"
	"github.com/vishvananda/netns"
)

// ErrImpairNotImplemented SetImpairment henüz gerçekleştirilmediğinde döner.
var ErrImpairNotImplemented = errors.New("netplumb: link bozulması (impair) henüz desteklenmiyor")

// SetImpairment ns içindeki ifName arayüzünün egress'ine imp'i uygular
// (sıfır değer = bozulma yok, qdisc kaldırılır).
// TODO(S2): tc netem/tbf ile gerçekleştir.
func SetImpairment(ns netns.NsHandle, ifName string, imp model.Impairment) error {
	return ErrImpairNotImplemented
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
