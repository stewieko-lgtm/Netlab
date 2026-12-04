package day0

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"
)

// RenderIface day-0 şablonuna verilen arayüz bilgisidir.
type RenderIface struct {
	Name  string // modeldeki arayüz adı (eth0)
	Label string // karşı uçtaki düğümün adı (bağlı değilse boş)
	IPv4  string // boş, "dhcp" veya CIDR
	Peer  string // "düğüm:arayüz" biçiminde karşı uç (bağlı değilse boş)
}

// RenderData day-0 şablonunun verisidir.
type RenderData struct {
	Hostname   string
	NodeID     string
	LabID      string
	Interfaces []RenderIface
	MgmtIP     string // vm yönetim ağı adresi; yoksa boş
}

// MaxRenderBytes işlenmiş metnin üst sınırıdır (şablon döngüleriyle şişmeye karşı).
const MaxRenderBytes = 1 << 20

// renderFuncs kısıtlı işlev haritasıdır: yalnızca yan etkisiz dize işlevleri.
var renderFuncs = template.FuncMap{
	"upper": strings.ToUpper,
	"lower": strings.ToLower,
	"trim":  strings.TrimSpace,
}

// Render metni text/template olarak işler. Hata durumunda ham metin
// döndürülmez; çağıran uyarı üretmelidir.
func Render(text string, data RenderData) (string, error) {
	t, err := template.New("day0").Funcs(renderFuncs).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", fmt.Errorf("day0 şablonu çözümlenemedi: %w", err)
	}
	var buf bytes.Buffer
	if err := t.Execute(&limitWriter{w: &buf, max: MaxRenderBytes}, data); err != nil {
		return "", fmt.Errorf("day0 şablonu işlenemedi: %w", err)
	}
	return buf.String(), nil
}

type limitWriter struct {
	w   *bytes.Buffer
	max int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.w.Len()+len(p) > l.max {
		return 0, fmt.Errorf("çıktı %d bayttan büyük", l.max)
	}
	return l.w.Write(p)
}
