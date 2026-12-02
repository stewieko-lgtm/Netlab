.PHONY: test build fmt vet web test-web integration images

test:
	go test ./...

build:
	go build -o bin/netlab ./cmd/netlab

fmt:
	gofmt -w .

vet:
	go vet ./...

# Ön yüzü derler; vite çıktıyı doğrudan internal/api/webdist'e yazar (go:embed, repoya commit edilir).
# `build` hedefi buna bağlı değildir: Go testleri/derlemesi npm gerektirmez.
web:
	cd web && npm ci && npm run build

test-web:
	cd web && npm test

integration:
	go test -tags integration -count=1 ./test/...

# Cihaz imajlarını (netlab/alpine-pc, netlab/frr-router) derler; docker gerekir.
images:
	./images/build.sh
