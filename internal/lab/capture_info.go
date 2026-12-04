package lab

import (
	"errors"
	"fmt"
)

// LinkEndpoint için hatalar.
var (
	// ErrCaptureLabNotRunning lab çalışmıyor (ya da bilinmiyor).
	ErrCaptureLabNotRunning = errors.New("lab çalışmıyor")
	// ErrCaptureLinkNotFound lab'da böyle bir link yok.
	ErrCaptureLinkNotFound = errors.New("link bulunamadı")
)

// LinkEndpoint linkin bir ucunun (end: "a" | "b"; boş = "a") lab tarafındaki
// ağ ad alanı yolunu ve arayüz adını döner. Uç bir bridge'e (switch/internet)
// bağlıysa netns HostNetns, arayüz host'taki veth ucudur.
func (m *Manager) LinkEndpoint(labID, linkID, end string) (ns, ifname string, err error) {
	idx := 0
	switch end {
	case "", "a":
	case "b":
		idx = 1
	default:
		return "", "", fmt.Errorf("uç %q geçersiz (a ya da b olmalı)", end)
	}
	st, ok := m.State(labID)
	if !ok || st.Status != StatusRunning {
		return "", "", ErrCaptureLabNotRunning
	}
	ls, ok := st.Links[linkID]
	if !ok {
		return "", "", ErrCaptureLinkNotFound
	}
	ep := ls.Endpoints[idx]
	if ep.NetnsPath == "" || ep.Ifname == "" {
		return "", "", fmt.Errorf("link %s ucu %d kurulu değil", linkID, idx)
	}
	return ep.NetnsPath, ep.Ifname, nil
}
