package qemurt

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// unix soket yolları sun_path (108 bayt, NUL dahil) ile sınırlıdır. Düğüm dizini
// yeterince kısaysa soketler orada kalır; uzunsa (uzun DataDir) kısa, düğüme özgü
// bir dizin kullanılır: <sockBase>/<12 hex(sha256(düğüm dizini))>/. Seçim
// deterministiktir; süreç yeniden başlayınca aynı yol bulunur.
const (
	maxSockPath  = 104 // sun_path 108; pay bırakılır
	longestSock  = len("/serial.sock")
	sockHashHexN = 12
)

var (
	sockBase     string // testlerde ayarlanabilir; boşsa ilk kullanımda seçilir
	sockBaseOnce sync.Once
)

// pickSockBase kısa soket kökünü seçer: /run/netlab/q, olmazsa os.TempDir()/netlab-q-<uid>.
// Dizin 0700'dür ve sahibi bu kullanıcı olmalıdır (başkasının önceden açtığı dizin kabul edilmez).
func pickSockBase() string {
	cands := []string{"/run/netlab/q", filepath.Join(os.TempDir(), fmt.Sprintf("netlab-q-%d", os.Getuid()))}
	for _, c := range cands {
		if err := os.MkdirAll(c, 0o700); err != nil {
			continue
		}
		st, err := os.Lstat(c)
		if err != nil || !st.IsDir() {
			continue
		}
		if sys, ok := st.Sys().(*syscall.Stat_t); !ok || int(sys.Uid) != os.Getuid() || st.Mode().Perm()&0o077 != 0 {
			continue
		}
		return c
	}
	return cands[len(cands)-1]
}

func getSockBase() string {
	sockBaseOnce.Do(func() {
		if sockBase == "" {
			sockBase = pickSockBase()
		}
	})
	return sockBase
}

// sockDirFor düğüm dizini için soket dizinini döner (dizini oluşturmaz).
func sockDirFor(dir string) string {
	if len(dir)+longestSock <= maxSockPath {
		return dir
	}
	sum := sha256.Sum256([]byte(dir))
	return filepath.Join(getSockBase(), hex.EncodeToString(sum[:])[:sockHashHexN])
}

// ensureSockDir soket dizinini (düğüm dizininden farklıysa) 0700 olarak oluşturur
// ve yol uzunluğunu doğrular.
func ensureSockDir(p Paths) error {
	if sd := p.sockDir(); sd != p.Dir {
		if err := os.MkdirAll(sd, 0o700); err != nil {
			return fmt.Errorf("qemurt: soket dizini oluşturulamadı: %w", err)
		}
	}
	if n := len(p.SerialSock()); n > maxSockPath+3 {
		return fmt.Errorf("qemurt: soket yolu çok uzun (%d bayt > 107): %s; TMPDIR/DataDir yolunu kısaltın", n, p.SerialSock())
	}
	return nil
}

// removeSockDir düğüm dizininden ayrı bir soket dizini varsa siler.
func removeSockDir(dir string) {
	if sd := sockDirFor(dir); sd != dir {
		_ = os.RemoveAll(sd)
	}
}
