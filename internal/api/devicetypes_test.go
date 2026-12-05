package api

import (
	"encoding/json"
	"testing"
)

func TestDeviceTypesMinRAM(t *testing.T) {
	e, _ := newImgEnv(t, 0)
	var l []struct {
		Template string `json:"template"`
		Defaults map[string]any
	}
	json.Unmarshal(e.expect("GET", "/api/devicetypes", nil, 200), &l)
	seen := map[string]any{}
	for _, d := range l {
		if d.Template != "" {
			seen[d.Template] = d.Defaults["minRamMb"]
		}
	}
	if seen["vjunos-switch"] != float64(5120) || seen["junos-space"] != float64(16384) || seen["vsrx"] != float64(4096) {
		t.Errorf("minRamMb: %v", seen)
	}
	if v, ok := seen["cisco-ise"]; !ok || v != nil {
		t.Errorf("cisco-ise minRamMb olmamalı: %v %v", v, ok)
	}
}
