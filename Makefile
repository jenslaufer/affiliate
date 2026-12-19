.PHONY: gen lint test e2e check

gen:
	cp api/openapi.yaml backend/internal/api/openapi.yaml
	cd backend && go generate ./internal/api/
	cd frontend && npx openapi-typescript ../api/openapi.yaml -o src/api/schema.d.ts

lint:
	npx -y @redocly/cli@latest lint api/openapi.yaml
	cd backend && go vet ./...

test:
	cd backend && go test ./...
	if [ -f snippet/package.json ]; then cd snippet && npm test; fi
	cd frontend && npm test
	node --test tools/*.test.mjs

check: gen lint test
	git diff --exit-code -- backend/internal/api frontend/src/api/schema.d.ts

# Browser tests; need Chromium (npx playwright install chromium). Not part of `test`.
e2e:
	cd frontend && npm run e2e
