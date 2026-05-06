.PHONY: run test build clean tidy

run:
	@set -a && [ -f .env ] && . ./.env; set +a; \
	go run .

test:
	go test -race ./...

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o gophorward .

tidy:
	go mod tidy

clean:
	rm -f gophorward coverage.out