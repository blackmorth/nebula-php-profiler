SHELL := /bin/bash

VERSION ?= $(shell date +%Y.%m.%d)
ARTIFACTS_DIR ?= dist
PACKAGE_DIR ?= packages

.PHONY: help probe-php82 probe-php83 probe-all agent-binary package clean

help:
	@echo "Nebula packaging targets"
	@echo "  make probe-php82        Build probe extension for PHP 8.2 into dist/"
	@echo "  make probe-php83        Build probe extension for PHP 8.3 into dist/"
	@echo "  make probe-all          Build probe extensions for PHP 8.2 and 8.3"
	@echo "  make agent-binary       Build Linux amd64 nebula-agent binary into dist/"
	@echo "  make package            Build all artifacts and create packages/nebula-<version>.tar.gz"
	@echo "  make clean              Remove generated dist/ and packages/ content"

probe-php82:
	docker compose --profile php82 run --rm probe-php82

probe-php83:
	docker compose --profile php83 run --rm probe-php83

probe-all: probe-php82 probe-php83

agent-binary:
	mkdir -p $(ARTIFACTS_DIR)
	docker build -f agent/Dockerfile -t nebula-agent:packager .
	cid=$$(docker create nebula-agent:packager); \
		docker cp $$cid:/usr/local/bin/nebula-agent $(ARTIFACTS_DIR)/nebula-agent-linux-amd64; \
		docker rm $$cid >/dev/null
	chmod +x $(ARTIFACTS_DIR)/nebula-agent-linux-amd64

package: probe-all agent-binary
	mkdir -p $(PACKAGE_DIR)
	tar -czf $(PACKAGE_DIR)/nebula-$(VERSION).tar.gz -C $(ARTIFACTS_DIR) \
		nebula-php82.so nebula-php83.so nebula-agent-linux-amd64
	@echo "Package created: $(PACKAGE_DIR)/nebula-$(VERSION).tar.gz"

clean:
	rm -f $(ARTIFACTS_DIR)/nebula-php82.so $(ARTIFACTS_DIR)/nebula-php83.so $(ARTIFACTS_DIR)/nebula-agent-linux-amd64
	rm -f $(PACKAGE_DIR)/nebula-*.tar.gz
