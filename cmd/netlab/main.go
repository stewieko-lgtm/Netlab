// Komut netlab, web tabanlı ağ emülatörünün ana programıdır.
//
// Kullanım:
//
//	netlab [serve] [-config yol]   sunucuyu başlatır (varsayılan)
//	netlab passwd [-config yol]    web arayüzü parolasını ayarlar
//	netlab doctor [-config yol]    ortamı denetler
//	netlab version                 sürümü yazdırır
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/stewieko-lgtm/netlab/internal/config"
	"github.com/stewieko-lgtm/netlab/internal/version"
)

const usage = `Kullanım: netlab [komut] [bayraklar]

Komutlar:
  serve     sunucuyu başlatır (varsayılan)
  passwd    web arayüzü parolasını ayarlar
  doctor    ortamı denetler (root, docker, nft, dnsmasq...)
  version   sürümü yazdırır

Ortak bayrak: -config <yol> (varsayılan ` + config.DefaultPath + `)
`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	cmd := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		return cmdServe(args, stdout, stderr)
	case "passwd":
		return cmdPasswd(args, os.Stdin, stdout, stderr)
	case "doctor":
		return cmdDoctor(args, stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, "netlab", version.Version)
		return 0
	case "help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "Bilinmeyen komut %q.\n\n%s", cmd, usage)
	return 2
}

// commonFlags -config bayrağını tanımlar.
func commonFlags(name string, stderr io.Writer) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet("netlab "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", config.DefaultPath, "yapılandırma dosyası yolu")
	return fs, path
}
