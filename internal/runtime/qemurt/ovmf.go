package qemurt

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// ovmfDirs OVMF dosyalarının aranacağı dizinlerdir (Ubuntu 24.04 ovmf paketi).
var ovmfDirs = []string{"/usr/share/OVMF", "/usr/share/ovmf", "/usr/share/edk2/ovmf"}

// ovmfPairs (CODE, VARS) dosya adı çiftleridir; 4M çifti önceliklidir.
var ovmfPairs = [][2]string{{"OVMF_CODE_4M.fd", "OVMF_VARS_4M.fd"}, {"OVMF_CODE.fd", "OVMF_VARS.fd"}}

func findOVMF() (code, vars string, err error) { return findOVMFIn(ovmfDirs) }

// findOVMFIn dizinlerde ilk bulunan OVMF CODE/VARS çiftini döndürür.
func findOVMFIn(dirs []string) (code, vars string, err error) {
	for _, d := range dirs {
		for _, pr := range ovmfPairs {
			c, v := filepath.Join(d, pr[0]), filepath.Join(d, pr[1])
			if fileExists(c) && fileExists(v) {
				return c, v, nil
			}
		}
	}
	return "", "", errors.New("qemurt: UEFI firmware (OVMF) bulunamadı; `sudo apt install ovmf` ile kurun " +
		"(aranan: /usr/share/OVMF/OVMF_CODE_4M.fd + OVMF_VARS_4M.fd ya da OVMF_CODE.fd + OVMF_VARS.fd)")
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return fmt.Errorf("%s: %w", dst, err)
	}
	return out.Close()
}
