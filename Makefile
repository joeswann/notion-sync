BIN = nmd
PREFIX = /usr/local/bin

.PHONY: build install clean test

build:
	go build -o $(BIN) .

install: build
	cp $(BIN) $(PREFIX)/$(BIN)

clean:
	rm -f $(BIN)

test:
	go test ./...
