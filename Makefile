export CGO_ENABLED := 1
export GOWORK := off

.PHONY: check guard mod fmt fmt-check vet test race audit integration build ci
check: fmt-check vet test race

guard:
	.github/scripts/guard.sh

mod:
	go mod tidy -diff
	go mod verify

fmt:
	gofmt -w .

fmt-check:
	@files="$$(gofmt -l .)" && \
		{ test -z "$$files" || { printf 'Run make fmt:\n%s\n' "$$files"; exit 1; }; }

vet:
	go vet -mod=readonly -tags integration ./...

test:
	go test -mod=readonly ./...

race:
	go test -mod=readonly -race ./...

audit:
	go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...

integration:
	.github/scripts/integration.sh

build:
	go build -mod=readonly -trimpath -o qdocs ./cmd/qdocs

ci:
	$(MAKE) guard
	$(MAKE) mod
	$(MAKE) check
	$(MAKE) audit
	$(MAKE) integration
	$(MAKE) build
