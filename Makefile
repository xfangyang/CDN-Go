.PHONY: check build tools migrate-diff migrate-check test-integration

tools:
	./scripts/install-golangci-lint.sh
	./scripts/install-generation-tools.sh

check: tools
	./scripts/check.sh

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
	PATH="$(CURDIR)/bin:$$PATH" go -C backend test -tags=integration -p 1 -count=1 ./...
