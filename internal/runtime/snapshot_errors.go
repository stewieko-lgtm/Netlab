package runtime

import "errors"

var (
	// ErrSnapshotRule anlık görüntü işlemi kurallara aykırıysa döner (ad zaten var,
	// disk-only snapshot'a çalışan VM'de dönülemez, UEFI VM'de canlı snapshot vb.); API 409.
	ErrSnapshotRule = errors.New("snapshot: işlem kurallara aykırı")
	// ErrInvalidSnapshotName snapshot adı `^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$` desenine uymuyorsa döner; API 400.
	ErrInvalidSnapshotName = errors.New("snapshot: geçersiz ad (harf/rakamla başlamalı; harf, rakam, '.', '_', '-'; en çok 32 karakter)")
)
