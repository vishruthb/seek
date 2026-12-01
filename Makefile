.PHONY: build test vet install clean run

build:
	go build -o seek ./cmd/seek

test:
	go test ./...

vet:
	go vet ./...

install: build
	bash scripts/install.sh

run:
	go run ./cmd/seek "$(QUERY)"

clean:
	rm -f seek
