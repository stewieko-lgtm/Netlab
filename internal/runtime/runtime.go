// Package runtime düğümlerin (konteyner, netns...) yaşam döngüsünü soyutlar.
//
// Gerçekleştirimler: docker (gerçek), netnsrt (Docker'sız geliştirme/test),
// fake (birim test). switch ve internet düğümleri runtime ile değil netplumb
// bridge'iyle gerçekleşir; orkestrasyon bunları runtime'a göndermez ve
// Create bu türler için ErrUnsupportedKind döner.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

var (
	// ErrNotFound düğüm/konteyner bulunamadığında döner (Remove hariç: idempotent).
	ErrNotFound = errors.New("runtime: düğüm bulunamadı")
	// ErrUnsupportedKind tür runtime ile gerçekleştirilemiyorsa döner (switch, internet).
	// ErrImageNotFound düğüm imajı yerelde yoksa döner (docker).
	ErrImageNotFound   = errors.New("runtime: imaj bulunamadı")
	ErrUnsupportedKind = errors.New("runtime: bu tür runtime ile oluşturulamaz")
)

// NodeSpec bir düğümün oluşturulma isteğidir.
type NodeSpec struct {
	LabID, NodeID string
	Kind          model.NodeKind
	Image         string // boşsa runtime türe göre varsayılanı seçer (yalnızca docker)
	Hostname      string // boşsa NodeID; netnsrt yok sayar (UTS ns yok)
	Env           map[string]string
}

// Handle bir runtime düğümüne referanstır. ID runtime'a özgüdür
// (konteyner ID'si, netns adı...). Değer olarak kopyalanabilir.
type Handle struct {
	LabID, NodeID, ID string
}

// PTY etkileşimli bir oturumdur: Read çıktıyı, Write girdiyi verir.
// Close oturumu sonlandırır (süreci öldürür, kaynakları bırakır).
type PTY interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
}

// Runtime düğüm yaşam döngüsü arayüzüdür. Tüm gerçekleştirimler eşzamanlılık güvenlidir.
type Runtime interface {
	Name() string
	// Create düğümü oluşturur ama BAŞLATMAZ; ardından Start çağrılmalıdır.
	// Ağ arayüzü olmayan (yalnızca lo) bir düğüm hazırlanır; arayüzleri netplumb ekler.
	Create(ctx context.Context, spec NodeSpec) (Handle, error)
	// Start düğümü başlatır; zaten çalışıyorsa hata değildir.
	Start(ctx context.Context, h Handle) error
	// Stop düğümü durdurur; zaten durmuşsa hata değildir.
	Stop(ctx context.Context, h Handle) error
	// Remove düğümü kaldırır (çalışıyorsa zorla); olmayan düğüm için nil döner (idempotent).
	Remove(ctx context.Context, h Handle) error
	// NetnsPath netplumb'un netns.GetFromPath ile açacağı yolu döner
	// (/proc/<pid>/ns/net veya /run/netns/<ad>). Düğüm çalışır durumda olmalıdır.
	NetnsPath(ctx context.Context, h Handle) (string, error)
	// Exec komutu düğümde çalıştırır. Komutun sıfırdan farklı çıkışı hata değildir
	// (exit kodunda döner); err yalnızca altyapı hatalarını bildirir.
	Exec(ctx context.Context, h Handle, cmd []string) (stdout, stderr []byte, exit int, err error)
	// AttachPTY düğümde cmd'yi (boşsa /bin/sh) PTY ile başlatır.
	AttachPTY(ctx context.Context, h Handle, cmd []string) (PTY, error)
	// List bu runtime'ın labID'ye ait düğümlerini döner (artık temizliği için).
	List(ctx context.Context, labID string) ([]Handle, error)
	// ListAll bu runtime'ın netlab tarafından yönetilen TÜM düğümlerini (hangi
	// lab'a ait olursa olsun) döner; süreç yeniden başlayınca Cleanup için.
	// Handle.LabID bilinmiyorsa (netnsrt: yalnızca ad kalır) boş olabilir.
	ListAll(ctx context.Context) ([]Handle, error)
}

var (
	safeRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$`)
	envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// ValidateSpec ortak doğrulamadır: güvenli ad karakterleri, geçerli Env
// anahtarları ve runtime ile gerçekleştirilebilir tür (pc, router).
func ValidateSpec(s NodeSpec) error {
	for k := range s.Env {
		if !envKeyRe.MatchString(k) {
			return fmt.Errorf("runtime: ortam değişkeni adı %q geçersiz", k)
		}
	}
	if !safeRe.MatchString(s.LabID) {
		return fmt.Errorf("runtime: labID %q geçersiz", s.LabID)
	}
	if !safeRe.MatchString(s.NodeID) {
		return fmt.Errorf("runtime: nodeID %q geçersiz", s.NodeID)
	}
	switch s.Kind {
	case model.KindPC, model.KindRouter:
		return nil
	case model.KindSwitch, model.KindInternet:
		return fmt.Errorf("%w: %s", ErrUnsupportedKind, s.Kind)
	}
	return fmt.Errorf("runtime: bilinmeyen tür %q", s.Kind)
}
