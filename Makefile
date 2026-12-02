.PHONY: test build fmt vet web integration

test:
	go test ./...

build:
	go build -o bin/netlab ./cmd/netlab

fmt:
	gofmt -w .

vet:
	go vet ./...

# Ön yüzü derleyip go:embed dizinine kopyalar (taslak; Adım 7'de web/ eklenince tamamlanır).
# Not: internal/api/webdist yer tutucusunun üzerine yazar.
web:
	cd web && npm ci && npm run build
	rm -rf internal/api/webdist && mkdir -p internal/api/webdist
	cp -r web/dist/. internal/api/webdist/

integration:
	go test -tags integration -count=1 ./test/...
