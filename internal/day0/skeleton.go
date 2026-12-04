package day0

import (
	"sync"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

// Day0 uygulama yöntemleri.
const (
	MethodFRR   = "frr"   // router: frr.conf olarak vtysh ile
	MethodShell = "shell" // pc: /bin/sh betiği
)

// MethodFor yerleşik (konteyner) düğüm türünün yöntemini döner; vm için ok=false.
func MethodFor(kind model.NodeKind) (string, bool) {
	switch kind {
	case model.KindRouter:
		return MethodFRR, true
	case model.KindPC:
		return MethodShell, true
	}
	return "", false
}

const frrSkeleton = `! NetLab day-0 yapılandırması (FRR)
hostname {{.Hostname}}
!
{{- range .Interfaces}}
interface {{.Name}}
 description {{if .Peer}}{{.Peer}}{{else}}bagli degil{{end}}
{{- if and .IPv4 (ne .IPv4 "dhcp")}}
 ip address {{.IPv4}}
{{- end}}
exit
!
{{- end}}
! Örnek: OSPF (açmak için satır başındaki ! işaretlerini kaldırın)
!router ospf
! ospf router-id 1.1.1.1
! network 10.0.0.0/24 area 0
!exit
`

const shellSkeleton = `#!/bin/sh
# NetLab day-0 betiği ({{.Hostname}})
# Örnek: ek adres, rota veya dosya
{{- range .Interfaces}}
# {{.Name}}: {{if .IPv4}}{{.IPv4}}{{else}}adres yok{{end}}{{if .Peer}} -> {{.Peer}}{{end}}
{{- end}}
#ip route add 10.0.0.0/8 via 10.0.1.1
#echo "merhaba" > /tmp/day0.txt
`

type skelEntry struct{ method, text string }

var (
	skelMu  sync.RWMutex
	skelReg = map[string]skelEntry{}
)

// RegisterSkeleton şablon kimliği (vm) için iskelet kaydeder; aynı kimlik
// yeniden kaydedilirse öncekinin yerini alır.
func RegisterSkeleton(templateID, method, text string) {
	skelMu.Lock()
	defer skelMu.Unlock()
	skelReg[templateID] = skelEntry{method, text}
}

// Skeleton kind ("router", "pc", "vm") ve template için başlangıç iskeletini
// döner. template doluysa önce kayıt haritasına bakılır. Bulunamazsa ok=false.
func Skeleton(kind, template string) (method, text string, ok bool) {
	if template != "" {
		skelMu.RLock()
		e, found := skelReg[template]
		skelMu.RUnlock()
		if found {
			return e.method, e.text, true
		}
	}
	switch model.NodeKind(kind) {
	case model.KindRouter:
		return MethodFRR, frrSkeleton, true
	case model.KindPC:
		return MethodShell, shellSkeleton, true
	}
	return "", "", false
}
