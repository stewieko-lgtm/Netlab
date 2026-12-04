// Package model topoloji tiplerini ve doğrulamasını içerir.
package model

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"time"
)

// NodeKind düğüm türüdür.
type NodeKind string

const (
	KindPC       NodeKind = "pc"
	KindRouter   NodeKind = "router"
	KindSwitch   NodeKind = "switch"
	KindInternet NodeKind = "internet"
	KindVM       NodeKind = "vm"
)

// Interface bir düğümün ağ arayüzüdür. IPv4 boş, "dhcp" veya CIDR olabilir.
type Interface struct {
	Name string `json:"name"`
	IPv4 string `json:"ipv4,omitempty"`
}

// Node topolojideki bir cihazdır.
type Node struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Kind       NodeKind          `json:"kind"`
	Image      string            `json:"image,omitempty"`    // vm'de imaj kimliği; boş = en yeni imaj
	Template   string            `json:"template,omitempty"` // yalnızca vm: şablon kimliği
	X          float64           `json:"x"`
	Y          float64           `json:"y"`
	Interfaces []Interface       `json:"interfaces"`
	Config     map[string]string `json:"config,omitempty"`
}

// Endpoint bir link ucudur.
type Endpoint struct {
	NodeID    string `json:"nodeId"`
	Interface string `json:"interface"`
}

// Link iki uç arasındaki kablodur.
type Link struct {
	ID string   `json:"id"`
	A  Endpoint `json:"a"`
	B  Endpoint `json:"b"`
}

// Topology bir laboratuvar topolojisidir.
type Topology struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Version   int       `json:"version"`
	Nodes     []Node    `json:"nodes"`
	Links     []Link    `json:"links"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Normalize nil dilimleri boş dilime çevirir; JSON'da null yerine [] çıkar.
func (t *Topology) Normalize() {
	if t.Nodes == nil {
		t.Nodes = []Node{}
	}
	if t.Links == nil {
		t.Links = []Link{}
	}
	for i := range t.Nodes {
		if t.Nodes[i].Interfaces == nil {
			t.Nodes[i].Interfaces = []Interface{}
		}
	}
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,14}$`)

var templateRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// ValidTemplateID VM şablon kimliği kuralına uyup uymadığını söyler (1-32 karakter).
func ValidTemplateID(s string) bool { return templateRe.MatchString(s) }

// ValidID kimlik/ad kuralına (Linux arayüz adı sınırı) uyup uymadığını söyler.
func ValidID(s string) bool { return idRe.MatchString(s) }

// DefaultInterfaces tür için varsayılan arayüzleri üretir.
func DefaultInterfaces(kind NodeKind) []Interface {
	var prefix string
	var from, n int
	switch kind {
	case KindPC:
		prefix, from, n = "eth", 0, 4
	case KindRouter:
		prefix, from, n = "eth", 0, 8
	case KindSwitch:
		prefix, from, n = "p", 1, 16
	case KindInternet:
		return []Interface{{Name: "nat0"}}
	case KindVM:
		return nil // arayüzler şablondan gelir
	default:
		return nil
	}
	ifs := make([]Interface, n)
	for i := range ifs {
		ifs[i] = Interface{Name: fmt.Sprintf("%s%d", prefix, from+i)}
	}
	return ifs
}

func validKind(k NodeKind) bool {
	switch k {
	case KindPC, KindRouter, KindSwitch, KindInternet, KindVM:
		return true
	}
	return false
}

