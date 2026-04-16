SHELL     := /bin/bash
VERSION   ?= $(shell date +%Y.%m.%d)
DIST      ?= dist
PKG_DIR   ?= packages

# Architectures supportées pour le binaire agent
ARCH      ?= amd64
GOOS      ?= linux

# Répertoire des sources
PROBE_DIR  := probe
AGENT_DIR  := agent

.PHONY: help probe-php82 probe-php83 probe-php84 probe-php85 probe-all agent-binary \
        package package-tar package-rpm clean dev-up dev-down

# ─────────────────────────────────────────────
help:
	@echo ""
	@echo "  Nebula — Makefile"
	@echo ""
	@echo "  Build"
	@echo "    make probe-php82        Compiler la probe pour PHP 8.2  → dist/"
	@echo "    make probe-php83        Compiler la probe pour PHP 8.3  → dist/"
	@echo "    make probe-php84        Compiler la probe pour PHP 8.4  → dist/"
	@echo "    make probe-php85        Compiler la probe pour PHP 8.5  → dist/"
	@echo "    make probe-all          Compiler PHP 8.2 + 8.3 + 8.4 + 8.5"
	@echo "    make agent-binary       Compiler le binaire agent Go    → dist/"
	@echo ""
	@echo "  Packaging"
	@echo "    make package            Build tout + .tar.gz + .rpm"
	@echo "    make package-tar        Build tout + .tar.gz seulement"
	@echo "    make package-rpm        Produire le .rpm (nécessite rpmbuild)"
	@echo "    VERSION=1.2.3 make package"
	@echo ""
	@echo "  Dev local (Docker)"
	@echo "    make dev-up             Démarrer stack locale complète"
	@echo "    make dev-down           Arrêter la stack locale"
	@echo ""
	@echo "  Nettoyage"
	@echo "    make clean"
	@echo ""

# ─────────────────────────────────────────────
# Probes
# ─────────────────────────────────────────────
$(DIST):
	mkdir -p $(DIST)

probe-php82: $(DIST)
	docker compose run --rm \
		-e PROFILE_NAME=php82 \
		probe-php82

probe-php83: $(DIST)
	docker compose run --rm \
		-e PROFILE_NAME=php83 \
		probe-php83

probe-php84: $(DIST)
	docker compose run --rm \
		-e PROFILE_NAME=php84 \
		probe-php84

probe-php85: $(DIST)
	docker compose run --rm \
		-e PROFILE_NAME=php85 \
		probe-php85

probe-all: probe-php82 probe-php83 probe-php84 probe-php85

# ─────────────────────────────────────────────
# Agent Go
# ─────────────────────────────────────────────
agent-binary: $(DIST)
	docker build \
		--build-arg TARGETOS=$(GOOS) \
		--build-arg TARGETARCH=$(ARCH) \
		-f $(AGENT_DIR)/Dockerfile \
		-t nebula-agent-builder:latest .
	@cid=$$(docker create nebula-agent-builder:latest); \
		docker cp $$cid:/usr/local/bin/nebula-agent \
			$(DIST)/nebula-agent-$(GOOS)-$(ARCH); \
		docker rm $$cid >/dev/null
	chmod +x $(DIST)/nebula-agent-$(GOOS)-$(ARCH)
	@echo "→ $(DIST)/nebula-agent-$(GOOS)-$(ARCH)"

# ─────────────────────────────────────────────
# Packaging tar.gz
# ─────────────────────────────────────────────
package-tar: probe-all agent-binary
	mkdir -p $(PKG_DIR)
	# Copie de l'UI dans le tarball pour distribution standalone
	cp ui/index.html $(DIST)/nebula-ui.html
	tar -czf $(PKG_DIR)/nebula-$(VERSION).tar.gz \
		-C $(DIST) \
		nebula-php82.so \
		nebula-php83.so \
		nebula-agent-$(GOOS)-$(ARCH) \
		nebula-ui.html
	@echo "→ $(PKG_DIR)/nebula-$(VERSION).tar.gz"

# ─────────────────────────────────────────────
# Packaging RPM
# Nécessite : rpmbuild (rpm-build sur CentOS/Fedora/RHEL)
#             fpm est une alternative si rpmbuild absent
# ─────────────────────────────────────────────
package-rpm: probe-all agent-binary
	mkdir -p $(PKG_DIR)
	@command -v rpmbuild >/dev/null 2>&1 || \
		{ echo "✗ rpmbuild introuvable. Installer rpm-build : sudo dnf install rpm-build"; exit 1; }

	# Préparer l'arborescence rpmbuild
	mkdir -p /tmp/nebula-rpm/{BUILD,RPMS,SOURCES,SPECS,SRPMS}
	mkdir -p /tmp/nebula-rpm/SOURCES/nebula-$(VERSION)

	# Copier les artefacts dans SOURCES
	cp $(DIST)/nebula-php82.so \
	   $(DIST)/nebula-php83.so \
	   $(DIST)/nebula-agent-$(GOOS)-$(ARCH) \
	   ui/index.html \
	   /tmp/nebula-rpm/SOURCES/nebula-$(VERSION)/

	# Renommer le binaire sans suffixe OS/ARCH dans le package
	mv /tmp/nebula-rpm/SOURCES/nebula-$(VERSION)/nebula-agent-$(GOOS)-$(ARCH) \
	   /tmp/nebula-rpm/SOURCES/nebula-$(VERSION)/nebula-agent

	# Archiver pour rpmbuild
	tar -czf /tmp/nebula-rpm/SOURCES/nebula-$(VERSION).tar.gz \
		-C /tmp/nebula-rpm/SOURCES nebula-$(VERSION)

	# Générer le .spec dynamiquement
	sed "s/__VERSION__/$(VERSION)/g; s/__ARCH__/$(ARCH)/g" \
		packaging/nebula.spec.tpl > /tmp/nebula-rpm/SPECS/nebula.spec

	rpmbuild --define "_topdir /tmp/nebula-rpm" \
		-bb /tmp/nebula-rpm/SPECS/nebula.spec

	# Rapatrier le RPM produit
	find /tmp/nebula-rpm/RPMS -name "*.rpm" -exec cp {} $(PKG_DIR)/ \;
	@echo "→ $(PKG_DIR)/nebula-$(VERSION)-1.x86_64.rpm (ou similaire)"

package: package-tar package-rpm

# ─────────────────────────────────────────────
# Dev local Docker
# ─────────────────────────────────────────────
dev-up:
	docker compose up --build -d agent php caddy
	@echo ""
	@echo "  App PHP   → http://localhost:8080"
	@echo "  UI        → http://localhost:8081"
	@echo "  API agent → http://localhost:8082/profile"
	@echo ""

dev-down:
	docker compose down

# ─────────────────────────────────────────────
clean:
	rm -rf $(DIST) $(PKG_DIR)
	rm -rf /tmp/nebula-rpm