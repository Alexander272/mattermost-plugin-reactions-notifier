GO ?= go
PLUGIN_ID := reactions-notifier
VERSION ?= 1.1.0
LANGUAGE ?= ru
PACKAGE ?= RUS
MANIFEST ?= plugin.rus.json
DIST_DIR := dist
BUNDLE_DIR := $(DIST_DIR)/$(PLUGIN_ID)
SERVER_DIST_DIR := $(BUNDLE_DIR)/server/dist

.PHONY: test test-eng vet vulncheck build package package-language source-zip release clean

test:
	$(GO) test ./...

test-eng:
	$(GO) test -ldflags="-X main.buildLanguage=en" ./...

vet:
	$(GO) vet ./...

vulncheck:
	$(GO) run golang.org/x/vuln/cmd/govulncheck@latest ./...

# User-facing texts are resolved from each user's Mattermost locale (en/ru)
# at runtime in both packages. The packages differ in the manifest language
# shown in the System Console (Mattermost does not localize plugin.json) and
# in the baked fallback language for global strings (bot description, slash
# command autocomplete description, unsupported locales).
build:
	rm -rf $(BUNDLE_DIR)
	mkdir -p $(SERVER_DIST_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags="-s -w -X main.buildLanguage=$(LANGUAGE)" -o $(SERVER_DIST_DIR)/plugin-linux-amd64 ./server
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags="-s -w -X main.buildLanguage=$(LANGUAGE)" -o $(SERVER_DIST_DIR)/plugin-linux-arm64 ./server
	cp $(MANIFEST) $(BUNDLE_DIR)/plugin.json

package-language: build
	mkdir -p $(DIST_DIR)
	tar -C $(DIST_DIR) -czf $(DIST_DIR)/$(PLUGIN_ID)-$(PACKAGE)-$(VERSION).tar.gz $(PLUGIN_ID)

package:
	$(MAKE) package-language VERSION=$(VERSION) LANGUAGE=ru PACKAGE=RUS MANIFEST=plugin.rus.json
	$(MAKE) package-language VERSION=$(VERSION) LANGUAGE=en PACKAGE=ENG MANIFEST=plugin.json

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
