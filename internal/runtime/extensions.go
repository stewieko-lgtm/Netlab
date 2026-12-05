package runtime

import (
	"context"
	"errors"
	"time"
)

// Bu dosya runtime'ların isteğe bağlı olarak uyguladığı ek arayüzleri içerir
// (kalıcı disk, snapshot, kaynak kullanımı, disk içe/dışa aktarma).

// ErrBusy işlem için cihazın durmuş olması gerektiği hâlde çalıştığında döner.
var ErrBusy = errors.New("işlem şu an yapılamaz: cihaz çalışıyor")

// Persister kalıcı veri tutan runtime'dır.
type Persister interface {
	// Release düğümü durdurur, ns/süreci bırakır, kalıcı veriyi korur.
	Release(ctx context.Context, h Handle) error
	// ResetNode düğümün kalıcı verisini siler; düğüm çalışıyorsa ErrBusy döner.
	ResetNode(ctx context.Context, labID, nodeID string) error
	// PurgeLab lab'ın tüm kalıcı verisini siler.
	PurgeLab(ctx context.Context, labID string) error
	// Persisted lab'ın kalıcı verisi olan düğümlerini listeler.
	Persisted(ctx context.Context, labID string) ([]PersistInfo, error)
}

// PersistInfo bir düğümün kalıcı verisinin özetidir.
type PersistInfo struct {
	NodeID, Runtime string
	SizeBytes       int64
	Snapshots       int
	UpdatedAt       time.Time
}

// Snapshotter disk/VM anlık görüntülerini yönetir.
type Snapshotter interface {
	Snapshots(ctx context.Context, lab, node string) ([]Snapshot, error)
	TakeSnapshot(ctx context.Context, lab, node, name string) error
	RevertSnapshot(ctx context.Context, lab, node, name string) error
	DeleteSnapshot(ctx context.Context, lab, node, name string) error
}

// Snapshot bir anlık görüntüdür.
type Snapshot struct {
	Name         string
	Created      time.Time
	VMState      bool
	VMStateBytes int64
}

// Usage bir düğümün kaynak kullanımıdır (CPUNanos birikimli CPU süresidir).
type Usage struct{ CPUNanos, RSSBytes uint64 }

// UsageProber düğüm kaynak kullanımını ölçer.
type UsageProber interface {
	Usage(ctx context.Context, h Handle) (Usage, error)
}

// DiskPorter düğüm diskini dışa/içe aktarır.
type DiskPorter interface {
	// ExportDisk disk dosyasının yolunu ve (varsa) backing imaj yolunu döner;
	// cleanup geçici dosyaları siler (nil olabilir).
	ExportDisk(ctx context.Context, lab, node string) (path, backing string, cleanup func(), err error)
	ImportDisk(ctx context.Context, lab, node, src, backingPath string) error
}

// ErrPlanUnsupported runtime DiskExportPlanner'ı desteklemediğinde döner;
// çağıran ExportDisk ile doğrudan dışa aktarmaya geri düşer.
var ErrPlanUnsupported = errors.New("runtime: dışa aktarma planı desteklenmiyor")

// DiskExportPlan bir düğüm diskinin dışa aktarılmadan önce çıkarılan özetidir.
type DiskExportPlan struct {
	// Backing overlay'in backing imajının yoludur; ISO kurulumunda boştur.
	Backing string
	// Source diskin oluşturulduğu imaj/ISO yoludur (bilinmiyorsa boş).
	Source string
	// MaxBytes bu düğümün dışa aktarımının geçici alanda tutacağı bayt üst sınırıdır.
	MaxBytes int64
	// HasVars UEFI VARS dosyasının da dışa aktarılacağını söyler.
	HasVars bool
}

// DiskExportPlanner isteğe bağlıdır: DiskPorter'ın dosya üretmeden dışa aktarma
// planını verir. Böylece diskler zip yazılırken tek tek dışa aktarılabilir.
type DiskExportPlanner interface {
	// PlanExport disk yoksa ErrNotFound, düğüm çalışabilirse ErrBusy döner.
	PlanExport(ctx context.Context, lab, node string) (DiskExportPlan, error)
	// ExportFreeBytes dışa aktarma geçici kökündeki boş bayttır (bilinmiyorsa -1).
	ExportFreeBytes() int64
}

// ConfigMediaSetter isteğe bağlıdır: oluşturulmuş (Create) bir VM düğümüne
// day-0 medyasını sonradan bağlar; medya doğrulanır ve kalıcı spec'e yazılır.
type ConfigMediaSetter interface {
	SetConfigMedia(ctx context.Context, h Handle, m *ConfigMedia) error
}

// WarningSource düğüm oluşturma/başlatma sırasında biriken uyarıları (ör. kalıcı
// konteyner spec değişikliği nedeniyle yeniden oluşturuldu) sunan runtime'dır.
type WarningSource interface {
	// TakeWarnings düğüm için biriken uyarıları döner ve temizler.
	TakeWarnings(labID, nodeID string) []string
}

// BootGate isteğe bağlıdır: StartPaused ile duraklatılmış başlatılan düğümün
// açılışını sürdürür. Duraklatılmış değilse nil döner (idempotent); düğüm
// çalışmıyorsa hata döner.
type BootGate interface {
	ResumeBoot(ctx context.Context, h Handle) error
}
