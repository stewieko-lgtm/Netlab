package day0

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func mediaNeedISO(t *testing.T) MediaTools {
	t.Helper()
	tl := LookupMediaTools()
	if tl.ISO == "" {
		t.Skip("ISO aracı yok")
	}
	if _, err := exec.LookPath("isoinfo"); err != nil {
		t.Skip("isoinfo yok")
	}
	return tl
}

func mediaNeedFAT(t *testing.T) MediaTools {
	t.Helper()
	tl := LookupMediaTools()
	if tl.MkfsVfat == "" || tl.Mcopy == "" {
		t.Skip("mkfs.vfat/mcopy yok")
	}
	if _, err := exec.LookPath("mtype"); err != nil {
		t.Skip("mtype yok")
	}
	return tl
}

func isoList(t *testing.T, p string) string {
	t.Helper()
	b, err := exec.Command("isoinfo", "-J", "-i", p, "-f").CombinedOutput()
	if err != nil {
		t.Fatalf("isoinfo: %v %s", err, b)
	}
	return string(b)
}

func isoLabel(t *testing.T, p string) string {
	t.Helper()
	b, _ := exec.Command("isoinfo", "-d", "-i", p).CombinedOutput()
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "Volume id: "); ok {
			return strings.TrimSpace(v)
		}
	}
	t.Fatalf("etiket yok: %s", b)
	return ""
}

func isoCat(t *testing.T, p, f string) string {
	t.Helper()
	b, err := exec.Command("isoinfo", "-J", "-i", p, "-x", f).CombinedOutput()
	if err != nil {
		t.Fatalf("isoinfo -x %s: %v %s", f, err, b)
	}
	return string(b)
}

func fatType(t *testing.T, p, f string) string {
	t.Helper()
	b, err := exec.Command("mtype", "-i", p, "::/"+f).CombinedOutput()
	if err != nil {
		t.Fatalf("mtype %s: %v %s", f, err, b)
	}
	return string(b)
}

func TestMediaFAT(t *testing.T) {
	tl := mediaNeedFAT(t)
	for m, name := range map[MediaMethod]string{MediaJunosUSB: "juniper.conf", MediaIOSvDisk: "ios_config.txt"} {
		dir := t.TempDir()
		p, f, i, err := BuildMedia(context.Background(), m, "hostname x\n", "r1", dir, tl)
		if err != nil {
			t.Fatal(err)
		}
		wantI := map[MediaMethod]string{MediaJunosUSB: "usb", MediaIOSvDisk: "disk"}[m]
		if f != "raw" || i != wantI {
			t.Fatalf("%s: format=%s iface=%s", m, f, i)
		}
		if got := fatType(t, p, name); got != "hostname x\n" {
			t.Fatalf("%s: içerik %q", m, got)
		}
		if st, _ := os.Stat(p); st.Size() != 16<<20 {
			t.Fatalf("boyut %d", st.Size())
		}
		ents, _ := os.ReadDir(dir)
		if len(ents) != 1 {
			t.Fatalf("artık dosya: %v", ents)
		}
	}
}

func TestMediaSimpleISO(t *testing.T) {
	tl := mediaNeedISO(t)
	for m, name := range map[MediaMethod]string{MediaASAvISO: "day0-config", MediaIOSXEISO: "iosxe_config.txt"} {
		p, f, i, err := BuildMedia(context.Background(), m, "cfg-body\n", "r1", t.TempDir(), tl)
		if err != nil {
			t.Fatal(err)
		}
		if f != "iso" || i != "cdrom" {
			t.Fatalf("%s: %s %s", m, f, i)
		}
		if !strings.Contains(isoList(t, p), "/"+name) {
			t.Fatalf("%s: %s yok", m, name)
		}
		if isoCat(t, p, "/"+name) != "cfg-body\n" {
			t.Fatalf("%s: içerik", m)
		}
	}
}

func TestMediaNoCloud(t *testing.T) {
	tl := mediaNeedISO(t)
	p, _, _, err := BuildMedia(context.Background(), MediaNoCloud, "#cloud-config\n", "vm1", t.TempDir(), tl)
	if err != nil {
		t.Fatal(err)
	}
	if isoLabel(t, p) != "cidata" {
		t.Fatal("etiket")
	}
	if isoCat(t, p, "/user-data") != "#cloud-config\n" {
		t.Fatal("user-data")
	}
	md := isoCat(t, p, "/meta-data")
	if !strings.Contains(md, "instance-id: vm1") || !strings.Contains(md, "local-hostname: vm1") {
		t.Fatalf("meta-data %q", md)
	}
}

func TestMediaConfigDrive(t *testing.T) {
	tl := mediaNeedISO(t)
	p, _, _, err := BuildMedia(context.Background(), MediaConfigDrv, "config x\n", "fw1", t.TempDir(), tl)
	if err != nil {
		t.Fatal(err)
	}
	if isoLabel(t, p) != "config-2" {
		t.Fatal("etiket")
	}
	if isoCat(t, p, "/openstack/latest/user_data") != "config x\n" {
		t.Fatal("user_data")
	}
	if md := isoCat(t, p, "/openstack/latest/meta_data.json"); !strings.Contains(md, `"hostname":"fw1"`) || !strings.Contains(md, `"uuid"`) {
		t.Fatalf("meta %q", md)
	}
}

func TestMediaPANOS(t *testing.T) {
	tl := mediaNeedISO(t)
	// XML
	p, _, _, err := BuildMedia(context.Background(), MediaPANOSISO, " <config/>", "pa1", t.TempDir(), tl)
	if err != nil {
		t.Fatal(err)
	}
	if isoLabel(t, p) != "bootstrap" {
		t.Fatal("etiket")
	}
	l := isoList(t, p)
	for _, d := range []string{"/config", "/content", "/license", "/software", "/config/bootstrap.xml", "/config/init-cfg.txt"} {
		if !strings.Contains(l, d+"\n") {
			t.Fatalf("%s yok:\n%s", d, l)
		}
	}
	if isoCat(t, p, "/config/init-cfg.txt") != "hostname=pa1\n" {
		t.Fatal("init-cfg")
	}
	// init-cfg
	p, _, _, err = BuildMedia(context.Background(), MediaPANOSISO, "type=dhcp-client\nhostname=zz", "pa1", t.TempDir(), tl)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(isoList(t, p), "bootstrap.xml") {
		t.Fatal("bootstrap.xml olmamalı")
	}
	if got := isoCat(t, p, "/config/init-cfg.txt"); got != "type=dhcp-client\nhostname=zz\n" {
		t.Fatalf("init-cfg %q", got)
	}
}

func TestMediaErrors(t *testing.T) {
	ctx := context.Background()
	if _, _, _, err := BuildMedia(ctx, "nope", "", "", t.TempDir(), MediaTools{}); err == nil {
		t.Fatal("bilinmeyen yöntem")
	}
	_, _, _, err := BuildMedia(ctx, MediaNoCloud, "x", "", t.TempDir(), MediaTools{})
	if err == nil || !strings.Contains(err.Error(), "genisoimage") {
		t.Fatalf("araç hatası: %v", err)
	}
	_, _, _, err = BuildMedia(ctx, MediaJunosUSB, "x", "", t.TempDir(), MediaTools{})
	if err == nil || !strings.Contains(err.Error(), "dosfstools") {
		t.Fatalf("araç hatası: %v", err)
	}
	if _, _, _, err := BuildMedia(ctx, MediaNoCloud, "x", "a\nb", t.TempDir(), LookupMediaTools()); err == nil {
		t.Fatal("geçersiz hostname")
	}
}
