package api

import (
	"net/http"
	"time"

	"github.com/stewieko-lgtm/netlab/internal/images"
	"github.com/stewieko-lgtm/netlab/internal/model"
	rt "github.com/stewieko-lgtm/netlab/internal/runtime"
)

type deviceType struct {
	Kind              model.NodeKind    `json:"kind"`
	Label             string            `json:"label"`
	Icon              string            `json:"icon"`
	DefaultInterfaces []model.Interface `json:"defaultInterfaces"`
	DefaultImage      string            `json:"defaultImage"`
}

type vmImageInfo struct {
	ID        string    `json:"id"`
	Version   string    `json:"version"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

type vmDefaults struct {
	CPUs     int    `json:"cpus"`
	RAMMB    int    `json:"ramMb"`
	MinRAMMB int    `json:"minRamMb,omitempty"`
	Console  string `json:"console"`
}

// vmDeviceType katalogdaki bir VM şablonunun cihaz türü girdisidir.
type vmDeviceType struct {
	Kind             model.NodeKind    `json:"kind"`
	Template         string            `json:"template"`
	Vendor           string            `json:"vendor"`
	Model            string            `json:"model"`
	Label            string            `json:"label"`
	Icon             string            `json:"icon"`
	Available        bool              `json:"available"`
	DefaultInterface []string          `json:"defaultInterfaces"`
	InterfaceLabels  map[string]string `json:"interfaceLabels"`
	Mgmt             bool              `json:"mgmt"`
	Defaults         vmDefaults        `json:"defaults"`
	Consoles         []string          `json:"consoles"`
	WebPort          int               `json:"webPort"`
	LoginNote        string            `json:"loginNote"`
	BootNote         string            `json:"bootNote"`
	DownloadNote     string            `json:"downloadNote"`
	RequiresKVM      bool              `json:"requiresKvm"`
	InstallFromISO   bool              `json:"installFromIso"`
	Day0Method       string            `json:"day0Method,omitempty"` // boşsa day-0 desteklenmez
	Images           []vmImageInfo     `json:"images"`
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
	out := make([]any, 0, len(defs))
	for _, d := range defs {
		out = append(out, deviceType{
			Kind: d.kind, Label: d.label, Icon: string(d.kind),
			DefaultInterfaces: model.DefaultInterfaces(d.kind),
			DefaultImage:      s.o.DefaultImages[d.kind],
		})
	}
	if s.o.Templates != nil {
		var ready []images.Image
		if s.o.Images != nil {
			for _, im := range s.o.Images.List() { // yeni önce
				if im.Status == images.StatusReady {
					ready = append(ready, im)
				}
			}
		}
		for _, t := range s.o.Templates.All() {
			imgs := []vmImageInfo{}
			for _, im := range ready {
				if im.Template == t.ID {
					imgs = append(imgs, vmImageInfo{ID: im.ID, Version: im.Version, Name: im.Name, CreatedAt: im.CreatedAt})
				}
			}
			labels := map[string]string{}
			for i, name := range t.IfNames {
				if i < len(t.IfLabels) {
					labels[name] = t.IfLabels[i]
				}
			}
			if t.MgmtNIC {
				labels[rt.MgmtIfName] = t.MgmtLabel
			}
			out = append(out, vmDeviceType{
				Kind: model.KindVM, Template: t.ID, Vendor: t.Vendor, Model: t.Model,
				Label: t.Label, Icon: t.Icon, Available: len(imgs) > 0,
				DefaultInterface: append([]string{}, t.IfNames...),
				InterfaceLabels:  labels, Mgmt: t.MgmtNIC,
				Defaults:  vmDefaults{CPUs: t.CPUs, RAMMB: t.RAMMB, MinRAMMB: t.MinRAMMB, Console: t.Console},
				Consoles:  append([]string{}, t.Consoles...),
				WebPort:   t.WebPort,
				LoginNote: t.LoginNote, BootNote: t.BootNote, DownloadNote: t.DownloadNote,
				RequiresKVM: t.RequiresKVM, InstallFromISO: t.InstallFromISO,
				Day0Method: t.Day0,
				Images:     imgs,
			})
		}
	}
	writeJSON(w, http.StatusOK, out)
}
