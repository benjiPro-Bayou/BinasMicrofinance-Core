# Everything a person or the automatic checks run. Needs Go, Node and Docker.
.PHONY: generate check-generated test test-backend test-frontend check images test-release test-vault test-message test-portal database-image test-live-recovery test-live-vault test-live-system

TEST_PORT ?= 55433
RELEASE ?= development

generate: ## makes the Go and TypeScript code from contracts/
	cp contracts/api/core.yaml backend/gen/coreapi/core.gen.yaml
	cd backend && go tool oapi-codegen -config gen/coreapi/config.yaml ../contracts/api/core.yaml
	cp contracts/api/client.yaml backend/gen/clientapi/client.gen.yaml
	cd backend && go tool oapi-codegen -config gen/clientapi/config.yaml ../contracts/api/client.yaml
	cp contracts/menus/menus.json backend/gen/menus/menus.json
	cp contracts/menus/menus.json frontend/packages/staff-web/src/menus/menus.gen.json
	node contracts/generate/statement-texts.mjs
	cd contracts/generate && npm ci --include=dev --no-audit --no-fund --silent
	contracts/generate/node_modules/.bin/openapi-typescript contracts/api/core.yaml -o frontend/packages/api-client/src/core.gen.ts
	contracts/generate/node_modules/.bin/openapi-typescript contracts/api/client.yaml -o frontend/packages/api-client/src/client.gen.ts

check-generated: generate ## fails when somebody forgot "make generate"
	git status --short -- backend/gen backend/client/internal/paper/words.json frontend/packages/api-client/src frontend/packages/staff-web/src/menus/menus.gen.json
	@test -z "$$(git status --porcelain -- backend/gen backend/client/internal/paper/words.json frontend/packages/api-client/src frontend/packages/staff-web/src/menus/menus.gen.json)" || \
		{ echo "run: make generate"; exit 1; }

check: ## format, common mistakes and the rules of the architecture
	gofmt -l backend
	@test -z "$$(gofmt -l backend)" || { echo "run: gofmt -w backend"; exit 1; }
	cd backend && go vet ./... && go run ./tools/checkcode

test: test-backend test-frontend

test-backend: ## on a real PostgreSQL, Vault and storage that live only for the test
	tests/servers.sh start $(TEST_PORT)
	tests/backend.sh $(TEST_PORT) $(PART); \
		result=$$?; tests/servers.sh stop $(TEST_PORT); exit $$result

test-frontend:
	cd frontend && npm run typecheck && npm test

images: ## binas-core, binas-message, binas-report, binas-partner, binas-client, binas-office-portal, binas-branch-portal and binas-online-portal, all :$(RELEASE)
	for program in core message report partner client; do \
		docker build -f deploy/docker/backend.Dockerfile $(BUILD_ARGS) --build-arg PROGRAM=$$program --build-arg RELEASE=$(RELEASE) \
			-t binas-$$program:$(RELEASE) backend || exit 1; done
	for portal in office branch online; do \
		docker build -f deploy/docker/portal.Dockerfile $(BUILD_ARGS) --build-arg PORTAL=$$portal --build-arg RELEASE=$(RELEASE) \
			-t binas-$$portal-portal:$(RELEASE) frontend || exit 1; done

# PART shares the browser tests between two machines; without it all of them run.
BROWSER_computer = --project=computer --project=app
BROWSER_phone = --project=phone

test-portal: ## the finished builds of the portals in a real browser, with the real core
	cd frontend && npm run build -w @binas/office-portal -w @binas/branch-portal -w @binas/online-portal -w @binas/client-app -w @binas/field-app
	tests/servers.sh start $(TEST_PORT)
	cd frontend && $$(../tests/servers.sh settings $(TEST_PORT)) npm run e2e -- $(BROWSER_$(PART)); \
		result=$$?; ../tests/servers.sh stop $(TEST_PORT); exit $$result

test-release: ## a good and two bad releases on real containers
	$(MAKE) images RELEASE=one
	$(MAKE) images RELEASE=two
	tests/end-to-end/release_test.sh

test-vault: ## the Vault closed, back and lost, on real containers
	$(MAKE) images RELEASE=one
	tests/end-to-end/vault_test.sh

test-message: ## the message, report, partner and client program next to the core, on real containers
	$(MAKE) images RELEASE=one
	$(MAKE) images RELEASE=two
	tests/end-to-end/message_test.sh

database-image: ## binas-database:$(RELEASE), for the live servers
	docker build -f deploy/docker/database.Dockerfile $(BUILD_ARGS) -t binas-database:$(RELEASE) deploy

# The live servers of both sites as containers. One of these at a time.
test-live-recovery: ## a database, a machine and a whole site lost, backups, the change of site
	$(MAKE) database-image RELEASE=test
	tests/end-to-end/live/recovery_test.sh

test-live-vault: ## three Vaults, five people with a part of the key
	$(MAKE) database-image RELEASE=test
	tests/end-to-end/live/vault_test.sh

test-live-system: ## everything together, with the monitoring, and a timed change of site
	$(MAKE) database-image RELEASE=test
	$(MAKE) images RELEASE=one
	tests/end-to-end/live/system_test.sh
