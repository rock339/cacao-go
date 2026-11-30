GO ?= go
VERSION ?= 0.1.1
LDFLAGS = -s -w -X main.Version=$(VERSION)
GOBUILD = CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o

.DEFAULT_GOAL := cacao

.PHONY: cacao build frontend test vet clean all linux-amd64 linux-arm64 linux-armv7 freebsd-amd64 windows-amd64

cacao:
	$(GOBUILD) cacao .

build: cacao

frontend:
	cd frontend && npm ci && npm run build

test:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

clean:
	rm -f cacao cacao-* 

all: frontend linux-amd64 linux-arm64 linux-armv7 freebsd-amd64 windows-amd64

linux-amd64:
	GOOS=linux GOARCH=amd64 $(GOBUILD) cacao-$@ .

linux-arm64:
	GOOS=linux GOARCH=arm64 $(GOBUILD) cacao-$@ .

linux-armv7:
	GOOS=linux GOARCH=arm GOARM=7 $(GOBUILD) cacao-$@ .

freebsd-amd64:
	GOOS=freebsd GOARCH=amd64 $(GOBUILD) cacao-$@ .

windows-amd64:
	GOOS=windows GOARCH=amd64 $(GOBUILD) cacao-$@.exe .
