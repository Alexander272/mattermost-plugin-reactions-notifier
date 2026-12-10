GO ?= go
PLUGIN_ID := reactions-notifier
VERSION ?= 1.0.0
DIST_DIR := dist
BUNDLE_DIR := $(DIST_DIR)/$(PLUGIN_ID)
SERVER_DIST_DIR := $(BUNDLE_DIR)/server/dist

.PHONY: test test-eng vet vulncheck build package source-zip release clean

test:
	$(GO) test ./...

test-eng:
	$(GO) test -ldflags="-X main.buildLanguage=en" ./...

vet:
	$(GO) vet ./...

vulncheck:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@latest ./...

# The plugin resolves en/ru texts from each user's Mattermost locale at
# runtime, so a single binary (with English as the fallback language for
# unsupported locales) serves every user. The manifest is the English
# plugin.json.
build:
	rm -rf $(BUNDLE_DIR)
	mkdir -p $(SERVER_DIST_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags="-s -w -X main.buildLanguage=en" -o $(SERVER_DIST_DIR)/plugin-linux-amd64 ./server
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags="-s -w -X main.buildLanguage=en" -o $(SERVER_DIST_DIR)/plugin-linux-arm64 ./server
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
	$(MAKE) test-eng
	$(MAKE) vet
	$(MAKE) vulncheck
	$(MAKE) package VERSION=$(VERSION)
	$(MAKE) source-zip VERSION=$(VERSION)

clean:
	rm -rf $(DIST_DIR)
