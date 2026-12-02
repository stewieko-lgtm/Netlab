package api

import (
	"net/http"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

type deviceType struct {
	Kind              model.NodeKind    `json:"kind"`
	Label             string            `json:"label"`
	Icon              string            `json:"icon"`
	DefaultInterfaces []model.Interface `json:"defaultInterfaces"`
	DefaultImage      string            `json:"defaultImage"`
}

func (s *Server) handleDeviceTypes(w http.ResponseWriter, r *http.Request) {
	defs := []struct {
		kind  model.NodeKind
		label string
	}{
		{model.KindPC, "Bilgisayar"},
		{model.KindRouter, "Yönlendirici"},
		{model.KindSwitch, "Anahtar"},
		{model.KindInternet, "İnternet"},
	}
	out := make([]deviceType, 0, len(defs))
	for _, d := range defs {
		out = append(out, deviceType{
			Kind: d.kind, Label: d.label, Icon: string(d.kind),
			DefaultInterfaces: model.DefaultInterfaces(d.kind),
			DefaultImage:      s.o.DefaultImages[d.kind],
		})
	}
	writeJSON(w, http.StatusOK, out)
}
