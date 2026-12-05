# shipit-connect – Aufgaben für Entwickler. `make help` zeigt alles.
GO      ?= go
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unbekannt)
LDFLAGS := -X shipit-connect/internal/buildinfo.Version=$(VERSION) -X shipit-connect/internal/buildinfo.Commit=$(COMMIT)

.PHONY: help build test vet fmt-check addresses docs docs-verify docs-check wiki-dry check hooks clean

help: ## Diese Hilfe
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-14s %s\n", $$1, $$2}'

build: ## Server bauen (bin/shipitd)
	$(GO) build -ldflags "$(LDFLAGS)" -o bin/shipitd ./cmd/shipitd

test: ## Alle Tests (inkl. Ende-zu-Ende-Tests T17/T18 mit echter Programmdatei)
	$(GO) test ./...

vet: ## Statische Prüfung
	$(GO) vet ./...

fmt-check: ## Formatierung prüfen (gofmt)
	@out=$$(gofmt -l cmd internal tools); if [ -n "$$out" ]; then echo "Nicht formatiert:"; echo "$$out"; exit 1; fi

addresses: ## Adressregel prüfen (T16): keine festen IPs/Domains
	$(GO) run ./tools/check-addresses

docs: ## Erzeugte Handbuchteile und deploy/.env.example neu schreiben
	$(GO) run ./tools/gen-config-docs

docs-verify: ## Prüfen, ob erzeugte Dateien aktuell sind
	$(GO) run ./tools/gen-config-docs -verify

docs-check: ## Handbuch prüfen: Kopfdaten, Links, Stand, Client-Gliederung
	$(GO) run ./tools/docs-check

wiki-dry: ## Wiki-Spiegelung als Probelauf (Namen, Links) ohne zu schreiben
	$(GO) run ./tools/wiki-sync -dry-run -out . -repo-url https://repo.invalid

check: fmt-check vet test addresses docs-verify docs-check wiki-dry ## Alles, was auch die CI prüft
	@echo "make check: alles in Ordnung"

hooks: ## Git-Hooks einrichten (Handbuch-Abdeckung beim Commit)
	git config core.hooksPath tools/hooks
	@echo "Hooks aktiv: tools/hooks"

clean: ## Gebautes entfernen
	rm -rf bin dist
