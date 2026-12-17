# Régie — tâches de développement. Voir CLAUDE.md et docs/.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.0.0-dev)
MODULES  = proto server agent tools
CONFIG   = deploy/dev/regie.dev.yaml

.PHONY: all gen web build lint test run sim release

all: lint test build

## gen : régénère l'import des fonctionnalités serveur (internal/features/all)
gen:
	go run ./tools/genfeatures

## web : construit la console (embarquée dans le binaire serveur)
web:
	cd web && npm run build

## build : console + serveur + agent pour la plateforme courante, dans bin/
build: web
	cd server && go build -o ../bin/regie-server ./cmd/regie-server
	cd agent && go build -o ../bin/regie-agent ./cmd/regie-agent

## lint : gofmt, go vet (agent pour les 3 OS), typage TypeScript
lint:
	@test -z "$$(gofmt -l $(MODULES))" || (gofmt -l $(MODULES); echo "gofmt à appliquer"; exit 1)
	for m in $(MODULES); do (cd $$m && go vet ./...) || exit 1; done
	cd agent && for os in windows linux darwin; do GOOS=$$os go vet ./... || exit 1; done
	cd web && npx tsc -p tsconfig.json --noEmit

## test : tests Go de tous les modules
test:
	for m in $(MODULES); do (cd $$m && go test ./...) || exit 1; done

## run : serveur de développement (console http://localhost:8080)
run: build
	./bin/regie-server -config $(CONFIG) serve

## sim : agents simulés contre le serveur local (TOKEN=jeton d'enrôlement, N=200)
N ?= 200
sim:
	go run ./tools/agentsim -server https://localhost:8443 -token "$(TOKEN)" -n $(N)

## release : archives d'installation Linux dans dist/
release:
	scripts/release.sh $(VERSION)
