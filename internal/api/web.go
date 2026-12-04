package api

import (
	"net"
	"net/http"
	"strconv"

	"github.com/stewieko-lgtm/netlab/internal/lab"
	"github.com/stewieko-lgtm/netlab/internal/model"
)

// webTargetAddr proxy hedefini "ip:port" olarak üretir.
func webTargetAddr(ip string, port int) string {
	return net.JoinHostPort(ip, strconv.Itoa(port))
}

// webScheme web arayüzünün şemasıdır: 443/8443 https, diğerleri http.
func webScheme(port int) string {
	if port == 443 || port == 8443 {
		return "https"
	}
	return "http"
}

type webResponse struct {
	Port   int    `json:"port"`
	Scheme string `json:"scheme"`
}

// handleNodeWeb vm'in web arayüzü için proxy portu açar (yoksa mevcut portu döner).
func (s *Server) handleNodeWeb(w http.ResponseWriter, r *http.Request) {
	labID, nodeID := r.PathValue("id"), r.PathValue("node")
	if !model.ValidID(labID) || !model.ValidID(nodeID) {
		writeError(w, http.StatusBadRequest, "Geçersiz lab ya da düğüm kimliği.")
		return
	}
	if s.o.WebProxy == nil {
		writeError(w, http.StatusServiceUnavailable, "Web arayüzü proxy'si yapılandırılmamış.")
		return
	}
	st, ok := s.o.Manager.State(labID)
	if !ok || st.Status != lab.StatusRunning {
		writeError(w, http.StatusConflict, "Lab çalışmıyor.")
		return
	}
	ns, nok := st.Nodes[nodeID]
	if !nok {
		writeError(w, http.StatusNotFound, "Düğüm bulunamadı.")
		return
	}
	if ns.Kind != model.KindVM {
		writeError(w, http.StatusConflict, "Web arayüzü yalnızca vm düğümlerinde var.")
		return
	}
	t, err := s.o.Store.Load(labID)
	if err != nil {
		s.storeErr(w, "load", labID, err)
		return
	}
	var tmplID string
	for i := range t.Nodes {
		if t.Nodes[i].ID == nodeID {
			tmplID = t.Nodes[i].Template
		}
	}
	webPort := 0
	if s.o.Templates != nil {
		if tp, ok := s.o.Templates.Get(tmplID); ok {
			webPort = tp.WebPort
		}
	}
	if webPort <= 0 {
		writeError(w, http.StatusConflict, "Bu cihazın web arayüzü yok.")
		return
	}
	ip := ""
	if st.Mgmt != nil {
		ip = st.Mgmt.Hosts[nodeID]
	}
	if ip == "" {
		writeError(w, http.StatusConflict, "yönetim IP'si yok")
		return
	}
	port, err := s.o.WebProxy.Open(labID+"/"+nodeID, s.webTarget(ip, webPort))
	if err != nil {
		s.log.Error("web proxy açılamadı", "lab", labID, "node", nodeID, "err", err)
		writeError(w, http.StatusServiceUnavailable, "Web proxy portu açılamadı; ayrıntı sunucu günlüğündedir.")
		return
	}
	writeJSON(w, http.StatusOK, webResponse{Port: port, Scheme: webScheme(webPort)})
}

// watchWebProxy lab durunca/hata alınca/yıkılınca o lab'ın proxy portlarını kapatır.
func (s *Server) watchWebProxy() {
	if s.o.WebProxy == nil || s.o.Manager == nil {
		return
	}
	ch, cancel := s.o.Manager.Subscribe()
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		defer cancel()
		for {
			select {
			case <-s.baseCtx.Done():
				return
			case ev, ok := <-ch:
				if !ok {
					return
				}
				if ev.Type == lab.EventLabStatus && (ev.Status == string(lab.StatusStopped) || ev.Status == string(lab.StatusError)) {
					s.o.WebProxy.CloseLab(ev.LabID)
				}
			}
		}
	}()
}
