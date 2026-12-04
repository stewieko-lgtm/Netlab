package images

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var errBacking = errors.New("dış dosyaya bağlı (backing) imajlar desteklenmez")

// isISO 0x8001 ofsetindeki "CD001" imzasına bakar.
func isISO(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 5)
	if _, err := f.ReadAt(buf, 0x8001); err != nil {
		return false
	}
	return string(buf) == "CD001"
}

type qemuInfo struct {
	Format      string `json:"format"`
	BackingName string `json:"backing-filename"`
	FullBacking string `json:"full-backing-filename"`
	FormatSpec  struct {
		Data json.RawMessage `json:"data"`
	} `json:"format-specific"`
}

// probe dosyanın biçimini tespit eder; backing/harici veri dosyalarını reddeder.
func (l *Library) probe(path string) (string, error) {
	if isISO(path) {
		return "iso", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	out, err := exec.CommandContext(ctx, l.qemu(), "info", "--output=json", "-U", path).Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", errors.New("qemu-img info zaman aşımına uğradı")
		}
		return "", fmt.Errorf("qemu-img info başarısız: %v", err)
	}
	var info qemuInfo
	if err := json.Unmarshal(out, &info); err != nil {
		return "", fmt.Errorf("qemu-img çıktısı okunamadı: %v", err)
	}
	if info.BackingName != "" || info.FullBacking != "" {
		return "", errBacking
	}
	var data struct {
		DataFile string `json:"data-file"`
		Extents  []struct {
			Filename string `json:"filename"`
		} `json:"extents"`
	}
	if len(info.FormatSpec.Data) > 0 {
		_ = json.Unmarshal(info.FormatSpec.Data, &data) // dizi/farklı yapı olabilir
	}
	if data.DataFile != "" {
		return "", errBacking
	}
	if info.Format == "vmdk" {
		var names []string
		for _, e := range data.Extents {
			names = append(names, e.Filename)
		}
		if err := checkVMDKExtents(path, names); err != nil {
			return "", err
		}
	}
	switch info.Format {
	case "qcow2", "raw", "vmdk":
		return info.Format, nil
	}
	return "", fmt.Errorf("desteklenmeyen imaj biçimi: %q", info.Format)
}

// checkVMDKExtents extent yollarını vmdk'nin dizinine göre çözer; yalnızca
// vmdk'nin kendisine işaret edenleri kabul eder (başka dosya/mutlak yol reddedilir).
func checkVMDKExtents(vmdk string, extents []string) error {
	self, err := filepath.Abs(vmdk)
	if err != nil {
		return err
	}
	self = filepath.Clean(self)
	dir := filepath.Dir(self)
	for _, e := range extents {
		if e == "" {
			continue
		}
		// qemu-img, açılan yolu olduğu gibi bildirir: mutlak ve vmdk'nin kendisi ise sorun yok.
		if filepath.IsAbs(e) && filepath.Clean(e) == self {
			continue
		}
		if filepath.Clean(filepath.Join(dir, e)) != self {
			return errBacking
		}
	}
	return nil
}

func (l *Library) convertToQcow2(src, srcFormat, dst string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, l.qemu(), "convert", "-f", srcFormat, "-O", "qcow2", src, dst)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		os.Remove(dst)
		return fmt.Errorf("qcow2'ye çevirme başarısız: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// run arka planda imajı işler.
func (l *Library) run(id string) {
	defer l.wg.Done()
	var perr error
	var res Image
	func() {
		defer func() {
			if r := recover(); r != nil {
				perr = fmt.Errorf("beklenmeyen hata: %v", r)
			}
		}()
		res, perr = l.process(id)
	}()
	_, err := l.update(id, func(im *Image) {
		if perr != nil {
			im.Status = StatusError
			im.Error = perr.Error()
			return
		}
		im.File, im.Format, im.Size, im.SHA256 = res.File, res.Format, res.Size, res.SHA256
		im.Status = StatusReady
		im.Error = ""
	})
	if err != nil {
		l.logf("imaj durumu yazılamadı %s: %v", id, err)
	}
	if perr != nil {
		l.logf("imaj işleme hatası %s: %v", id, perr)
	}
}

// process SHA-256 (yüklenen dosyanın), biçim tespiti ve gerekirse dönüştürme yapar.
func (l *Library) process(id string) (Image, error) {
	img, ok := l.Get(id)
	if !ok {
		return Image{}, ErrNotFound
	}
	dir := l.imgDir(id)
	path := filepath.Join(dir, img.File)
	sum, err := fileSHA256(path)
	if err != nil {
		return Image{}, fmt.Errorf("SHA-256 hesaplanamadı: %v", err)
	}
	res := Image{File: img.File, SHA256: sum}
	ext := extOf(img.File)
	stem := strings.TrimSuffix(img.File, filepath.Ext(img.File))
	switch ext {
	case "ova":
		vmdk, err := extractVMDK(path, dir, l.maxImageBytes(img.Size))
		if err != nil {
			return Image{}, err
		}
		defer os.Remove(vmdk)
		vf, err := l.probe(vmdk)
		if err != nil {
			return Image{}, err
		}
		dst := filepath.Join(dir, stem+".qcow2")
		if err := l.convertToQcow2(vmdk, vf, dst); err != nil {
			return Image{}, err
		}
		os.Remove(path)
		res.File, res.Format = stem+".qcow2", "qcow2"
	default:
		format, err := l.probe(path)
		if err != nil {
			return Image{}, err
		}
		res.Format = format
		if format == "vmdk" {
			dst := filepath.Join(dir, stem+".qcow2")
			if filepath.Base(dst) == img.File {
				dst = filepath.Join(dir, stem+"-converted.qcow2")
			}
			if err := l.convertToQcow2(path, format, dst); err != nil {
				return Image{}, err
			}
			os.Remove(path)
			res.File, res.Format = filepath.Base(dst), "qcow2"
		}
	}
	st, err := os.Stat(filepath.Join(dir, res.File))
	if err != nil {
		return Image{}, err
	}
	res.Size = st.Size()
	return res, nil
}
