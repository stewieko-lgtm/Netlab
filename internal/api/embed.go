package api

import (
	"embed"
	"io/fs"
)

// webdist ön yüz derleme çıktısıdır (Adım 7'de Vite çıktısı buraya yazılır).
// Dizin yokken derleme bozulmasın diye içinde yer tutucu bir index.html durur.
//
//go:embed all:webdist
var webFS embed.FS

func webRoot() fs.FS {
	sub, err := fs.Sub(webFS, "webdist")
	if err != nil {
		panic(err) // embed dizini derleme zamanında vardır
	}
	return sub
}
