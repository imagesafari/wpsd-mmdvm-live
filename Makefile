# make test           vet and run every test
# make dist VERSION=v0.1.0   build the release binaries and SHA256SUMS into dist/
VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)
BUILD := CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "$(LDFLAGS)"

.PHONY: test dist clean
test:
	go vet ./...
	go test ./...

dist: clean
	mkdir -p dist
	GOARCH=arm64       $(BUILD) -o dist/mmdvm-live-linux-arm64 ./cmd/mmdvm-live
	GOARCH=arm GOARM=7 $(BUILD) -o dist/mmdvm-live-linux-armv7 ./cmd/mmdvm-live
	GOARCH=arm GOARM=6 $(BUILD) -o dist/mmdvm-live-linux-armv6 ./cmd/mmdvm-live
	cd dist && sha256sum mmdvm-live-linux-* > SHA256SUMS

clean:
	rm -rf dist
