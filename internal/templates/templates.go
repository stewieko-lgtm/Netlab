// Package templates gömülü VM şablon kataloğunu sağlar. NetLab imaj dağıtmaz;
// yalnızca kullanıcının sağladığı imajlar için çalıştırma parametrelerini tutar.
package templates

import (
	"fmt"
	"regexp"
	"sort"

	"github.com/stewieko-lgtm/netlab/internal/day0"
)

// Template bir VM türünün çalıştırma tanımıdır.
type Template struct {
	ID, Vendor, Model, Label, Icon    string
	Accept                            []string
	Match                             *regexp.Regexp
	CPUs, RAMMB                       int
	MinRAMMB                          int // önerilen en az RAM (MB; 0 = yok); altında yalnızca uyarı verilir
	DiskGB                            int
	Machine, CPU, DiskBus, NICModel   string
	NICs                              int
	MgmtNIC                           bool
	ReservedNICs                      int    // mgmt'ten sonra, veri NIC'lerinden önce gelen kullanılmayan (bağlantısız) NIC sayısı
	Firmware                          string // "" (BIOS) ya da "uefi" (OVMF)
	IfNames                           []string
	IfLabels                          []string
	MgmtLabel                         string
	SMBIOS, ExtraArgs                 []string
	Console                           string
	Consoles                          []string
	InstallFromISO                    bool
	WebPort                           int
	ReadyRegex                        string
	RequiresKVM                       bool
	LoginNote, BootNote, DownloadNote string
	// Day0 day-0 medya yöntemidir (day0.MediaMethod; boş = desteklenmiyor).
	// Day0Skeleton başlangıç metnidir (text/template, day0.RenderData alanları).
	Day0, Day0Skeleton string
}

// Cat şablon kataloğudur.
type Cat struct {
	list []Template
	byID map[string]int
}

var defaultCat = newCat(builtin())

func init() {
	// day0 iskelet kaydı (GET /api/day0/skeleton?kind=vm&template=...).
	for _, t := range defaultCat.list {
		if t.Day0 != "" {
			day0.RegisterSkeleton(t.ID, t.Day0, t.Day0Skeleton)
		}
	}
}

// Catalog gömülü kataloğu döndürür.
func Catalog() *Cat { return defaultCat }

func newCat(l []Template) *Cat {
	sort.SliceStable(l, func(i, j int) bool {
		if l[i].Vendor != l[j].Vendor {
			return l[i].Vendor < l[j].Vendor
		}
		return l[i].Label < l[j].Label
	})
	c := &Cat{list: l, byID: map[string]int{}}
	for i, t := range l {
		c.byID[t.ID] = i
	}
	return c
}

// All tüm şablonların (vendor, label sıralı) kopyasını döndürür.
func (c *Cat) All() []Template {
	out := make([]Template, len(c.list))
	for i, t := range c.list {
		t.Accept = append([]string(nil), t.Accept...)
		t.IfNames = append([]string(nil), t.IfNames...)
		t.IfLabels = append([]string(nil), t.IfLabels...)
		t.SMBIOS = append([]string(nil), t.SMBIOS...)
		t.ExtraArgs = append([]string(nil), t.ExtraArgs...)
		t.Consoles = append([]string(nil), t.Consoles...)
		out[i] = t
	}
	return out
}

// Get ID ile şablon bulur.
func (c *Cat) Get(id string) (Template, bool) {
	i, ok := c.byID[id]
	if !ok {
		return Template{}, false
	}
	return c.list[i], true
}

// Suggest dosya adına uyan şablon ID'lerini döndürür; en spesifik
// (en uzun eşleşme) önce, eşitlikte katalog sırası.
func (c *Cat) Suggest(filename string) []string {
	type hit struct {
		id string
		n  int
	}
	var hits []hit
	for _, t := range c.list {
		if t.Match == nil {
			continue
		}
		if loc := t.Match.FindStringIndex(filename); loc != nil {
			hits = append(hits, hit{t.ID, loc[1] - loc[0]})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].n > hits[j].n })
	out := []string{}
	for _, h := range hits {
		out = append(out, h.id)
	}
	return out
}

// junosIfaces ge-0-0-0.. model adları ve ge-0/0/0.. etiketleri üretir.
func junosIfaces(n int) (names, labels []string) {
	for i := 0; i < n; i++ {
		names = append(names, fmt.Sprintf("ge-0-0-%d", i))
		labels = append(labels, fmt.Sprintf("ge-0/0/%d", i))
	}
	return
}

// ciscoGi prefix0/0.. biçimli arayüzler üretir (ör. "GigabitEthernet", "gi", 0, n).
func ciscoGi(label, name string, n int) (names, labels []string) {
	for i := 0; i < n; i++ {
		names = append(names, fmt.Sprintf("%s0-%d", name, i))
		labels = append(labels, fmt.Sprintf("%s0/%d", label, i))
	}
	return
}

// seqIfaces prefix+start..prefix+(start+n-1) üretir; ad ve etiket aynıdır
// (labelPrefix farklıysa etiket ondan türetilir).
func seqIfaces(namePrefix, labelPrefix string, start, n int) (names, labels []string) {
	for i := start; i < start+n; i++ {
		names = append(names, fmt.Sprintf("%s%d", namePrefix, i))
		labels = append(labels, fmt.Sprintf("%s%d", labelPrefix, i))
	}
	return
}

// numIfaces nameFmt/labelFmt (her biri tek %d içerir) ile start..start+n-1 üretir
// (ör. "eth1-%d", "Ethernet1/%d").
func numIfaces(nameFmt, labelFmt string, start, n int) (names, labels []string) {
	for i := start; i < start+n; i++ {
		names = append(names, fmt.Sprintf(nameFmt, i))
		labels = append(labels, fmt.Sprintf(labelFmt, i))
	}
	return
}
