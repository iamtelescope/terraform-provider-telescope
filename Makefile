STAND        := docker compose -f testing/stand/compose.yaml
STAND_DIR    := .stand
KEY_FILE     := $(STAND_DIR)/encryption-key
TOKEN_FILE   := $(STAND_DIR)/token
STAND_SERVER := http://localhost:39898
WITH_KEY      = TELESCOPE_ENCRYPTION_KEY="$$(cat $(KEY_FILE))"

.PHONY: build test vet fmt testacc stand-up stand-down stand-logs docs validate-examples

build:
	go build -o bin/terraform-provider-telescope .

test:
	go test -count=1 ./...

vet:
	go vet ./...

fmt:
	gofmt -w .
	terraform fmt -recursive examples

testacc:
	@test -s $(TOKEN_FILE) || (echo "No stand: run make stand-up first" >&2; exit 1)
	TF_ACC=1 TELESCOPE_SERVER=$(STAND_SERVER) TELESCOPE_TOKEN="$$(cat $(TOKEN_FILE))" go test -count=1 -timeout 30m $(TESTARGS) ./...

stand-up:
	mkdir -p $(STAND_DIR)
	test -s $(KEY_FILE) || openssl rand -base64 32 > $(KEY_FILE)
	$(WITH_KEY) $(STAND) up -d --wait postgres
	$(WITH_KEY) $(STAND) run --rm --no-deps telescope migrate up
	$(WITH_KEY) $(STAND) up -d telescope
	@for i in $$(seq 60); do curl -fsS -o /dev/null $(STAND_SERVER)/.well-known/oauth-protected-resource/grpc && exit 0; sleep 1; done; echo "Telescope did not start: make stand-logs" >&2; exit 1
	$(WITH_KEY) $(STAND) run --rm --no-deps telescope service-account token terraform-acc --role tlsc-admin > $(TOKEN_FILE)
	@echo "Telescope is at $(STAND_SERVER); the token of service account terraform-acc is in $(TOKEN_FILE)"

stand-down:
	$(WITH_KEY) $(STAND) down -v
	rm -rf $(STAND_DIR)

stand-logs:
	$(WITH_KEY) $(STAND) logs telescope

validate-examples:
	testing/validate-examples.sh

docs:
	go generate ./...
