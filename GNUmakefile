# Everything runs in containers: the host needs only docker (or podman) and make.

ENGINE ?= $(shell command -v docker 2>/dev/null || command -v podman 2>/dev/null)
ifeq ($(ENGINE),)
$(error neither docker nor podman found in PATH)
endif

VERSION ?= 5.2.0
# platforms of make mirror
PLATFORMS ?= linux_amd64 linux_arm64 darwin_arm64

GO_IMAGE ?= docker.io/library/golang:1.27
TERRAFORM_IMAGE ?= docker.io/hashicorp/terraform:1.17.3
TOFU_IMAGE ?= ghcr.io/opentofu/opentofu:1.13.13

GOFLAGS ?= -buildvcs=false

# The caches: a named volume, or .cache/ with docker on Linux, where the container
# runs as the user of the host and could not write to the volume.
CACHE ?= terraform-provider-ovirt-go-cache
ifneq ($(findstring docker,$(ENGINE)),)
ifeq ($(shell uname -s),Linux)
USER_FLAGS := --user $(shell id -u):$(shell id -g)
CACHE := $(CURDIR)/.cache
$(shell mkdir -p $(CACHE))
endif
endif

comma := ,
# $(call go,<more flags of the container>) <command>
go = $(ENGINE) run --rm $(USER_FLAGS) -v $(CURDIR):/work:z -v $(CACHE):/cache -w /work -e HOME=/tmp \
	-e GOCACHE=/cache/build -e GOMODCACHE=/cache/mod -e "GOFLAGS=$(GOFLAGS)" $(1) $(GO_IMAGE)
# $(call cli,<image>) <script> <arguments>
cli = $(ENGINE) run --rm -v $(CURDIR):/work:ro,z --entrypoint sh $(1)

.DEFAULT_GOAL := help
.PHONY: help check lint fmt test test-examples testacc build mirror vendor

help:
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | sed 's/:.*## /\t/' | column -t -s "$$(printf '\t')"

check: lint test test-examples ## All checks that need no engine, as CI runs them

lint: ## gofmt and go vet
	$(call go) sh -euc 'files=$$(gofmt -l main.go internal ovirt); \
		[ -z "$$files" ] || { echo "run make fmt:" $$files >&2; exit 1; }; go vet ./...'

fmt: ## Format the code
	$(call go) gofmt -w main.go internal ovirt

test: ## Unit tests with the race detector
	$(call go) go test -race ./...

test-examples: mirror ## Validate examples/ with Terraform and OpenTofu
	$(call cli,$(TERRAFORM_IMAGE)) /work/examples/validate.sh terraform
	$(call cli,$(TOFU_IMAGE)) /work/examples/validate.sh tofu

# The tests run in the image of the CLI they check, CLI=tofu takes OpenTofu.
CLI ?= terraform
CLI_IMAGE = $(if $(filter tofu,$(CLI)),$(TOFU_IMAGE),$(TERRAFORM_IMAGE))
TESTACC_ENV := TF_ACC=1 TF_ACC_TERRAFORM_PATH=/bin/$(CLI)
ifeq ($(CLI),tofu)
TESTACC_ENV := TF_ACC=1 TF_ACC_TERRAFORM_PATH=/usr/local/bin/tofu TF_ACC_PROVIDER_HOST=registry.opentofu.org
endif
TESTACC_PASS := OVIRT_URL OVIRT_USERNAME OVIRT_PASSWORD OVIRT_INSECURE OVIRT_CA_BUNDLE \
	$(filter OVIRT_TEST_%,$(.VARIABLES))

testacc: ## Acceptance tests: they create and remove objects in the engine of OVIRT_URL
	$(call go,-e CGO_ENABLED=0) go test -c -o dist/acceptance.test ./ovirt
	$(ENGINE) run --rm $(ENGINE_ARGS) -v $(CURDIR)/dist:/dist:ro,z -w /tmp $(TESTACC_ENV:%=-e %) $(TESTACC_PASS:%=-e %) \
		$(if $(OVIRT_CAFILE),-v $(abspath $(OVIRT_CAFILE)):/ca.pem:ro$(comma)z -e OVIRT_CAFILE=/ca.pem) \
		--entrypoint /dist/acceptance.test $(CLI_IMAGE) -test.v -test.run '$(or $(RUN),^TestAcc)' -test.timeout 180m

build: ## Provider for the platform of the container in dist/
	$(call go,-e CGO_ENABLED=0) go build -trimpath -ldflags '-s -w' -o dist/terraform-provider-ovirt .

mirror: ## Plugin directory of Terraform and OpenTofu in dist/mirror (PLATFORMS, VERSION)
	$(call go,-e CGO_ENABLED=0) sh -euc 'for p in $(PLATFORMS); do \
		for host in registry.terraform.io registry.opentofu.org; do \
			GOOS=$${p%_*} GOARCH=$${p#*_} go build -trimpath -ldflags "-s -w" \
				-o dist/mirror/$$host/ride7thus/ovirt/$(VERSION)/$$p/terraform-provider-ovirt_v$(VERSION) .; \
		done; done'

vendor: ## Tidy go.mod and refresh vendor/: GH_TOKEN=$(gh auth token) make vendor
	$(call go,-e GH_TOKEN -e GOPRIVATE=github.com/Ride7Thus) sh -euc '[ -z "$${GH_TOKEN:-}" ] || \
		git config --global url."https://x-access-token:$$GH_TOKEN@github.com/Ride7Thus/".insteadOf \
			https://github.com/Ride7Thus/; go mod tidy; go mod vendor'
