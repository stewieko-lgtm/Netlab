.PHONY: test build fmt vet

test:
	go test ./...

build:
	go build -o bin/netlab ./cmd/netlab

fmt:
	gofmt -w .

vet:
	go vet ./...
