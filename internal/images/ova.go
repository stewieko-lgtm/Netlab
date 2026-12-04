package images

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// extractVMDK OVA (tar) içindeki ilk *.vmdk girdisini destDir'e çıkarır.
// Yol geçişine karşı yalnızca taban ad kullanılır. Çıkarılan dosyanın yolunu döndürür.
func extractVMDK(ovaPath, destDir string, maxBytes int64) (string, error) {
	f, err := os.Open(ovaPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return "", errors.New("OVA içinde vmdk diski bulunamadı")
		}
		if err != nil {
			return "", errors.New("OVA arşivi okunamadı: " + err.Error())
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		base := path.Base(strings.ReplaceAll(hdr.Name, "\\", "/"))
		if !strings.EqualFold(path.Ext(base), ".vmdk") {
			continue
		}
		safe, err := cleanBase(base)
		if err != nil {
			continue
		}
		out := filepath.Join(destDir, "ova-"+safe)
		w, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			return "", err
		}
		var n int64
		n, err = io.Copy(w, io.LimitReader(tr, maxBytes+1))
		if err == nil && n > maxBytes {
			err = fmt.Errorf("vmdk %d baytı aşıyor (sınır)", maxBytes)
		}
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(out)
			return "", errors.New("OVA içinden vmdk çıkarılamadı: " + err.Error())
		}
		return out, nil
	}
}
