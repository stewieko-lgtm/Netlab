package labzip

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Geçici girdi önekleri (dışa aktarma: qemurt "export-", içe aktarma: API
// "labzip-upload-" ve Open/ImportDisks "labzip-import-").
var (
	ExportTmpPrefixes = []string{"export-"}
	ImportTmpPrefixes = []string{"labzip-upload-", "labzip-import-"}
)

// SweepStale dir altındaki, adı prefixes'ten biriyle başlayan ve son değişikliği
// maxAge'den eski girdileri (dosya ya da dizin) siler; silinen sayısını döner.
// Yetim kalmış (çöken süreçten) geçici dosyalar içindir. dir yoksa sessizce 0 döner.
func SweepStale(dir string, prefixes []string, maxAge time.Duration, now time.Time) int {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range ents {
		match := false
		for _, p := range prefixes {
			if strings.HasPrefix(e.Name(), p) {
				match = true
				break
			}
		}
		if !match {
			continue
		}
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) < maxAge {
			continue
		}
		if os.RemoveAll(filepath.Join(dir, e.Name())) == nil {
			n++
		}
	}
	return n
}
