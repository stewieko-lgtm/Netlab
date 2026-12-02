// Package netplumb Linux ağ tesisatını (veth, bridge, NAT, dnsmasq) kurar.
package netplumb

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"sync"
)

// NamePrefix tüm netlab kaynaklarının ortak önekidir.
const NamePrefix = "nl"

// minPrefixLen Namer.Prefix() uzunluğudur ("nl" + 8 hex); Teardown alt sınırı.
const minPrefixLen = len(NamePrefix) + 8

// Linux arayüz adı üst sınırı (IFNAMSIZ-1).
const maxIfName = 15

// Kind kaynağın türünü belirtir; adın son ekinin ilk harfidir.
type Kind byte

const (
	KindBridge Kind = 'b' // lab içi bridge (switch, internet)
	KindVeth   Kind = 'v' // host tarafında kalan veth ucu
	KindTemp   Kind = 't' // geçici ad
)

// Resource bir üretilmiş adın anlamıdır.
type Resource struct {
	Kind Kind
	Key  string // ör. "sw1" veya "pc1/eth0"
}

// Namer bir lab için kısa, deterministik Linux arayüz adları üretir.
//
// Ad biçimi: "nl" + 8 hex (sha256(labID) ilk 4 bayt) + tür harfi + 4 hex
// (sha256(labID/tür/anahtar) ilk 2 bayt) = 15 karakter. Lab içi çakışma
// olursa tuz artırılarak yeni ad seçilir. DİKKAT: çakışma çözümü kayıt
// sırasına bağlıdır; tüm adlar deploy'da aynı sırayla istenmelidir. Bunu
// garanti etmek için önce RegisterAll ile anahtarları toplu (sıralı) kaydedin.
type Namer struct {
	labID  string
	prefix string

	mu     sync.Mutex
	byName map[string]Resource
	byKey  map[Resource]string
}

// NewNamer labID için bir Namer döner.
func NewNamer(labID string) *Namer {
	sum := sha256.Sum256([]byte(labID))
	return &Namer{
		labID:  labID,
		prefix: NamePrefix + hex.EncodeToString(sum[:4]),
		byName: map[string]Resource{},
		byKey:  map[Resource]string{},
	}
}

// Prefix labın tüm kaynaklarının ortak önekidir ("nl"+8 hex); Teardown için kullanılır.
func (n *Namer) Prefix() string { return n.prefix }

// Name tür+anahtar için adı döner; aynı çift için hep aynı adı verir.
func (n *Namer) Name(kind Kind, key string) string {
	r := Resource{kind, key}
	n.mu.Lock()
	defer n.mu.Unlock()
	if name, ok := n.byKey[r]; ok {
		return name
	}
	for salt := 0; ; salt++ {
		in := fmt.Sprintf("%s/%c/%s", n.labID, kind, key)
		if salt > 0 {
			in = fmt.Sprintf("%s/%d", in, salt)
		}
		sum := sha256.Sum256([]byte(in))
		name := fmt.Sprintf("%s%c%s", n.prefix, kind, hex.EncodeToString(sum[:2]))
		if len(name) > maxIfName {
			panic("netplumb: üretilen ad çok uzun: " + name)
		}
		if _, used := n.byName[name]; !used {
			n.byName[name] = r
			n.byKey[r] = name
			return name
		}
	}
}

// RegisterAll aynı türdeki anahtarları sıralayarak kaydeder; sonuç, çağıranın
// verdiği sıradan bağımsız olarak deterministiktir.
func (n *Namer) RegisterAll(kind Kind, keys []string) {
	sorted := append([]string(nil), keys...)
	sort.Strings(sorted)
	for _, k := range sorted {
		n.Name(kind, k)
	}
}

// Bridge düğümün (switch/internet) bridge adıdır.
func (n *Namer) Bridge(nodeID string) string { return n.Name(KindBridge, nodeID) }

// Veth düğüm arayüzünün host tarafındaki veth adıdır.
func (n *Namer) Veth(nodeID, iface string) string { return n.Name(KindVeth, nodeID+"/"+iface) }

// Temp geçici bir ad üretir (taşıma öncesi host'ta çakışmayı önler).
func (n *Namer) Temp(key string) string { return n.Name(KindTemp, key) }

// Resolve adın anlamını döner.
func (n *Namer) Resolve(name string) (Resource, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	r, ok := n.byName[name]
	return r, ok
}

// Names ad -> anlam eşlemesinin kopyasını döner.
func (n *Namer) Names() map[string]Resource {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make(map[string]Resource, len(n.byName))
	for k, v := range n.byName {
		out[k] = v
	}
	return out
}
