VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
IMAGE   ?= mayohr-auto-punch
BIN     := bin/mayohr-punch

UNIT_DIR := $(HOME)/.config/systemd/user

.PHONY: build test test-short vet docker install deploy clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/mayohr-punch

# The browser tests need Chrome: run 'go run ./cmd/mayohr-punch install-browser' once.
test:
	go test ./...

test-short:
	go test -short ./...

vet:
	go vet ./...
	test -z "$$(gofmt -l .)"

docker:
	docker build -f build/package/Dockerfile --build-arg VERSION=$(VERSION) -t $(IMAGE):$(VERSION) .

# Install the binary and the systemd user units for this user. It does not
# enable the timers: run
# 'systemctl --user enable --now mayohr-auto-punch-morning.timer mayohr-auto-punch-evening.timer'.
install: build
	install -D -m 755 $(BIN) $(HOME)/.local/bin/mayohr-punch
	install -D -m 644 init/systemd/mayohr-auto-punch.service $(UNIT_DIR)/mayohr-auto-punch.service
	install -D -m 644 init/systemd/mayohr-auto-punch-morning.timer $(UNIT_DIR)/mayohr-auto-punch-morning.timer
	install -D -m 644 init/systemd/mayohr-auto-punch-evening.timer $(UNIT_DIR)/mayohr-auto-punch-evening.timer
	systemctl --user daemon-reload

# The same on another Linux amd64 machine over ssh: make deploy HOST=build02
deploy:
	@test -n "$(HOST)" || { echo "usage: make deploy HOST=<ssh host>"; exit 2; }
	GOOS=linux GOARCH=amd64 $(MAKE) build
	ssh $(HOST) 'mkdir -p ~/.local/bin ~/.config/systemd/user ~/.mayohr-auto-punch && chmod 700 ~/.mayohr-auto-punch'
	scp $(BIN) $(HOST):.local/bin/mayohr-punch.new
	scp init/systemd/mayohr-auto-punch.service init/systemd/mayohr-auto-punch-morning.timer init/systemd/mayohr-auto-punch-evening.timer $(HOST):.config/systemd/user/
	ssh $(HOST) 'mv ~/.local/bin/mayohr-punch.new ~/.local/bin/mayohr-punch && systemctl --user daemon-reload && ~/.local/bin/mayohr-punch version'

clean:
	rm -rf bin
