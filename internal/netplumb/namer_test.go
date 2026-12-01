package netplumb

import (
	"fmt"
	"strings"
	"testing"
)

func TestNamerLengthPrefix(t *testing.T) {
	n := NewNamer("lab-uzun-ad-123")
	for _, name := range []string{n.Bridge("switch-uzun-12"), n.Veth("pc-uzun-adli-12", "eth0"), n.Temp("x")} {
		if len(name) > 15 {
			t.Errorf("%q 15 karakterden uzun", name)
		}
		if !strings.HasPrefix(name, NamePrefix) || !strings.HasPrefix(name, n.Prefix()) {
			t.Errorf("%q önek taşımıyor", name)
		}
	}
}

func TestNamerDeterministic(t *testing.T) {
	a, b := NewNamer("lab1"), NewNamer("lab1")
	if a.Veth("pc1", "eth0") != b.Veth("pc1", "eth0") || a.Bridge("sw1") != b.Bridge("sw1") {
		t.Fatal("adlar deterministik değil")
	}
	if a.Veth("pc1", "eth0") != a.Veth("pc1", "eth0") {
		t.Fatal("aynı anahtar farklı ad verdi")
	}
	if NewNamer("lab1").Prefix() == NewNamer("lab2").Prefix() {
		t.Fatal("farklı labların öneki aynı")
	}
}

func TestNamerNoCollision(t *testing.T) {
	n := NewNamer("lab1")
	seen := map[string]string{}
	// 16 bitlik ek nedeniyle çok sayıda kaynakta çakışma beklenir; tuzla çözülmeli.
	for i := 0; i < 5000; i++ {
		key := fmt.Sprintf("node%d/eth%d", i, i%8)
		name := n.Veth(strings.Split(key, "/")[0], strings.Split(key, "/")[1])
		if prev, dup := seen[name]; dup {
			t.Fatalf("çakışma: %q hem %q hem %q", name, prev, key)
		}
		seen[name] = key
		if len(name) > 15 {
			t.Fatalf("%q çok uzun", name)
		}
	}
	for name := range seen {
		if r, ok := n.Resolve(name); !ok || r.Kind != KindVeth {
			t.Fatalf("Resolve(%q) = %v, %v", name, r, ok)
		}
	}
	if len(n.Names()) != 5000 {
		t.Fatalf("Names uzunluğu %d", len(n.Names()))
	}
}

func TestRegisterAllOrderIndependent(t *testing.T) {
	keys := make([]string, 3000)
	for i := range keys {
		keys[i] = fmt.Sprintf("n%d/eth0", i)
	}
	rev := make([]string, len(keys))
	for i, k := range keys {
		rev[len(keys)-1-i] = k
	}
	a, b := NewNamer("lab1"), NewNamer("lab1")
	a.RegisterAll(KindVeth, keys)
	b.RegisterAll(KindVeth, rev)
	for _, k := range keys {
		if a.Name(KindVeth, k) != b.Name(KindVeth, k) {
			t.Fatalf("%q sıraya bağlı", k)
		}
	}
}
