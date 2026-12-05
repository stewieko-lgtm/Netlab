package lab

import (
	"time"

	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

// Status lab ve düğüm durumudur.
type Status string

const (
	StatusPending   Status = "pending" // yalnızca düğüm: henüz başlamadı
	StatusDeploying Status = "deploying"
	StatusRunning   Status = "running"
	StatusBooting   Status = "booting" // yalnızca vm düğümü: başlatıldı, henüz hazır değil
	StatusQueued    Status = "queued"  // yalnızca vm düğümü: açılış sırasında bekliyor (qemu duraklatılmış)
	StatusError     Status = "error"
	StatusStopped   Status = "stopped"
)

// HostNetns host (netlab sürecinin) ağ ad alanının yoludur; bridge ucu olan
// yakalama noktalarında Netns olarak kullanılır.
const HostNetns = "/proc/self/ns/net"

// LabState bir lab'ın anlık durumudur (kopya; çağıran serbestçe okuyabilir).
type LabState struct {
	ID        string               `json:"id"`
	Status    Status               `json:"status"`
	Error     string               `json:"error,omitempty"`
	Nodes     map[string]NodeState `json:"nodes"`
	Links     map[string]LinkState `json:"links"`
	Warnings  []string             `json:"warnings"`
	StartedAt time.Time            `json:"startedAt,omitempty"`
	// Mgmt vm düğümleri için kurulan yönetim ağıdır (yoksa nil).
	Mgmt *MgmtState `json:"mgmt,omitempty"`
}

// MgmtState lab'ın VM yönetim ağıdır.
type MgmtState struct {
	Subnet  string            `json:"subnet"`  // ör. 10.250.3.0/24
	Gateway string            `json:"gateway"` // host tarafı (.1)
	Hosts   map[string]string `json:"hosts"`   // düğüm kimliği -> IP
}

// NodeState bir düğümün durumudur.
type NodeState struct {
	Kind      model.NodeKind `json:"kind"`
	Status    Status         `json:"status"`
	Handle    rt.Handle      `json:"handle"`              // yalnızca pc/router
	NetnsPath string         `json:"netnsPath,omitempty"` // yalnızca pc/router
	Bridge    string         `json:"bridge,omitempty"`    // yalnızca switch/internet
	Error     string         `json:"error,omitempty"`
	Warning   string         `json:"warning,omitempty"`  // ör. vm hazır olma zaman aşımı
	QueuePos  int            `json:"queuePos,omitempty"` // queued durumunda açılış sırası (1 = sıradaki)
}

// LinkEndpoint bir link ucunun gerçek konumudur.
type LinkEndpoint struct {
	NodeID    string `json:"nodeId"`
	Interface string `json:"interface"` // modeldeki arayüz adı
	// NetnsPath ucun bulunduğu ad alanı; switch/internet (bridge) ucu için HostNetns.
	NetnsPath string `json:"netnsPath"`
	// Ifname Linux'ta görünen gerçek ad: cihaz ucunda Interface ile aynı,
	// bridge ucunda host'taki veth ucunun adı.
	Ifname string `json:"ifname"`
}

// Capture paket yakalama noktasıdır (trace: setns(Netns) + AF_PACKET(Ifname)).
type Capture struct {
	Netns  string `json:"netns"`
	Ifname string `json:"ifname"`
}

// LinkState bir linkin kurulu hâlidir.
type LinkState struct {
	// HostIfs host netns'inde duran veth uçlarıdır (cihaz-cihaz linkte boş).
	HostIfs   []string        `json:"hostIfs"`
	Endpoints [2]LinkEndpoint `json:"endpoints"`
	// Capture her link için en az bir yakalama noktasıdır: cihaz ucu varsa
	// onun (netns, arayüz) çifti, iki ucu da bridge ise A ucunun host veth'i.
	Capture Capture `json:"capture"`
}

// Event lab/düğüm durum değişikliği olayıdır.
type Event struct {
	Type    string `json:"type"` // "lab.status" | "node.status" | "lab.links"
	LabID   string `json:"labId"`
	NodeID  string `json:"nodeId,omitempty"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	// QueuePos queued durumunda açılış sırasıdır (1 = sıradaki).
	QueuePos int       `json:"queuePos,omitempty"`
	Time     time.Time `json:"time"`
}

const (
	EventLabStatus  = "lab.status"
	EventNodeStatus = "node.status"
	// EventLinksChanged çalışan lab'ın link kümesi/durumu değişince (LabState ile) yayınlanır;
	// trace yakalamayı yeniden başlatır.
	EventLinksChanged = "lab.links"
)

func (s LabState) clone() LabState {
	c := s
	c.Nodes = make(map[string]NodeState, len(s.Nodes))
	for k, v := range s.Nodes {
		c.Nodes[k] = v
	}
	c.Links = make(map[string]LinkState, len(s.Links))
	for k, v := range s.Links {
		v.HostIfs = append([]string(nil), v.HostIfs...)
		c.Links[k] = v
	}
	c.Warnings = append([]string{}, s.Warnings...)
	if s.Mgmt != nil {
		mg := *s.Mgmt
		mg.Hosts = make(map[string]string, len(s.Mgmt.Hosts))
		for k, v := range s.Mgmt.Hosts {
			mg.Hosts[k] = v
		}
		c.Mgmt = &mg
	}
	return c
}