// Validate topolojiyi doğrular; bulunan tüm hataları birleştirip döner.
func (t *Topology) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	if !ValidID(t.ID) {
		add("topoloji kimliği %q geçersiz: küçük harf, rakam ve '-' içeren 1-15 karakter olmalı", t.ID)
	}

	nodes := map[string]*Node{}
	names := map[string]string{}
	ifaces := map[string]map[string]bool{}
	for i := range t.Nodes {
		n := &t.Nodes[i]
		if !ValidID(n.ID) {
			add("düğüm kimliği %q geçersiz: küçük harf, rakam ve '-' içeren 1-15 karakter olmalı", n.ID)
		}
		if _, dup := nodes[n.ID]; dup {
			add("düğüm kimliği %q birden fazla düğümde kullanılıyor", n.ID)
		} else {
			nodes[n.ID] = n
		}
		if !ValidID(n.Name) {
			add("düğüm %q: ad %q geçersiz: küçük harf, rakam ve '-' içeren 1-15 karakter olmalı", n.ID, n.Name)
		}
		if other, dup := names[n.Name]; dup {
			add("düğüm %q: ad %q zaten %q düğümünde kullanılıyor", n.ID, n.Name, other)
		} else {
			names[n.Name] = n.ID
		}
		if !validKind(n.Kind) {
			add("düğüm %q: bilinmeyen tür %q", n.ID, n.Kind)
		}
		if n.Kind == KindVM {
			if n.Template == "" {
				add("düğüm %q (vm): şablon boş olamaz", n.ID)
			} else if !ValidTemplateID(n.Template) {
				add("düğüm %q (vm): şablon kimliği %q geçersiz: küçük harf, rakam ve '-' içeren 1-32 karakter olmalı", n.ID, n.Template)
			}
		}
		set := map[string]bool{}
		for _, ifc := range n.Interfaces {
			if !ValidID(ifc.Name) {
				add("düğüm %q: arayüz adı %q geçersiz", n.ID, ifc.Name)
			}
			if set[ifc.Name] {
				add("düğüm %q: arayüz %q birden fazla tanımlı", n.ID, ifc.Name)
			}
			set[ifc.Name] = true
			if ifc.IPv4 != "" && (n.Kind == KindSwitch || n.Kind == KindInternet || n.Kind == KindVM) {
				add("düğüm %q (%s): arayüz %q üzerinde IPv4 tanımlanamaz", n.ID, n.Kind, ifc.Name)
			} else if ifc.IPv4 != "" && ifc.IPv4 != "dhcp" {
				if _, err := netip.ParsePrefix(ifc.IPv4); err != nil || !netip.MustParsePrefix(ifc.IPv4).Addr().Is4() {
					add("düğüm %q, arayüz %q: IPv4 değeri %q geçersiz (boş, \"dhcp\" veya CIDR olmalı)", n.ID, ifc.Name, ifc.IPv4)
				}
			}
		}
		ifaces[n.ID] = set
	}

	linkIDs := map[string]bool{}
	used := map[Endpoint]string{}
	inetLinks := map[string]int{}
	for _, l := range t.Links {
		if !ValidID(l.ID) {
			add("link kimliği %q geçersiz: küçük harf, rakam ve '-' içeren 1-15 karakter olmalı", l.ID)
		}
		if linkIDs[l.ID] {
			add("link kimliği %q birden fazla linkte kullanılıyor", l.ID)
		}
		linkIDs[l.ID] = true

		// Not: aynı düğümün iki farklı arayüzü arasındaki link (loopback kablo)
		// bilinçli olarak serbesttir; yalnızca aynı uç kendisine bağlanamaz.
		if l.A == l.B {
			add("link %q: bir uç kendisine bağlanamaz (%s/%s)", l.ID, l.A.NodeID, l.A.Interface)
		}
		for _, ep := range []Endpoint{l.A, l.B} {
			n, ok := nodes[ep.NodeID]
			if !ok {
				add("link %q: düğüm %q bulunamadı", l.ID, ep.NodeID)
				continue
			}
			if !ifaces[ep.NodeID][ep.Interface] {
				add("link %q: düğüm %q üzerinde %q arayüzü yok", l.ID, ep.NodeID, ep.Interface)
				continue
			}
			if prev, dup := used[ep]; dup {
				if prev == l.ID && l.A == l.B {
					continue // kendi kendine bağlanma zaten bildirildi
				}
				add("link %q: düğüm %q arayüz %q zaten %q linkinde kullanılıyor", l.ID, ep.NodeID, ep.Interface, prev)
			} else {
				used[ep] = l.ID
			}
			if n.Kind == KindInternet {
				inetLinks[n.ID]++
			}
		}
	}
	for _, n := range t.Nodes {
		if c := inetLinks[n.ID]; c > 1 && n.Kind == KindInternet {
			add("internet düğümü %q en fazla 1 linke bağlanabilir, %d link var", n.ID, c)
			inetLinks[n.ID] = 0
		}
	}

	return errors.Join(errs...)
}
