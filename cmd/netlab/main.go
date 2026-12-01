// Komut netlab, web tabanlı ağ emülatörünün ana programıdır.
package main

import (
	"flag"
	"fmt"

	"github.com/stewieko-lgtm/netlab/internal/version"
)

func main() {
	showVersion := flag.Bool("version", false, "sürümü yazdır ve çık")
	dataDir := flag.String("data", "/var/lib/netlab", "veri dizini")
	flag.Parse()

	if *showVersion {
		fmt.Println("netlab", version.Version)
		return
	}

	fmt.Printf("netlab %s (veri dizini: %s)\n", version.Version, *dataDir)
}
