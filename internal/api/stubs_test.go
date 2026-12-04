package api

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Aşama 3 iskelet uçları: kayıtlı olmalı, kimlik doğrulama gerektirmeli ve 501 dönmeli.
var stubRoutes = []struct{ method, path string }{
	{"GET", "/api/labs/l1/disks"},
	{"POST", "/api/labs/l1/nodes/vm1/reset"},
	{"POST", "/api/labs/l1/reset"},
	{"GET", "/api/day0/skeleton?kind=router"},
	{"GET", "/api/labs/l1/nodes/vm1/snapshots"},
	{"POST", "/api/labs/l1/nodes/vm1/snapshots"},
	{"POST", "/api/labs/l1/nodes/vm1/snapshots/s1/revert"},
	{"DELETE", "/api/labs/l1/nodes/vm1/snapshots/s1"},
	{"POST", "/api/labs/l1/nodes/actions"},
	{"POST", "/api/labs/l1/links/l1/captures"},
	{"GET", "/api/labs/l1/captures"},
	{"POST", "/api/labs/l1/captures/c1/stop"},
	{"GET", "/api/labs/l1/captures/c1/pcap"},
	{"DELETE", "/api/labs/l1/captures/c1"},
	{"GET", "/api/labs/l1/links/l1/pcap-stream"},
	{"GET", "/ws/capture/l1/c1"},
	{"PUT", "/api/labs/l1/links/l1/impair"},
	{"GET", "/api/labs/l1/export"},
	{"POST", "/api/labs/import"},
	{"GET", "/api/system"},
}

func TestStage3RoutesNotImplemented(t *testing.T) {
	e := newEnv(t)
	for _, rt := range stubRoutes {
		if resp, _ := e.do(rt.method, rt.path, nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s (girişsiz): %d, beklenen 401", rt.method, rt.path, resp.StatusCode)
		}
	}
	e.login()
	for _, rt := range stubRoutes {
		resp, body := e.do(rt.method, rt.path, nil)
		if resp.StatusCode != http.StatusNotImplemented {
			t.Errorf("%s %s: %d (beklenen 501): %s", rt.method, rt.path, resp.StatusCode, body)
		}
	}
	// Mevcut uçlar etkilenmemeli.
	e.expect("GET", "/api/labs", nil, 200)
}

func TestLimitBodyImportException(t *testing.T) {
	read := func(s *Server, method, path string, n int) error {
		var rerr error
		h := s.limitBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, rerr = io.Copy(io.Discard, r.Body)
		}))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, path, bytes.NewReader(make([]byte, n))))
		return rerr
	}
	s := &Server{}
	big := MaxBodyBytes + 10
	if err := read(s, "POST", "/api/labs", big); err == nil {
		t.Error("normal uç 1 MiB'den büyük gövdeyi reddetmeli")
	}
	if err := read(s, "POST", "/api/labs/import", big); err != nil {
		t.Errorf("import sınırsız yapılandırmada büyük gövdeyi kabul etmeli: %v", err)
	}
	if err := read(s, "PUT", "/api/labs/import", big); err == nil {
		t.Error("istisna yalnızca POST import için geçerli")
	}
	s.o.MaxUploadBytes = int64(big) + 100
	if err := read(s, "POST", "/api/labs/import", big); err != nil {
		t.Errorf("sınır altı kabul edilmeli: %v", err)
	}
	s.o.MaxUploadBytes = int64(big) - 1
	if err := read(s, "POST", "/api/labs/import", big); err == nil {
		t.Error("MaxUploadBytes aşılınca reddedilmeli")
	}
}
