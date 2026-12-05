package lab

import (
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// LockIdle lab kurulu/kuruluyor değilse işlem kilidini alır (dışa aktarma sırasında
// Deploy'u engeller); meşgulse rt.ErrBusy döner. Dönen fonksiyon kilidi bırakır.
func (m *Manager) LockIdle(labID string) (func(), error) { return m.idle(labID) }

// DiskPorter runtime düğüm diski dışa/içe aktarmayı destekliyorsa onu döner.
func (m *Manager) DiskPorter() (rt.DiskPorter, bool) {
	p, ok := m.rt.(rt.DiskPorter)
	return p, ok
}
