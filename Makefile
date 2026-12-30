BINARY_NAME=tfm
PREFIX ?= /usr/local

all: build

build:
	go build -o $(BINARY_NAME) .

test:
	go test -race ./...

install: build
	install -d "$(DESTDIR)$(PREFIX)/bin"
	install -m 0755 $(BINARY_NAME) "$(DESTDIR)$(PREFIX)/bin/$(BINARY_NAME)"

clean:
	rm -f $(BINARY_NAME)

.PHONY: all build test install clean
