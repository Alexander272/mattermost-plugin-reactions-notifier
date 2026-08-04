GO ?= go
PLUGIN_ID := com.github.sechexx.reactions-notifier
VERSION ?= 0.2.0
DIST_DIR := dist
BUNDLE_DIR := $(DIST_DIR)/$(PLUGIN_ID)
SERVER_DIST_DIR := $(BUNDLE_DIR)/server/dist

.PHONY: test vet build package source-zip release clean

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

build:
	rm -rf $(BUNDLE_DIR)
	mkdir -p $(SERVER_DIST_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags="-s -w" -o $(SERVER_DIST_DIR)/plugin-linux-amd64 ./server
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags="-s -w" -o $(SERVER_DIST_DIR)/plugin-linux-arm64 ./server
	cp plugin.json $(BUNDLE_DIR)/plugin.json

package: build
	mkdir -p $(DIST_DIR)
	tar -C $(DIST_DIR) -czf $(DIST_DIR)/$(PLUGIN_ID)-$(VERSION).tar.gz $(PLUGIN_ID)

source-zip:
	mkdir -p $(DIST_DIR)
	zip -qr $(DIST_DIR)/mattermost-plugin-reactions-notifier-$(VERSION)-source.zip . -x '.git/*' 'dist/*' '.DS_Store'

release:
	$(MAKE) clean
	$(MAKE) test
	$(MAKE) vet
	$(MAKE) package VERSION=$(VERSION)
	$(MAKE) source-zip VERSION=$(VERSION)

clean:
	rm -rf $(DIST_DIR)
