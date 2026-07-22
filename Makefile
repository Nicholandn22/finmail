.PHONY: build run test vet fmt

build:
	go build -o bin/finmail ./cmd/finmail

run:
	go run ./cmd/finmail

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .
