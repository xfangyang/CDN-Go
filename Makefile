.PHONY: versions-check check check-full edge-build edge-check bench-check es-check build tools migrate-diff migrate-check test-integration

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

bench-check:
	./edge/bench/check-syntax.sh

es-check:
	./scripts/check-es-probe.sh

# Build both delivery binaries with their complete production portals.
build:
	./scripts/build.sh

# Generate a new migration in a disposable development database.
migrate-diff:
	./scripts/generate-migration.sh "$(NAME)"

# Replay committed migrations and compare them with current Ent models.
migrate-check:
	./scripts/generate-migration.sh --check

test-integration: tools build
	PATH="$(CURDIR)/bin:$$PATH" ./scripts/check-integration.sh
