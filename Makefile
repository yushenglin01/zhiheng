SHELL := /bin/sh
.DEFAULT_GOAL := help
.PHONY: analytics-test migration-test desktop-deps desktop-app desktop-all desktop-smoke codex-demo codex-demo-stop verify-dev office-test qa-check content-test desktop desktop-test extension-test developer-test workspace-test plan-test goal-test trigger-test team-test program-test database-test wiki-test thread-test library-test help deps ui fmt lint test build images release qa acceptance browser qa-stop questions load-test contracts restore-test smoke-release verify-source access-test upgrade-test ai-test studio-test flow-test knowledge-test preview preview-stop
help:
	@printf '%s\n' 'make deps     Download pinned development dependencies' \
	 'make test     Go vet/race, ESLint, typecheck and UI tests' \
	 'make desktop  Build the Linux amd64 desktop installer only' \
	 'make desktop-test  Exercise the installer with a throwaway profile' \
	 'make desktop-deps   Install the pinned desktop packaging tools' \
	 'make desktop-app    Build a macOS or Windows app on the current host' \
	 'make desktop-all    Build macOS arm64, macOS x64 and Windows x64 on a Mac' \
	 'make desktop-smoke  Exercise the packaged app with synthetic servers' \
	 'make codex-demo     Run an isolated demo with a signed-in Codex CLI' \
	 'make codex-demo-stop  Stop the separate Codex demo and its worker' \
	 'make build    Build the web UI, platform and Rill for Linux amd64' \
	 'make images   Prepare all three amd64 images on the build host' \
	 'make preview  Open a separate local demo using installed images (localhost:8725)' \
	 'make preview-stop  Stop the demo without deleting data' \
	 'make qa       Start a separate, synthetic amd64 Compose instance' \
	 'make qa-check  Run the synthetic amd64 regression suite with local images' \
	 'make acceptance  Run the API test suite against that fixture' \
	 'make access-test  Check role, data scope and revocation against the demo' \
	 'make ai-test    Exercise digital employees, approval and isolation' \
	 'make studio-test  Exercise skills, profiles and employee templates' \
	 'make flow-test   Verify team reports, exports, approval and recovery' \
	 'make knowledge-test  Verify personal memory and scoped citations' \
	 'make library-test thread-test wiki-test  Employee, session, citation and knowledge tests' \
	 'make program-test team-test trigger-test goal-test plan-test  Orchestration tests' \
	 'make workspace-test developer-test  Tenant, personal token and API isolation' \
	 'make extension-test  Sandbox, signed messages and embedded browser grants' \
	 'make analytics-test  Verify history, data freshness and follow-up with real Rill' \
	 'make migration-test  Migrate isolated historical schemas and restart the app' \
	 'make database-test  Real MySQL, MariaDB and ClickHouse in a temporary stack' \
	 'make content-test  Editorial review, scheduling, access and version checks' \
	 'make upgrade-test  Upgrade and recover disposable 1.0 to 1.3 databases' \
	 'make browser  Exercise the same fixture with Playwright' \
	 'make office-test  Optional local Office readers after make browser' \
	 'make questions   Check Chinese prompts against the decimal CSV oracle' \
	 'make load-test   Measure local synthetic query, ask and home workloads' \
	 'make contracts   Verify isolated OIDC, model and knowledge providers' \
	 'make restore-test  Exercise isolated backup and recovery' \
	 'make smoke-release  Test a clean installation from the offline package' \
	 'make verify-dev  Rebuild app and run tests offline in a fresh temporary directory' \
	 'make verify-source  Rebuild the released source using cached dependencies' \
	 'make qa-stop  Stop the fixture, retaining data for inspection' \
	 'make release  Verify and package one offline linux-amd64 archive'
deps:
	go mod download
	cd web && npm ci
ui:
	cd web && npm run build
fmt:
	gofmt -w cmd internal
	cd web && npm run format
lint:
	go vet -tags nomsgpack ./...
	cd web && npm run lint && npm run typecheck
