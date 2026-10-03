.PHONY: check tools

tools:
	./scripts/install-golangci-lint.sh
	./scripts/install-generation-tools.sh

check: tools
	./scripts/check.sh
