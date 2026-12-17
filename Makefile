BINARY := geckoo
VERSION ?= 0.1.0
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)

.PHONY: build install test lint run validate docker release clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/geckoo

install:
	CGO_ENABLED=0 go install -trimpath -ldflags="$(LDFLAGS)" ./cmd/geckoo

test:
	go test -race -v ./...

vet:
	go vet ./...

run: build
	./$(BINARY) --config config.yml

validate: build
	./$(BINARY) --config config.yml --validate

docker:
	docker build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) -t $(BINARY):$(VERSION) .

release:
	VERSION=$(VERSION) ./scripts/build-release.sh

clean:
	rm -f $(BINARY) coverage.out
	rm -rf dist/