test: lint
	go test -race -count=1 -cover -tags nomsgpack ./...
	cd web && npm test
	node --test scripts/tool-worker/worker.test.mjs desktop/tests/policy.test.cjs
	python3 -m unittest discover -s scripts/codex-demo
desktop-deps:
	cd desktop && npm ci --ignore-scripts
desktop-app: ui
	node desktop/scripts/build.cjs $(DESKTOP_TARGET)
desktop-all: ui
	node desktop/scripts/build.cjs darwin-arm64 darwin-amd64 windows-amd64
desktop-smoke:
	node desktop/tests/smoke.cjs
CODEX_DEMO_PORT ?= 8722
codex-demo: ui
	python3 scripts/codex-demo/demo.py start --port $(CODEX_DEMO_PORT)
codex-demo-stop:
	python3 scripts/codex-demo/demo.py stop --port $(CODEX_DEMO_PORT)
desktop: ui
	mkdir -p bin/linux_amd64
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags nomsgpack -trimpath -buildvcs=auto -ldflags="-s -w" -o bin/linux_amd64/zhiheng-desktop ./cmd/desktop
desktop-test: ui
	python3 scripts/qa_desktop.py
build: ui
	sh scripts/build.sh amd64
images: ui
	sh scripts/images.sh amd64
release: test images
	python3 scripts/release.py
preview:
	python3 scripts/preview.py start
preview-stop:
	python3 scripts/preview.py stop
# Run in a fresh checkout with prepared images. The suites share a synthetic
# PostgreSQL/Rill instance. Preserve ordering even when invoked with -j.
qa-check:
	$(MAKE) qa
	$(MAKE) load-test
	$(MAKE) contracts
	$(MAKE) acceptance
	$(MAKE) access-test
	$(MAKE) ai-test
	$(MAKE) studio-test
	$(MAKE) flow-test
	$(MAKE) knowledge-test
	$(MAKE) questions
	$(MAKE) library-test
	$(MAKE) thread-test
	$(MAKE) wiki-test
	$(MAKE) program-test
	$(MAKE) team-test
	$(MAKE) trigger-test
	$(MAKE) goal-test
	$(MAKE) plan-test
	$(MAKE) workspace-test
	$(MAKE) developer-test
	$(MAKE) extension-test
	$(MAKE) database-test
	$(MAKE) analytics-test
	$(MAKE) migration-test
	$(MAKE) desktop-test
	$(MAKE) content-test
	$(MAKE) browser
	$(MAKE) restore-test
qa:
	python3 scripts/qa.py start amd64
acceptance:
	ZH_QA_ARCH=amd64 python3 -u scripts/acceptance.py
access-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_access.py
ai-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_ai.py
thread-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_threads.py
library-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_library.py
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_market.py
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_metering.py
content-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_content.py
studio-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_studio.py
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_operations.py
flow-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_flows.py
extension-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_extensions.py
developer-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_developer.py
workspace-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_spaces.py
plan-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_plans.py
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_cooperation.py
goal-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_goals.py
trigger-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_events.py
team-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_teams.py
program-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_program.py
analytics-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_analytics.py
migration-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_migration_history.py
database-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_databases.py
wiki-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_wiki.py
knowledge-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_knowledge.py
upgrade-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_upgrade.py 1.0.0
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_upgrade.py 1.1.0
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_upgrade.py 1.2.0
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_upgrade.py 1.3.0
browser:
	cd web && ZH_TEST_URL=http://127.0.0.1:8714 npm run e2e

office-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_office.py
questions:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_questions.py
load-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_load.py
contracts:
	python3 -u scripts/qa_enterprise.py
restore-test:
	ZH_QA_ARCH=amd64 python3 -u scripts/qa_restore.py
verify-dev:
	python3 -B -u scripts/qa_source.py --worktree
verify-source:
	python3 -u scripts/qa_source.py
smoke-release:
	python3 -u scripts/qa_release.py
qa-stop:
	python3 scripts/qa.py stop amd64
