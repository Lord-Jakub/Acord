.PHONY: check fmt fmt-check test vet build run

check: fmt-check test vet build

fmt:
	gofmt -w $$(find . -name '*.go' -type f -not -path './vendor/*')

fmt-check:
	@test -z "$$(gofmt -l $$(find . -name '*.go' -type f -not -path './vendor/*'))" || \
	  (gofmt -l $$(find . -name '*.go' -type f -not -path './vendor/*'); exit 1)

test:
	go test ./...

vet:
	go vet ./...

build:
	go build ./cmd/acord-server

run:
	go run ./cmd/acord-server $(ARGS)
