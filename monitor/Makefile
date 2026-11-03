.PHONY: test vet build

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

build:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o ../dist/cdn-monitor ./cmd/cdn-monitor
