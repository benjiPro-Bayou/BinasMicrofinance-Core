# Everything a person or the automatic checks run. Needs Go, Node and Docker.
.PHONY: generate check-generated test test-backend test-frontend check images test-release

TEST_PORT ?= 55433
TEST_DATABASE = binas-test-$(TEST_PORT)
RELEASE ?= development

generate: ## makes the Go and TypeScript code from contracts/
	cp contracts/api/core.yaml backend/gen/coreapi/core.gen.yaml
	cd backend && go tool oapi-codegen -config gen/coreapi/config.yaml ../contracts/api/core.yaml
	cd contracts/generate && npm ci --include=dev --no-audit --no-fund --silent
	contracts/generate/node_modules/.bin/openapi-typescript contracts/api/core.yaml -o frontend/packages/api-client/src/core.gen.ts

check-generated: generate ## fails when somebody forgot "make generate"
	git status --short -- backend/gen frontend/packages/api-client/src
	@test -z "$$(git status --porcelain -- backend/gen frontend/packages/api-client/src)" || \
		{ echo "run: make generate"; exit 1; }

check: ## format, common mistakes and the rules of the architecture
	gofmt -l backend
	@test -z "$$(gofmt -l backend)" || { echo "run: gofmt -w backend"; exit 1; }
	cd backend && go vet ./... && go run ./tools/checkcode

test: test-backend test-frontend

test-backend: ## on a real PostgreSQL that lives only for the test
	docker run --rm -d --name $(TEST_DATABASE) -e POSTGRES_PASSWORD=test -p 127.0.0.1:$(TEST_PORT):5432 \
		--tmpfs /var/lib/postgresql postgres:19 -c max_connections=400 -c fsync=off
	for i in $$(seq 60); do docker exec $(TEST_DATABASE) pg_isready -q -h 127.0.0.1 && break; sleep 0.5; done
	cd backend && TEST_DATABASE_URL=postgres://postgres:test@127.0.0.1:$(TEST_PORT)/postgres go test -race ./...; \
		result=$$?; docker stop $(TEST_DATABASE); exit $$result

test-frontend:
	cd frontend && npm run typecheck && npm test

images: ## binas-core:$(RELEASE)
	docker build -f deploy/docker/core.Dockerfile $(BUILD_ARGS) --build-arg RELEASE=$(RELEASE) -t binas-core:$(RELEASE) backend

test-release: ## a good and two bad releases on real containers
	$(MAKE) images RELEASE=one
	$(MAKE) images RELEASE=two
	tests/end-to-end/release_test.sh
