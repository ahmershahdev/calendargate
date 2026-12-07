SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c
GO ?= go
LOCALBIN ?= $(CURDIR)/bin
CONTROLLER_GEN ?= $(LOCALBIN)/controller-gen$(shell $(GO) env GOEXE)
SETUP_ENVTEST ?= $(LOCALBIN)/setup-envtest$(shell $(GO) env GOEXE)
KUSTOMIZE ?= $(LOCALBIN)/kustomize$(shell $(GO) env GOEXE)
ENVTEST_K8S_VERSION ?= 1.37.0
IMG ?= ghcr.io/ahmershahdev/calendargate:v0.1.0
CHART := charts/calendargate

.PHONY: all manifests generate fmt vet lint test build run docker-build install deploy test-e2e build-installer
all: build

manifests: $(CONTROLLER_GEN)
	"$(CONTROLLER_GEN)" rbac:roleName=manager-role crd webhook paths="./api/v1alpha1;./internal/controller;./internal/webhook/v1alpha1" output:crd:artifacts:config=config/crd/bases
	mkdir -p $(CHART)/crds $(CHART)/files
	cp config/crd/bases/*.yaml $(CHART)/crds/
	cp config/rbac/role.yaml $(CHART)/files/
	cp config/webhook/manifests.yaml $(CHART)/files/webhook.yaml

generate: $(CONTROLLER_GEN)
	"$(CONTROLLER_GEN)" object paths="./api/v1alpha1"

fmt:
	$(GO) fmt ./...

vet:
	$(GO) vet ./...

lint: vet
	@test -z "$$(gofmt -l api cmd internal)" || { gofmt -l api cmd internal; exit 1; }
	node --check web/preview.mjs
	node --check web/serve.mjs
	node --check web/http.mjs

test: manifests generate $(if $(KUBEBUILDER_ASSETS),,$(SETUP_ENVTEST))
	@assets="$${KUBEBUILDER_ASSETS:-}"; \
	if [ -z "$$assets" ]; then assets="$$( "$(SETUP_ENVTEST)" use $(ENVTEST_K8S_VERSION) -p path )" || exit 1; fi; \
	KUBEBUILDER_ASSETS="$$assets" $(GO) test -count=1 ./...
	node --test web/*.test.mjs

.PHONY: coverage-web
coverage-web:
	node --experimental-test-coverage --test --test-coverage-include=web/http.mjs --test-coverage-include=web/preview.mjs web/*.test.mjs

build: generate
	$(GO) build -o "$(LOCALBIN)/manager$(shell $(GO) env GOEXE)" ./cmd

run: generate
	$(GO) run ./cmd $(ARGS)

docker-build:
	docker build -t "$(IMG)" .

install: manifests
	kubectl apply -k config/crd

deploy: build-installer
	kubectl apply -f dist/install.yaml

build-installer: manifests $(KUSTOMIZE)
	mkdir -p dist
	"$(KUSTOMIZE)" build config/default | sed "s|image: ghcr.io/ahmershahdev/calendargate:v0.1.0|image: $(IMG)|" > dist/install.yaml

test-e2e: IMG := calendargate:e2e
test-e2e:
	IMG="$(IMG)" bash test/e2e/kind.sh

$(CONTROLLER_GEN):
	mkdir -p "$(LOCALBIN)"
	GOBIN="$(LOCALBIN)" $(GO) install sigs.k8s.io/controller-tools/cmd/controller-gen@v0.22.0

$(SETUP_ENVTEST):
	mkdir -p "$(LOCALBIN)"
	GOBIN="$(LOCALBIN)" $(GO) install sigs.k8s.io/controller-runtime/tools/setup-envtest@v0.25.3

$(KUSTOMIZE):
	mkdir -p "$(LOCALBIN)"
	GOBIN="$(LOCALBIN)" $(GO) install sigs.k8s.io/kustomize/kustomize/v5@v5.8.1
