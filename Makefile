.PHONY: release versions-check check check-full edge-build edge-check waf-eval bench-check es-check build tools migrate-diff migrate-check test-integration

tools:
	./scripts/install-golangci-lint.sh
	./scripts/install-generation-tools.sh

versions-check:
	./scripts/check-versions.sh

check: tools
	./scripts/check.sh

check-full:
	./scripts/check-full.sh

edge-build:
	python3 edge/build/runtime.py

edge-check:
	./scripts/check-edge.sh

# M7-11: detection and false-positive rates of the WAF on edge/test/waf-corpus.
waf-eval:
	./scripts/waf-eval.sh --check

bench-check:
	./edge/bench/check-syntax.sh

es-check:
	./scripts/check-es-probe.sh

# Build the three delivery binaries, including the independent Linux Agent.
build:
	./scripts/build.sh

# M9-05 / §15.7: check, build, package, sign and scan a trial release.
# See scripts/release.sh for the environment it needs: make release VERSION=x.y.z
release:
	./scripts/release.sh

# Generate a new migration in a disposable development database.
SERVICE ?= admin
migrate-diff:
	./scripts/generate-migration.sh --service "$(SERVICE)" "$(NAME)"

# Replay committed migrations and compare them with current Ent models.
migrate-check:
	./scripts/generate-migration.sh --service admin --check
	./scripts/generate-migration.sh --service license --check

test-integration: tools build
	PATH="$(CURDIR)/bin:$$PATH" ./scripts/check-integration.sh
