.PHONY: build-ui build-arm64 build-local clean

build-ui:
	cd web && npm run build

build-arm64:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/sambadeck-arm64 ./cmd/sambadeck

build-local:
	go build -o bin/sambadeck ./cmd/sambadeck

clean:
	rm -rf bin internal/api/dist
