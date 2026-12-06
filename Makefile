# OpenSpeakeasy – Aufgaben für Entwickler. `make help` zeigt alles.
GO      ?= go
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unbekannt)
LDFLAGS := -X openspeakeasy/internal/buildinfo.Version=$(VERSION) -X openspeakeasy/internal/buildinfo.Commit=$(COMMIT)

.PHONY: help web web-test e2e db build test vet fmt-check addresses thirdparty docs docs-verify docs-check wiki-dry check hooks clean archiv-test

help: ## Diese Hilfe
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-14s %s\n", $$1, $$2}'

web: ## Weboberfläche bauen (clients/web -> internal/webui/dist, wird ins Programm eingebettet)
	cd clients/web && npm ci && npm run build
	@touch internal/webui/dist/.gitkeep

web-test: ## Unit-Tests der Weboberfläche (Vitest)
	cd clients/web && npm ci && npm test

db: ## Private Test-Datenbank starten (tools/devdb), falls SPEAKEASY_TEST_DATABASE_URL nicht gesetzt ist
	@if [ -z "$$SPEAKEASY_TEST_DATABASE_URL" ]; then tools/devdb/devdb.sh start >/dev/null; fi

e2e: web build db ## Ende-zu-Ende-Tests im echten Browser (Playwright) gegen Programm und Datenbank
	cd clients/web && SPEAKEASY_TEST_DATABASE_URL=$${SPEAKEASY_TEST_DATABASE_URL:-$$(../../tools/devdb/devdb.sh url)} npm exec -- playwright test

build: ## Server bauen (bin/speakeasyd)
	$(GO) build -ldflags "$(LDFLAGS)" -o bin/speakeasyd ./cmd/speakeasyd

test: db ## Alle Go-Tests (inkl. Ende-zu-Ende-Tests T17/T18 mit echter Programmdatei und Datenbank)
	SPEAKEASY_TEST_DATABASE_URL=$${SPEAKEASY_TEST_DATABASE_URL:-$$(tools/devdb/devdb.sh url)} $(GO) test ./...

vet: ## Statische Prüfung
	$(GO) vet ./...

fmt-check: ## Formatierung prüfen (gofmt)
	@out=$$(gofmt -l cmd internal tools); if [ -n "$$out" ]; then echo "Nicht formatiert:"; echo "$$out"; exit 1; fi

addresses: web ## Adressregel prüfen (T16, T18): keine festen IPs/Domains, auch nicht im gebauten Web-Client
	$(GO) run ./tools/check-addresses -build internal/webui/dist

thirdparty: ## Abhängigkeiten prüfen (T15): THIRD_PARTY.md nennt jedes Modul und jedes Paket
	$(GO) run ./tools/check-thirdparty

docs: ## Erzeugte Handbuchteile und deploy/.env.example neu schreiben
	$(GO) run ./tools/gen-config-docs

docs-verify: ## Prüfen, ob erzeugte Dateien aktuell sind
	$(GO) run ./tools/gen-config-docs -verify

docs-check: ## Handbuch prüfen: Kopfdaten, Links, Stand, Client-Gliederung
	$(GO) run ./tools/docs-check

wiki-dry: ## Wiki-Spiegelung als Probelauf (Namen, Links) ohne zu schreiben
	$(GO) run ./tools/wiki-sync -dry-run -out . -repo-url https://repo.invalid

check: fmt-check vet test web-test e2e addresses thirdparty docs-verify docs-check wiki-dry ## Alles, was auch die CI prüft
	@echo "make check: alles in Ordnung"

# Nicht Teil von "check": braucht /usr/lib/postgresql (nicht überall vorhanden, nur als Ersatz für das
# in der CI übersetzte Archiv-PostgreSQL) und baut dabei ein rund 35-MB-Archiv. Die CI ruft es in ihrem
# eigenen Archiv-Ablauf auf (nach dem Übersetzen des echten PostgreSQL).
archiv-test: build ## Linux-Archiv testen (pack/install/uninstall, ADR 0011 Scheibe 4); NICHT Teil von check (braucht /usr/lib/postgresql)
	deploy/archiv/tests/archiv.sh

hooks: ## Git-Hooks einrichten (Handbuch-Abdeckung beim Commit)
	git config core.hooksPath tools/hooks
	@echo "Hooks aktiv: tools/hooks"

clean: ## Gebautes entfernen
	rm -rf bin dist
