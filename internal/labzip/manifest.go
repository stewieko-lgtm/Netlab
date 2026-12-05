// Package labzip lab'ı (topoloji + isteğe bağlı VM diskleri) zip olarak dışa
// ve içe aktarır.
//
// Biçim:
//
//	manifest.json            Manifest (format "netlab-lab", version 1)
//	lab.json                 model.Topology (day0, impair, annotations dahil)
//	disks/<node>.qcow2       isteğe bağlı: düğümün diski (backing adı yalnızca dosya adı)
//	disks/<node>.vars.fd     isteğe bağlı: UEFI değişken deposu
//
// DiskPorter sözleşmesi (rt.DiskPorter): ExportDisk'in döndürdüğü yol
// "<ad>.qcow2" ise UEFI VARS dosyası varsa yanındaki "<ad>.vars.fd"dir.
// ImportDisk'e verilen src için de aynı kural geçerlidir.
package labzip

import (
	"errors"
	"strings"
	"time"
)

const (
	FormatName    = "netlab-lab"
	FormatVersion = 1

	manifestName = "manifest.json"
	labName      = "lab.json"
	disksPrefix  = "disks/"
	diskExt      = ".qcow2"
	varsExt      = ".vars.fd"
)

// Manifest zip'in içeriğini tanımlar.
type Manifest struct {
	Format        string      `json:"format"`
	Version       int         `json:"version"`
	ExportedAt    time.Time   `json:"exportedAt"`
	NetlabVersion string      `json:"netlabVersion"`
	Lab           ManifestLab `json:"lab"`
	Nodes         []NodeEntry `json:"nodes"`
	Warnings      []string    `json:"warnings,omitempty"`
}

// ManifestLab lab kimliği ve adıdır.
type ManifestLab struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// NodeEntry bir VM düğümünün imaj/disk bilgisidir.
type NodeEntry struct {
	NodeID      string  `json:"nodeId"`
	Kind        string  `json:"kind"`
	Template    string  `json:"template"`
	Image       string  `json:"image"` // imaj dosya adı
	ImageSHA256 string  `json:"imageSha256,omitempty"`
	ImageSize   int64   `json:"imageSize"`
	Disk        *string `json:"disk"`           // "disks/<node>.qcow2" ya da null
	Vars        *string `json:"vars,omitempty"` // "disks/<node>.vars.fd"
	ISO         bool    `json:"iso,omitempty"`  // ISO kurulumlu (backing'siz tam disk)
	Snapshots   bool    `json:"snapshots"`      // iç snapshot'lar taşındı mı (şimdilik hep false)
}

// DiskEntryName düğümün disk girişinin zip yoludur.
func DiskEntryName(node string) string { return disksPrefix + node + diskExt }

// VarsEntryName düğümün UEFI VARS girişinin zip yoludur.
func VarsEntryName(node string) string { return disksPrefix + node + varsExt }

// VarsSibling disk yoluna karşılık gelen VARS dosyasının yoludur.
func VarsSibling(diskPath string) string {
	return strings.TrimSuffix(diskPath, diskExt) + varsExt
}

// ErrBadArchive içe aktarılamayan (bozuk/güvensiz) zip için döner.
var ErrBadArchive = errors.New("geçersiz lab arşivi")

// ImageMeta dışa aktarırken düğümün imajı hakkında kütüphanedeki bilgidir.
type ImageMeta struct {
	File   string
	SHA256 string
	Size   int64
}

// ImageRef içe aktarırken yerel kütüphanede bulunan imajdır.
type ImageRef struct {
	ID     string
	Path   string
	Format string
}

// ImageIndex yerel imaj kütüphanesinde sha256 ya da ad+boyut ile imaj bulur.
type ImageIndex interface {
	Find(sha256, file string, size int64) (ImageRef, bool)
}

// Missing yerel kütüphanede bulunamayan imajdır.
type Missing struct {
	NodeID   string `json:"nodeId"`
	Template string `json:"template"`
	Image    string `json:"image"`
	Reason   string `json:"reason"`
}
