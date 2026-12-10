.PHONY: all lint test

# The daemon ships in every herdr-tools release (tools/dist.mjs); herdr-tools
# lsp ensure runs it. Its language servers are LSP packages (packages.json).

all: lint test

node_modules: package-lock.json
	npm ci --no-audit --no-fund
	@touch node_modules

lint: node_modules
	@for f in src/*.mjs test/*.mjs test/fixtures/*.mjs; do node --check "$$f" || exit 1; done

test: node_modules
	node --test 'test/*.test.mjs'
