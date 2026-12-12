# paylens Plan 1 — Foundation & Synchronous Money Flow

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A runnable Go monorepo where `make up && make smoke` proves the full synchronous money flow — register → login → topup → merchant creates order → user pays → merchant queries — across api-gateway, user-svc, payment-svc and wallet-svc on MySQL, with every service already exposing Prometheus `/metrics`, OTel tracing hooks and trace-aware JSON logs.

**Architecture:** One Go module (`paylens`). Shared runtime glue lives in `internal/platform/*` (config, telemetry, HTTP/gRPC servers with RED metrics, MySQL, graceful runner, error reasons, MAC signing, JWT). Each service is `internal/<svc>` (domain + store + gRPC adapter) plus a thin `cmd/<svc>/main.go`. Services talk gRPC; only api-gateway speaks HTTP (Gin) to the outside. Everything runs via `deploy/docker-compose.yml`.

**Tech Stack:** Go 1.27, Gin, grpc-go, buf, MySQL 8.4, `database/sql` + go-sql-driver/mysql + otelsql, prometheus/client_golang, go-grpc-middleware prometheus provider, OpenTelemetry Go SDK (traces + logs via otelslog), golang-jwt/jwt v5 (EdDSA), bcrypt, caarlos0/env, docker-compose (standalone) on colima.

**Spec:** `docs/.superpower/specs/2026-12-11-paylens-bootstrap-design.md`

**Series:** Plan 1 of 3. Plan 2 (Kafka, RabbitMQ, notification-svc, merchant-mock, OTel Collector, Prometheus, Tempo, Loki, Grafana, exporters) and Plan 3 (rules + promtool tests, Alertmanager, dashboards, k6, README/roadmap, DoD) are written after this plan is executed, against the real code.

## Global Constraints

- **Commits:** one commit per **phase**, made at the end of the gate (after review fixes, before the user review stop), always through the `git-commit` skill. Do not split a phase into smaller commits.
  - Stage only that phase's files (`git add <paths>`, never `git add -A`).
  - Use a Conventional Commit message whose scope names the area changed, e.g. `feat(platform): …` for Phase B, `feat(wallet): …` for Phase C.
  - **Never add a `Co-Authored-By` (or any AI attribution) trailer.**
  - Review fixes are part of the phase commit. Never amend or rewrite history unless the user asks.
- **Clean architecture layout** for every service. Dependencies point inward only.
  - `internal/<svc>/domain`: entities, value objects, pure business rules, domain errors. Imports no framework, no SQL, no gRPC.
  - `internal/<svc>/usecase`: application services, plus the ports they need (repository and client interfaces) declared here.
  - `internal/<svc>/adapter/{grpc,mysql,<dep>client}`: inbound and outbound adapters that implement or call the ports.
  - `cmd/<svc>/main.go` is the composition root and the only place adapters are wired.
  - `internal/platform/*` holds shared infrastructure libraries.
  - Tasks 9–13 are written in this layout.
  - api-gateway owns no business rules, so it has only `internal/gateway/adapter/rest` (inbound HTTP) and `internal/gateway/adapter/prom`.
- **Comments:** do not over-comment.
  - Give each exported function a short doc comment saying what it does.
  - Comment only logic that is genuinely non-obvious: locking order, idempotency, retry-on-duplicate, MySQL SET evaluation order, timing equalisation.
  - Never comment what the code already says.
  - When code changes, rewrite its comment to match. Do not keep the old one, and do not append notes about history.
  - The comments in this plan's snippets are allowed, not required: trim them to these rules while implementing.
- Go: `go 1.27` directive + `toolchain go1.27.5` in go.mod; module path `paylens`. Docker build image `golang:1.27`.
- Compose: always `docker-compose -f deploy/docker-compose.yml -p paylens` (standalone binary; there is no `docker compose` plugin on this machine). Use the Makefile targets.
- Inside containers every Go service listens on HTTP `:8080` (admin: `/metrics`, `/healthz`, `/readyz`; for api-gateway also the public API) and gRPC services on `:9090`.
- Databases: `paylens_user`, `paylens_payment`, `paylens_wallet`; DSN always ends with `?parseTime=true&loc=UTC`. User `paylens` / password `paylens` (local only).
- Money is `int64` VND. Never float.
- Metric names: unit suffix (`_seconds`, `_total`, `_vnd_total`), business metrics prefixed `paylens_`. Labels must be bounded: never put ids (user_id, order_token, app_trans_id, phone, ref) in labels. `app_id` is allowed only for apps that exist.
- Cross-service error contract: `internal/platform/apierr` reasons inside gRPC `ErrorInfo`. The gateway maps reasons → HTTP status + `return_code` (1 success / 2 fail / 3 processing) + `sub_return_code`.
- Public JSON envelope: `{"return_code":int,"sub_return_code":int,"return_message":string,"data":object?}`.
- No ORM; schema via `deploy/mysql/init/*.sql`.
- Keep it simple: no speculative abstractions, remove anything unused before a task is done.

## File Map

```
go.mod, go.sum, Makefile, .gitignore, .dockerignore, Dockerfile, README.md
buf.yaml, buf.gen.yaml
proto/paylens/{user,wallet,payment}/v1/*.proto
gen/paylens/{user,wallet,payment}/v1/*.pb.go            (generated, committed)
tools/devkeys/main.go                                   (writes dev JWT keypair)
internal/platform/
  apierr/     reasons + gRPC status helpers
  sign/       merchant MAC (HMAC-SHA256)
  authjwt/    Ed25519 JWT issue/verify + keypair generation
  obs/        telemetry setup, trace-aware slog, admin handler, exemplars
  obs/obstest metric lookup helper for tests
  config/     env loading + common fields
  httpx/      Gin engine with otelgin + RED metrics
  grpcx/      gRPC server/dialer with prom metrics + otelgrpc + health
  mysqlx/     open DB with otelsql + pool metrics; duplicate-key check
  runner/     run components with graceful shutdown
internal/<svc>/domain/      entities + pure rules (wallet, user, payment)
internal/<svc>/usecase/     application services + ports
internal/<svc>/adapter/     grpc (inbound), mysql, prom, walletclient (outbound)
internal/gateway/adapter/   rest (routes, auth, response mapping), prom
cmd/{wallet-svc,user-svc,payment-svc,api-gateway}/main.go
deploy/docker-compose.yml
deploy/mysql/init/{01-schema.sql,02-seed.sql}
deploy/dev-keys/{jwt_private.pem,jwt_public.pem}   (generated by make up, git-ignored)
deploy/dev-keys/README.md
scripts/smoke.sh
```

## Phases & Quality Gates

The 14 tasks run in 5 phases. Each phase ends with something that can be checked on its own. **Do not start a phase until the previous phase's gate has passed and the user has approved it.**

| Phase | Tasks | Deliverable |
|---|---|---|
| A — Skeleton & contracts | 1–2 | Repo builds; protos lint and generate |
| B — Platform libraries | 3–7 | `internal/platform/*` complete with unit tests |
| C — Ledger | 8–10 | MySQL running; wallet-svc correct under concurrency |
| D — Domain services | 11–12 | user-svc and payment-svc on top of wallet |
| E — Edge & end-to-end | 13–14 | api-gateway, containers, `make smoke` green |

**Every gate runs these steps in order:**

1. **Automated checks:** run the phase's commands below. Every one must pass, and you must paste its real output. Do not paraphrase it.
2. **Code review:** run superpowers:requesting-code-review over the phase's diff, checking it against the spec and the Global Constraints. Fix every Critical and Important finding, then re-run step 1.
3. **Hygiene:**
   - `gofmt -l .` and `go vet ./...` print nothing.
   - `go mod tidy` leaves no diff.
   - Remove dead code, unused helpers and stray TODOs.
   - `git status` shows only files in the File Map.
4. **Phase commit:** one commit for the whole phase via the `git-commit` skill (scope per Global Constraints, no Co-Authored-By).
5. **User review stop:** report what was built, the gate output, review findings and how each was resolved, and any deviations from the plan. Then wait.

**Phase-specific checks:**

- **Gate A:**
  - `buf lint`
  - `make proto`, then `git status gen/` shows only the generated files
  - `go build ./...`
- **Gate B:**
  - `go test -race ./internal/platform/...`
  - The test vectors for MAC and JWT pass unchanged.
  - The grpcx bufconn test sees `grpc_server_handled_total` and `grpc_client_handled_total`.
- **Gate C:**
  - `make up-infra`
  - `make test-integration`: the 120-concurrent-pay test gives exactly 100 ok / 20 insufficient, and the ledger sums to 0. Run it 3 times; it must pass every time.
  - `go run ./cmd/wallet-svc`, then call `buf curl` for OpenAccount, Topup and GetBalance.
  - `curl :18083/metrics` shows `paylens_ledger_imbalance 0`.
- **Gate D:**
  - `go test -race ./internal/user/... ./internal/payment/...`
  - Run wallet-svc, user-svc and payment-svc locally.
  - Use `buf curl` to drive Register → Login → CreateOrder (send it twice: the second call must return the same token) → PayOrder.
  - The lockout must trigger after 5 bad logins.
- **Gate E:**
  - `go test -race ./...`
  - `make up && make smoke` prints `SMOKE OK`.
  - The Task 14 failure drill (stop wallet-svc) returns HTTP 503 rc3/-99, and the gateway log line carries `trace_id`.
  - `make down`.

---

## Phase A — Skeleton & contracts (Tasks 1–2)

### Task 1: Repository scaffold & prerequisites

**Files:**
- Create: `go.mod`, `.gitignore`, `.dockerignore`, `Makefile`

**Interfaces:**
- Produces: module path `paylens`; Make targets `proto build test test-integration keys up-infra up down reset logs smoke` (some targets only work after later tasks).

- [ ] **Step 1: Check tooling**

Run:
```bash
docker-compose version && docker buildx version; colima list; which buf jq openssl
```
Expected: compose v2.x, buildx present, colima running with ≥6 CPU / ≥8GiB, all three binaries found.

If `docker buildx` is missing (it was missing when this plan was written) or colima has less than 8GiB, **ask the user before changing their machine**, then run:
```bash
brew install docker-buildx
mkdir -p ~/.docker/cli-plugins
ln -sfn "$(brew --prefix)/opt/docker-buildx/bin/docker-buildx" ~/.docker/cli-plugins/docker-buildx
colima stop && colima start --cpu 6 --memory 8
```
Re-run the check until it passes.

- [ ] **Step 2: Create the module**

```bash
go mod init paylens
go mod edit -go=1.27 -toolchain=go1.27.5
go version
```
Expected: `go version go1.27.5 ...` (GOTOOLCHAIN=auto downloads it).

- [ ] **Step 3: Write `.gitignore`**

```gitignore
/bin/
/coverage.out
.env
.DS_Store
```

- [ ] **Step 4: Write `.dockerignore`**

```gitignore
.git
docs
deploy
scripts
bin
```

- [ ] **Step 5: Write `Makefile`** (recipe lines start with a TAB)

```make
COMPOSE    := docker-compose -f deploy/docker-compose.yml -p paylens
PROFILES   := --profile infra --profile app
TEST_MYSQL := paylens:paylens@tcp(127.0.0.1:3306)

.PHONY: proto build test test-integration keys up-infra up down reset logs smoke

proto:
	buf lint
	buf generate

build:
	go build ./...

test:
	go test ./...

test-integration:
	PAYLENS_TEST_MYSQL='$(TEST_MYSQL)' go test -count=1 -run Integration ./...

keys:
	go run ./tools/devkeys -out deploy/dev-keys

up-infra:
	$(COMPOSE) --profile infra up -d --wait

up:
	$(COMPOSE) $(PROFILES) up -d --build --wait

down:
	$(COMPOSE) $(PROFILES) down

reset:
	$(COMPOSE) $(PROFILES) down -v

logs:
	$(COMPOSE) $(PROFILES) logs -f --tail=100

smoke:
	./scripts/smoke.sh
```

- [ ] **Step 6: Verify**

Run: `go build ./... && make -n up`
Expected: build succeeds with no packages warning only (`go: warning: "./..." matched no packages` is fine), `make -n up` prints the compose command.

- [ ] **Step 7: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

### Task 2: Protobuf contracts

**Files:**
- Create: `buf.yaml`, `buf.gen.yaml`, `proto/paylens/wallet/v1/wallet.proto`, `proto/paylens/user/v1/user.proto`, `proto/paylens/payment/v1/payment.proto`
- Generated: `gen/paylens/{wallet,user,payment}/v1/*.pb.go`, `*_grpc.pb.go`

**Interfaces:**
- Produces Go packages `paylens/gen/paylens/walletv1` … imported as:
  - `walletv1 "paylens/gen/paylens/wallet/v1"`
  - `userv1 "paylens/gen/paylens/user/v1"`
  - `paymentv1 "paylens/gen/paylens/payment/v1"`
- Service/message names exactly as in the protos below.

- [ ] **Step 1: Add codegen plugins as Go tool dependencies**

```bash
go get -tool google.golang.org/protobuf/cmd/protoc-gen-go@latest
go get -tool google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
```

- [ ] **Step 2: Write `buf.yaml`**

```yaml
version: v2
modules:
  - path: proto
lint:
  use:
    - STANDARD
breaking:
  use:
    - FILE
```

- [ ] **Step 3: Write `buf.gen.yaml`**

```yaml
version: v2
plugins:
  - local: ["go", "tool", "protoc-gen-go"]
    out: gen
    opt: paths=source_relative
  - local: ["go", "tool", "protoc-gen-go-grpc"]
    out: gen
    opt: paths=source_relative
```

- [ ] **Step 4: Write `proto/paylens/wallet/v1/wallet.proto`**

```proto
syntax = "proto3";

package paylens.wallet.v1;

import "google/protobuf/timestamp.proto";

option go_package = "paylens/gen/paylens/wallet/v1;walletv1";

// WalletService keeps balances in a double-entry ledger.
service WalletService {
  // OpenAccount is idempotent on (owner_type, owner_id).
  rpc OpenAccount(OpenAccountRequest) returns (OpenAccountResponse);
  // Topup moves money from the bank clearing account to a user. Idempotent on ref.
  rpc Topup(TopupRequest) returns (TopupResponse);
  // Pay moves money from a user to a merchant. Idempotent on ref.
  rpc Pay(PayRequest) returns (PayResponse);
  rpc GetBalance(GetBalanceRequest) returns (GetBalanceResponse);
  rpc ListTransactions(ListTransactionsRequest) returns (ListTransactionsResponse);
}

enum OwnerType {
  OWNER_TYPE_UNSPECIFIED = 0;
  OWNER_TYPE_USER = 1;
  OWNER_TYPE_MERCHANT = 2;
}

message OpenAccountRequest {
  OwnerType owner_type = 1;
  string owner_id = 2;
}

message OpenAccountResponse {
  int64 account_id = 1;
}

message TopupRequest {
  string user_id = 1;
  int64 amount = 2;
  string ref = 3;
}

message TopupResponse {
  int64 transfer_id = 1;
  int64 balance = 2;
}

message PayRequest {
  string user_id = 1;
  string app_id = 2;
  int64 amount = 3;
  string ref = 4;
}

message PayResponse {
  int64 transfer_id = 1;
  int64 balance = 2;
}

message GetBalanceRequest {
  string user_id = 1;
}

message GetBalanceResponse {
  int64 balance = 1;
  string currency = 2;
}

message ListTransactionsRequest {
  string user_id = 1;
  int32 limit = 2;
}

message Transaction {
  int64 transfer_id = 1;
  string type = 2;
  string ref = 3;
  // Signed from the user's point of view: negative = money out.
  int64 amount = 4;
  google.protobuf.Timestamp created_at = 5;
}

message ListTransactionsResponse {
  repeated Transaction transactions = 1;
}
```

- [ ] **Step 5: Write `proto/paylens/user/v1/user.proto`**

```proto
syntax = "proto3";

package paylens.user.v1;

import "google/protobuf/timestamp.proto";

option go_package = "paylens/gen/paylens/user/v1;userv1";

// UserService registers wallet users and authenticates them.
service UserService {
  // Register creates the user and opens their wallet account.
  rpc Register(RegisterRequest) returns (RegisterResponse);
  // Login returns a short-lived EdDSA JWT.
  rpc Login(LoginRequest) returns (LoginResponse);
  rpc GetUser(GetUserRequest) returns (GetUserResponse);
}

message User {
  string id = 1;
  string phone = 2;
  string name = 3;
  string status = 4;
  google.protobuf.Timestamp created_at = 5;
}

message RegisterRequest {
  string phone = 1;
  string name = 2;
  string password = 3;
}

message RegisterResponse {
  User user = 1;
}

message LoginRequest {
  string phone = 1;
  string password = 2;
}

message LoginResponse {
  string access_token = 1;
  google.protobuf.Timestamp expires_at = 2;
}

message GetUserRequest {
  string id = 1;
}

message GetUserResponse {
  User user = 1;
}
```

- [ ] **Step 6: Write `proto/paylens/payment/v1/payment.proto`**

```proto
syntax = "proto3";

package paylens.payment.v1;

import "google/protobuf/timestamp.proto";

option go_package = "paylens/gen/paylens/payment/v1;paymentv1";

// PaymentService owns merchant apps and the lifecycle of payment orders.
service PaymentService {
  // GetApp returns a merchant app with its signing keys. Internal callers only.
  rpc GetApp(GetAppRequest) returns (GetAppResponse);
  // CreateOrder is idempotent on (app_id, app_trans_id).
  rpc CreateOrder(CreateOrderRequest) returns (CreateOrderResponse);
  // PayOrder charges the user's wallet and finalizes the order.
  rpc PayOrder(PayOrderRequest) returns (PayOrderResponse);
  rpc QueryOrder(QueryOrderRequest) returns (QueryOrderResponse);
}

message App {
  string app_id = 1;
  string name = 2;
  string key1 = 3;
  string key2 = 4;
}

enum OrderStatus {
  ORDER_STATUS_UNSPECIFIED = 0;
  ORDER_STATUS_PENDING = 1;
  ORDER_STATUS_SUCCEEDED = 2;
  ORDER_STATUS_FAILED = 3;
}

message Order {
  string order_token = 1;
  string app_id = 2;
  string app_trans_id = 3;
  string app_user = 4;
  int64 amount = 5;
  string description = 6;
  string callback_url = 7;
  OrderStatus status = 8;
  string fail_reason = 9;
  string paid_by_user_id = 10;
  google.protobuf.Timestamp created_at = 11;
  google.protobuf.Timestamp updated_at = 12;
}

message GetAppRequest {
  string app_id = 1;
}

message GetAppResponse {
  App app = 1;
}

message CreateOrderRequest {
  string app_id = 1;
  string app_trans_id = 2;
  string app_user = 3;
  int64 amount = 4;
  string description = 5;
  string callback_url = 6;
}

message CreateOrderResponse {
  Order order = 1;
  // True when (app_id, app_trans_id) already existed and the stored order is returned.
  bool duplicate = 2;
}

message PayOrderRequest {
  string order_token = 1;
  string user_id = 2;
}

message PayOrderResponse {
  Order order = 1;
}

message QueryOrderRequest {
  string app_id = 1;
  string app_trans_id = 2;
}

message QueryOrderResponse {
  Order order = 1;
}
```

- [ ] **Step 7: Lint and generate**

Run: `make proto && go mod tidy && go build ./...`
Expected: `buf lint` prints nothing; files appear under `gen/paylens/*/v1/`; build passes.

- [ ] **Step 8: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

> **Gate A** — run the gate (see Phases & Quality Gates) and stop for user review.

## Phase B — Platform libraries (Tasks 3–7)

### Task 3: Error reasons (`apierr`) and merchant MAC (`sign`)

**Files:**
- Create: `internal/platform/apierr/apierr.go`, `internal/platform/apierr/apierr_test.go`
- Create: `internal/platform/sign/sign.go`, `internal/platform/sign/sign_test.go`

**Interfaces:**
- Produces:
  - `apierr.New(code codes.Code, reason, msg string) error`
  - `apierr.ReasonOf(err error) string`
  - `apierr.Unexpected(ctx context.Context, log *slog.Logger, err error) error`
  - reason constants: `InvalidArgument, InsufficientFunds, AccountNotFound, RefConflict, PhoneTaken, InvalidCredentials, AccountLocked, UserNotFound, AppNotFound, OrderNotFound, OrderFinalized`
  - `sign.MAC(key string, fields ...string) string`, `sign.Verify(key, mac string, fields ...string) bool`, `sign.CreateOrderFields(appID, appTransID, appUser string, amount int64, description string) []string`, `sign.QueryOrderFields(appID, appTransID string) []string`

- [ ] **Step 1: Write the failing tests**

`internal/platform/sign/sign_test.go` (vectors computed with `printf '%s' '<fields>' | openssl dgst -sha256 -hmac k1-test`):
```go
package sign

import "testing"

func TestMACMatchesOpenSSLVectors(t *testing.T) {
	tests := []struct {
		name   string
		fields []string
		want   string
	}{
		{"create order", CreateOrderFields("1001", "260101_abc", "u1", 50000, "coffee"),
			"068f4429cff9cdec421201902654b1dfb87307f57599284b4edf4f644fae696f"},
		{"query order", QueryOrderFields("1001", "260101_abc"),
			"3e4e2d2e8219753ebdc3e6caed7562151397d2e43b6a6e30b09586d05b31a0dd"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MAC("k1-test", tt.fields...); got != tt.want {
				t.Fatalf("MAC = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestVerify(t *testing.T) {
	fields := CreateOrderFields("1001", "260101_abc", "u1", 50000, "coffee")
	good := "068F4429CFF9CDEC421201902654B1DFB87307F57599284B4EDF4F644FAE696F"
	if !Verify("k1-test", good, fields...) {
		t.Fatal("uppercase hex of a valid MAC must verify")
	}
	if Verify("other-key", good, fields...) {
		t.Fatal("wrong key must not verify")
	}
	tampered := CreateOrderFields("1001", "260101_abc", "u1", 50001, "coffee")
	if Verify("k1-test", good, tampered...) {
		t.Fatal("tampered amount must not verify")
	}
}
```

`internal/platform/apierr/apierr_test.go`:
```go
package apierr

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestReasonRoundTrip(t *testing.T) {
	err := New(codes.FailedPrecondition, InsufficientFunds, "balance too low")
	if got := ReasonOf(err); got != InsufficientFunds {
		t.Fatalf("ReasonOf = %q, want %q", got, InsufficientFunds)
	}
	if got := status.Code(err); got != codes.FailedPrecondition {
		t.Fatalf("code = %v", got)
	}
	if got := ReasonOf(fmt.Errorf("wrapped: %w", err)); got != InsufficientFunds {
		t.Fatalf("wrapped ReasonOf = %q", got)
	}
}

func TestReasonOfWithoutDetails(t *testing.T) {
	if got := ReasonOf(errors.New("plain")); got != "" {
		t.Fatalf("plain error reason = %q", got)
	}
	if got := ReasonOf(status.Error(codes.Unavailable, "down")); got != "" {
		t.Fatalf("status without details reason = %q", got)
	}
}

func TestUnexpectedKeepsOutageCodes(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	ctx := context.Background()
	tests := []struct {
		err  error
		want codes.Code
	}{
		{status.Error(codes.Unavailable, "wallet down"), codes.Unavailable},
		{fmt.Errorf("call: %w", context.DeadlineExceeded), codes.DeadlineExceeded},
		{status.Error(codes.Canceled, "caller gave up"), codes.Canceled},
		{errors.New("sql: boom"), codes.Internal},
	}
	for _, tt := range tests {
		if got := status.Code(Unexpected(ctx, log, tt.err)); got != tt.want {
			t.Errorf("Unexpected(%v) code = %v, want %v", tt.err, got, tt.want)
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/platform/sign/ ./internal/platform/apierr/`
Expected: FAIL — `undefined: MAC`, `undefined: New`.

- [ ] **Step 3: Implement `internal/platform/sign/sign.go`**

```go
// Package sign implements the merchant MAC scheme:
// hex(HMAC-SHA256(key, fields joined by "|")).
// key1 signs merchant requests, key2 signs callbacks to merchants.
package sign

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

func MAC(key string, fields ...string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(strings.Join(fields, "|")))
	return hex.EncodeToString(m.Sum(nil))
}

// Verify compares in constant time and accepts upper- or lowercase hex.
func Verify(key, mac string, fields ...string) bool {
	return hmac.Equal([]byte(MAC(key, fields...)), []byte(strings.ToLower(mac)))
}

func CreateOrderFields(appID, appTransID, appUser string, amount int64, description string) []string {
	return []string{appID, appTransID, appUser, strconv.FormatInt(amount, 10), description}
}

func QueryOrderFields(appID, appTransID string) []string {
	return []string{appID, appTransID}
}
```

- [ ] **Step 4: Implement `internal/platform/apierr/apierr.go`**

```go
// Package apierr carries a machine-readable reason across gRPC boundaries
// (google.rpc.ErrorInfo). Reasons are the contract between services and the
// gateway, which maps them to return_code / sub_return_code.
package apierr

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const domain = "paylens"

const (
	InvalidArgument    = "INVALID_ARGUMENT"
	InsufficientFunds  = "INSUFFICIENT_FUNDS"
	AccountNotFound    = "ACCOUNT_NOT_FOUND"
	RefConflict        = "REF_CONFLICT"
	PhoneTaken         = "PHONE_TAKEN"
	InvalidCredentials = "INVALID_CREDENTIALS"
	AccountLocked      = "ACCOUNT_LOCKED"
	UserNotFound       = "USER_NOT_FOUND"
	AppNotFound        = "APP_NOT_FOUND"
	OrderNotFound      = "ORDER_NOT_FOUND"
	OrderFinalized     = "ORDER_FINALIZED"
)

func New(code codes.Code, reason, msg string) error {
	st := status.New(code, msg)
	withInfo, err := st.WithDetails(&errdetails.ErrorInfo{Reason: reason, Domain: domain})
	if err != nil {
		return st.Err()
	}
	return withInfo.Err()
}

// ReasonOf returns the paylens reason attached to err, or "" if there is none.
func ReasonOf(err error) string {
	st, ok := status.FromError(err)
	if !ok {
		return ""
	}
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetDomain() == domain {
			return info.GetReason()
		}
	}
	return ""
}

// Unexpected converts an error with no domain meaning into a gRPC status.
// Outages and abandoned calls keep their code, unlogged, so callers and
// metrics can tell "down" from "bug"; everything else is logged and hidden
// behind Internal.
func Unexpected(ctx context.Context, log *slog.Logger, err error) error {
	switch code := status.Code(err); {
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "deadline exceeded")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "canceled")
	case code == codes.Unavailable || code == codes.DeadlineExceeded || code == codes.Canceled:
		return status.Error(code, "dependency unavailable")
	}
	log.ErrorContext(ctx, "unexpected error", "err", err)
	return status.Error(codes.Internal, "internal error")
}
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `go mod tidy && go test ./internal/platform/sign/ ./internal/platform/apierr/`
Expected: PASS.

- [ ] **Step 6: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

### Task 4: JWT (`authjwt`) and dev keys

**Files:**
- Create: `internal/platform/authjwt/authjwt.go`, `internal/platform/authjwt/authjwt_test.go`
- Create: `tools/devkeys/main.go`, `deploy/dev-keys/README.md`
- Generated: `deploy/dev-keys/jwt_private.pem`, `deploy/dev-keys/jwt_public.pem`

**Interfaces:**
- Produces:
  - `authjwt.GenerateKeyPair() (privatePEM, publicPEM []byte, err error)`
  - `authjwt.NewIssuer(privatePEM []byte, ttl time.Duration) (*Issuer, error)`; `(*Issuer).Issue(userID string) (token string, expiresAt time.Time, err error)`
  - `authjwt.NewVerifier(publicPEM []byte) (*Verifier, error)`; `(*Verifier).Verify(token string) (userID string, err error)`
  - `*authjwt.VerifyError{Reason string; Err error}` with reasons `ReasonMissing="missing"`, `ReasonExpired="expired"`, `ReasonInvalid="invalid"`

- [ ] **Step 1: Write the failing test** `internal/platform/authjwt/authjwt_test.go`

```go
package authjwt

import (
	"errors"
	"testing"
	"time"
)

func newPair(t *testing.T) (*Issuer, *Verifier) {
	t.Helper()
	priv, pub, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	iss, err := NewIssuer(priv, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ver, err := NewVerifier(pub)
	if err != nil {
		t.Fatal(err)
	}
	return iss, ver
}

func reasonOf(err error) string {
	var ve *VerifyError
	if errors.As(err, &ve) {
		return ve.Reason
	}
	return ""
}

func TestIssueAndVerify(t *testing.T) {
	iss, ver := newPair(t)
	tok, exp, err := iss.Issue("user-1")
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(exp) < 14*time.Minute {
		t.Fatalf("expiry too soon: %v", exp)
	}
	got, err := ver.Verify(tok)
	if err != nil || got != "user-1" {
		t.Fatalf("Verify = %q, %v", got, err)
	}
}

func TestVerifyRejects(t *testing.T) {
	iss, ver := newPair(t)
	expiredIss, _ := newPair(t)
	expiredIss.key = iss.key
	expiredIss.now = func() time.Time { return time.Now().Add(-time.Hour) }
	expired, _, _ := expiredIss.Issue("user-1")

	otherIss, _ := newPair(t)
	foreign, _, _ := otherIss.Issue("user-1")

	tests := []struct {
		name, token, reason string
	}{
		{"missing", "", ReasonMissing},
		{"expired", expired, ReasonExpired},
		{"signed by another key", foreign, ReasonInvalid},
		{"garbage", "not.a.jwt", ReasonInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ver.Verify(tt.token)
			if got := reasonOf(err); got != tt.reason {
				t.Fatalf("reason = %q (err %v), want %q", got, err, tt.reason)
			}
		})
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./internal/platform/authjwt/`
Expected: FAIL — `undefined: GenerateKeyPair`.

- [ ] **Step 3: Implement `internal/platform/authjwt/authjwt.go`**

```go
// Package authjwt issues and verifies EdDSA (Ed25519) access tokens.
// user-svc holds the private key; the gateway verifies locally with the
// public key, so no per-request call to user-svc is needed.
package authjwt

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const issuer = "paylens-user-svc"

// Verification failure reasons; used as a bounded metric label.
const (
	ReasonMissing = "missing"
	ReasonExpired = "expired"
	ReasonInvalid = "invalid"
)

type VerifyError struct {
	Reason string
	Err    error
}

func (e *VerifyError) Error() string {
	if e.Err == nil {
		return "jwt " + e.Reason
	}
	return "jwt " + e.Reason + ": " + e.Err.Error()
}

func (e *VerifyError) Unwrap() error { return e.Err }

type Issuer struct {
	key ed25519.PrivateKey
	ttl time.Duration
	now func() time.Time
}

func NewIssuer(privatePEM []byte, ttl time.Duration) (*Issuer, error) {
	k, err := jwt.ParseEdPrivateKeyFromPEM(privatePEM)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	key, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("private key is not ed25519")
	}
	return &Issuer{key: key, ttl: ttl, now: time.Now}, nil
}

func (i *Issuer) Issue(userID string) (string, time.Time, error) {
	now := i.now()
	exp := now.Add(i.ttl)
	claims := jwt.RegisteredClaims{
		Issuer:    issuer,
		Subject:   userID,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(exp),
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(i.key)
	return tok, exp, err
}

type Verifier struct {
	key ed25519.PublicKey
}

func NewVerifier(publicPEM []byte) (*Verifier, error) {
	k, err := jwt.ParseEdPublicKeyFromPEM(publicPEM)
	if err != nil {
		return nil, fmt.Errorf("parse public key: %w", err)
	}
	key, ok := k.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("public key is not ed25519")
	}
	return &Verifier{key: key}, nil
}

// Verify returns the user id (subject) or a *VerifyError.
func (v *Verifier) Verify(token string) (string, error) {
	if token == "" {
		return "", &VerifyError{Reason: ReasonMissing}
	}
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(token, &claims,
		func(*jwt.Token) (any, error) { return v.key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithIssuer(issuer),
		jwt.WithExpirationRequired(),
	)
	switch {
	case errors.Is(err, jwt.ErrTokenExpired):
		return "", &VerifyError{Reason: ReasonExpired, Err: err}
	case err != nil:
		return "", &VerifyError{Reason: ReasonInvalid, Err: err}
	case claims.Subject == "":
		return "", &VerifyError{Reason: ReasonInvalid, Err: errors.New("empty subject")}
	}
	return claims.Subject, nil
}

// GenerateKeyPair returns a PEM-encoded Ed25519 pair (PKCS#8 private, PKIX public).
func GenerateKeyPair() (privatePEM, publicPEM []byte, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, nil, err
	}
	pubDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}),
		pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}), nil
}
```

- [ ] **Step 4: Run to verify it passes**

Run: `go mod tidy && go test ./internal/platform/authjwt/`
Expected: PASS.

- [ ] **Step 5: Write `tools/devkeys/main.go`**

```go
// Command devkeys writes a local-only Ed25519 JWT keypair.
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"paylens/internal/platform/authjwt"
)

func main() {
	out := flag.String("out", "deploy/dev-keys", "output directory")
	flag.Parse()

	priv, pub, err := authjwt.GenerateKeyPair()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	// 0644: the distroless image runs as a non-root user and must read the
	// mounted file. Acceptable only because these keys are for local dev.
	for name, data := range map[string][]byte{"jwt_private.pem": priv, "jwt_public.pem": pub} {
		if err := os.WriteFile(filepath.Join(*out, name), data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
	log.Printf("wrote keypair to %s", *out)
}
```

- [ ] **Step 6: Write `deploy/dev-keys/README.md`**

```markdown
# Dev JWT keys

Generated by `make keys`. **Local development only** — never reuse these keys anywhere else.
user-svc signs access tokens with `jwt_private.pem`; api-gateway verifies them with `jwt_public.pem`.
```

- [ ] **Step 7: Generate and check**

Run: `make keys && head -1 deploy/dev-keys/jwt_private.pem deploy/dev-keys/jwt_public.pem`
Expected: `-----BEGIN PRIVATE KEY-----` and `-----BEGIN PUBLIC KEY-----`.

- [ ] **Step 8: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

### Task 5: Telemetry (`obs`) — tracing, trace-aware logs, metrics registry, admin endpoints

**Files:**
- Create: `internal/platform/obs/telemetry.go`, `internal/platform/obs/log.go`, `internal/platform/obs/admin.go`, `internal/platform/obs/exemplar.go`
- Create: `internal/platform/obs/obstest/obstest.go`
- Test: `internal/platform/obs/log_test.go`, `internal/platform/obs/admin_test.go`

**Interfaces:**
- Produces:
  - `obs.Config{ServiceName, ServiceVersion, LogLevel string}`
  - `obs.Setup(ctx context.Context, cfg Config) (*Telemetry, error)` — OTLP exporters are enabled only when env `OTEL_EXPORTER_OTLP_ENDPOINT` is set (standard OTel env; exporters read it themselves).
  - `type Telemetry struct { Logger *slog.Logger; Registry *prometheus.Registry }` with `(*Telemetry).Shutdown(ctx) error`, `(*Telemetry).MetricsHandler() http.Handler`
  - `obs.Nop() *Telemetry` (tests)
  - `type ReadyFunc func(context.Context) error`; `obs.AdminHandler(tel *Telemetry, ready ReadyFunc) http.Handler` serving `GET /metrics`, `GET /healthz`, `GET /readyz`
  - `obs.ExemplarLabels(ctx context.Context) prometheus.Labels`; `obs.ObserveWithExemplar(ctx context.Context, o prometheus.Observer, v float64)`
  - `obstest.Value(t testing.TB, g prometheus.Gatherer, name string, labels map[string]string) float64` — counter/gauge value or histogram sample count; `-1` if absent.

- [ ] **Step 1: Write the failing tests**

`internal/platform/obs/log_test.go`:
```go
package obs

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestTraceHandlerAddsTraceIDs(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(traceHandler{slog.NewJSONHandler(&buf, nil)})
	ctx, span := sdktrace.NewTracerProvider().Tracer("test").Start(context.Background(), "op")
	logger.InfoContext(ctx, "hello")
	span.End()

	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatal(err)
	}
	if rec["trace_id"] != span.SpanContext().TraceID().String() {
		t.Fatalf("trace_id = %v", rec["trace_id"])
	}
	if rec["span_id"] != span.SpanContext().SpanID().String() {
		t.Fatalf("span_id = %v", rec["span_id"])
	}
}

func TestFanoutRespectsLevel(t *testing.T) {
	var a, b bytes.Buffer
	logger := slog.New(fanout{level: slog.LevelInfo, handlers: []slog.Handler{
		slog.NewJSONHandler(&a, &slog.HandlerOptions{Level: slog.LevelDebug}),
		slog.NewJSONHandler(&b, &slog.HandlerOptions{Level: slog.LevelDebug}),
	}})
	logger.Debug("hidden")
	logger.Info("shown")
	for name, buf := range map[string]*bytes.Buffer{"a": &a, "b": &b} {
		if bytes.Contains(buf.Bytes(), []byte("hidden")) || !bytes.Contains(buf.Bytes(), []byte("shown")) {
			t.Fatalf("handler %s got %q", name, buf.String())
		}
	}
}
```

`internal/platform/obs/admin_test.go`:
```go
package obs

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminHandler(t *testing.T) {
	tel := Nop()
	failing := func(context.Context) error { return errors.New("db down") }
	h := AdminHandler(tel, failing)

	tests := []struct {
		path     string
		code     int
		contains string
	}{
		{"/healthz", http.StatusOK, "ok"},
		{"/readyz", http.StatusServiceUnavailable, "db down"},
		{"/metrics", http.StatusOK, "go_goroutines"},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
		if rec.Code != tt.code || !strings.Contains(rec.Body.String(), tt.contains) {
			t.Errorf("%s: %d %q", tt.path, rec.Code, rec.Body.String())
		}
	}
}
```

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./internal/platform/obs/`
Expected: FAIL — `undefined: traceHandler`, `undefined: Nop`.

- [ ] **Step 3: Implement `internal/platform/obs/log.go`**

```go
package obs

import (
	"context"
	"errors"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

// traceHandler adds trace_id/span_id so stdout logs can be joined with traces.
type traceHandler struct{ slog.Handler }

func (h traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String()))
	}
	return h.Handler.Handle(ctx, r)
}

func (h traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return traceHandler{h.Handler.WithAttrs(attrs)}
}

func (h traceHandler) WithGroup(name string) slog.Handler {
	return traceHandler{h.Handler.WithGroup(name)}
}

// fanout sends each record at or above level to every handler.
type fanout struct {
	level    slog.Leveler
	handlers []slog.Handler
}

func (f fanout) Enabled(_ context.Context, l slog.Level) bool { return l >= f.level.Level() }

func (f fanout) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, h := range f.handlers {
		if h.Enabled(ctx, r.Level) {
			errs = append(errs, h.Handle(ctx, r.Clone()))
		}
	}
	return errors.Join(errs...)
}

func (f fanout) WithAttrs(attrs []slog.Attr) slog.Handler {
	return f.with(func(h slog.Handler) slog.Handler { return h.WithAttrs(attrs) })
}

func (f fanout) WithGroup(name string) slog.Handler {
	return f.with(func(h slog.Handler) slog.Handler { return h.WithGroup(name) })
}

func (f fanout) with(fn func(slog.Handler) slog.Handler) slog.Handler {
	hs := make([]slog.Handler, len(f.handlers))
	for i, h := range f.handlers {
		hs[i] = fn(h)
	}
	return fanout{level: f.level, handlers: hs}
}
```

- [ ] **Step 4: Implement `internal/platform/obs/telemetry.go`**

```go
// Package obs wires the three signals for a service: Prometheus metrics
// (pulled from /metrics), OTel traces and OTel logs (pushed over OTLP when
// OTEL_EXPORTER_OTLP_ENDPOINT is set), plus JSON logs on stdout.
package obs

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

type Config struct {
	ServiceName    string
	ServiceVersion string
	LogLevel       string
}

type Telemetry struct {
	Logger   *slog.Logger
	Registry *prometheus.Registry
	shutdown []func(context.Context) error
}

func Setup(ctx context.Context, cfg Config) (*Telemetry, error) {
	res, err := resource.New(ctx,
		resource.WithAttributes(
			attribute.String("service.name", cfg.ServiceName),
			attribute.String("service.version", cfg.ServiceVersion),
		),
		resource.WithFromEnv(),
		resource.WithTelemetrySDK(),
		resource.WithHost(),
	)
	if err != nil {
		return nil, err
	}
	t := &Telemetry{}
	otlp := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != ""

	// Traces. Without an exporter spans are still created, so logs and
	// exemplars carry trace ids even before the collector exists.
	tpOpts := []sdktrace.TracerProviderOption{sdktrace.WithResource(res)}
	if otlp {
		exp, err := otlptracegrpc.New(ctx)
		if err != nil {
			return nil, err
		}
		tpOpts = append(tpOpts, sdktrace.WithBatcher(exp))
	}
	tp := sdktrace.NewTracerProvider(tpOpts...)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	t.shutdown = append(t.shutdown, tp.Shutdown)

	// Logs: JSON on stdout always; OTLP to the collector when configured.
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		level = slog.LevelInfo
	}
	handlers := []slog.Handler{traceHandler{slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})}}
	if otlp {
		exp, err := otlploggrpc.New(ctx)
		if err != nil {
			return nil, errors.Join(err, t.Shutdown(ctx))
		}
		lp := sdklog.NewLoggerProvider(sdklog.WithResource(res), sdklog.WithProcessor(sdklog.NewBatchProcessor(exp)))
		global.SetLoggerProvider(lp)
		t.shutdown = append(t.shutdown, lp.Shutdown)
		handlers = append(handlers, otelslog.NewHandler(cfg.ServiceName, otelslog.WithLoggerProvider(lp)))
	}
	t.Logger = slog.New(fanout{level: level, handlers: handlers}).With("service", cfg.ServiceName)
	slog.SetDefault(t.Logger)

	// Metrics: a dedicated registry instead of the global default, so every
	// metric a service exposes is registered explicitly.
	t.Registry = prometheus.NewRegistry()
	t.Registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return t, nil
}

// Nop returns telemetry for tests: discarded logs, empty registry, no tracing.
func Nop() *Telemetry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector())
	return &Telemetry{Logger: slog.New(slog.DiscardHandler), Registry: reg}
}

// MetricsHandler serves OpenMetrics so exemplars (trace ids) are exposed.
func (t *Telemetry) MetricsHandler() http.Handler {
	return promhttp.HandlerFor(t.Registry, promhttp.HandlerOpts{EnableOpenMetrics: true, Registry: t.Registry})
}

// Shutdown flushes exporters in reverse order of creation.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	var errs []error
	for i := len(t.shutdown) - 1; i >= 0; i-- {
		errs = append(errs, t.shutdown[i](ctx))
	}
	return errors.Join(errs...)
}
```

- [ ] **Step 5: Implement `internal/platform/obs/admin.go`**

```go
package obs

import (
	"context"
	"net/http"
)

// ReadyFunc reports whether the service can take traffic (e.g. DB ping).
type ReadyFunc func(context.Context) error

// AdminHandler serves /metrics, /healthz (process alive) and /readyz
// (dependencies reachable). ready may be nil.
func AdminHandler(tel *Telemetry, ready ReadyFunc) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", tel.MetricsHandler())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if ready != nil {
			if err := ready(r.Context()); err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
		}
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}
```

- [ ] **Step 6: Implement `internal/platform/obs/exemplar.go`**

```go
package obs

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/trace"
)

// ExemplarLabels links a metric sample to the current trace, if sampled.
func ExemplarLabels(ctx context.Context) prometheus.Labels {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsSampled() {
		return nil
	}
	return prometheus.Labels{"trace_id": sc.TraceID().String()}
}

// ObserveWithExemplar records v and attaches the trace id when available.
func ObserveWithExemplar(ctx context.Context, o prometheus.Observer, v float64) {
	if eo, ok := o.(prometheus.ExemplarObserver); ok {
		if l := ExemplarLabels(ctx); l != nil {
			eo.ObserveWithExemplar(v, l)
			return
		}
	}
	o.Observe(v)
}
```

- [ ] **Step 7: Implement `internal/platform/obs/obstest/obstest.go`**

```go
// Package obstest reads metric values from a registry in tests.
package obstest

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// Value returns the counter/gauge value, or the histogram sample count, of
// the first series of metric name whose labels include all of labels.
// It returns -1 when no such series exists.
func Value(t testing.TB, g prometheus.Gatherer, name string, labels map[string]string) float64 {
	t.Helper()
	mfs, err := g.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	for _, mf := range mfs {
		if mf.GetName() != name {
			continue
		}
		for _, m := range mf.GetMetric() {
			if !hasLabels(m.GetLabel(), labels) {
				continue
			}
			switch {
			case m.Counter != nil:
				return m.GetCounter().GetValue()
			case m.Gauge != nil:
				return m.GetGauge().GetValue()
			case m.Histogram != nil:
				return float64(m.GetHistogram().GetSampleCount())
			}
		}
	}
	return -1
}

func hasLabels(got []*dto.LabelPair, want map[string]string) bool {
	matched := 0
	for _, lp := range got {
		if v, ok := want[lp.GetName()]; ok {
			if v != lp.GetValue() {
				return false
			}
			matched++
		}
	}
	return matched == len(want)
}
```

- [ ] **Step 8: Run tests**

Run: `go mod tidy && go test ./internal/platform/obs/...`
Expected: PASS.

- [ ] **Step 9: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

### Task 6: HTTP server with RED metrics (`httpx`)

**Files:**
- Create: `internal/platform/httpx/httpx.go`
- Test: `internal/platform/httpx/httpx_test.go`

**Interfaces:**
- Consumes: `obs.Telemetry`, `obs.AdminHandler`, `obs.ReadyFunc`, `obs.ObserveWithExemplar`, `obstest.Value`
- Produces: `httpx.New(tel *obs.Telemetry, service string, ready obs.ReadyFunc) (*gin.Engine, *gin.RouterGroup)` — the engine serves admin routes un-instrumented; routes added to the returned group are traced (otelgin) and measured with:
  - `http_server_request_duration_seconds{method,route,status_code}` (histogram; `route` is the Gin route template)
  - `http_server_requests_in_flight` (gauge)

- [ ] **Step 1: Write the failing test** `internal/platform/httpx/httpx_test.go`

```go
package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"paylens/internal/platform/obs"
	"paylens/internal/platform/obs/obstest"
)

func TestREDMetricsUseRouteTemplate(t *testing.T) {
	tel := obs.Nop()
	engine, api := New(tel, "test", nil)
	api.GET("/orders/:id", func(c *gin.Context) { c.Status(http.StatusTeapot) })

	for _, path := range []string{"/orders/1", "/orders/2", "/healthz"} {
		engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	got := obstest.Value(t, tel.Registry, "http_server_request_duration_seconds",
		map[string]string{"method": "GET", "route": "/orders/:id", "status_code": "418"})
	if got != 2 {
		t.Fatalf("request count for /orders/:id = %v, want 2", got)
	}
	if got := obstest.Value(t, tel.Registry, "http_server_request_duration_seconds",
		map[string]string{"route": "/healthz"}); got != -1 {
		t.Fatalf("admin routes must not be measured, got %v", got)
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./internal/platform/httpx/`
Expected: FAIL — `undefined: New`.

- [ ] **Step 3: Implement `internal/platform/httpx/httpx.go`**

```go
// Package httpx builds Gin engines with tracing and RED metrics.
package httpx

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"

	"paylens/internal/platform/obs"
)

var latencyBuckets = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5}

// New returns the engine and the group to register API routes on.
// Admin routes (/metrics, /healthz, /readyz) live on the engine itself so
// they are neither traced nor counted in RED metrics.
func New(tel *obs.Telemetry, service string, ready obs.ReadyFunc) (*gin.Engine, *gin.RouterGroup) {
	gin.SetMode(gin.ReleaseMode)
	e := gin.New()
	e.Use(gin.Recovery())

	admin := gin.WrapH(obs.AdminHandler(tel, ready))
	for _, p := range []string{"/metrics", "/healthz", "/readyz"} {
		e.GET(p, admin)
	}

	f := promauto.With(tel.Registry)
	duration := f.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_server_request_duration_seconds",
		Help:    "HTTP request latency by route template and status code.",
		Buckets: latencyBuckets,
	}, []string{"method", "route", "status_code"})
	inflight := f.NewGauge(prometheus.GaugeOpts{
		Name: "http_server_requests_in_flight",
		Help: "HTTP requests currently being served.",
	})

	red := func(c *gin.Context) {
		ctx := c.Request.Context() // carries the otelgin span
		start := time.Now()
		inflight.Inc()
		c.Next()
		inflight.Dec()
		// FullPath is the route template (/orders/:id), never the raw path,
		// which would explode label cardinality.
		o := duration.WithLabelValues(c.Request.Method, c.FullPath(), strconv.Itoa(c.Writer.Status()))
		obs.ObserveWithExemplar(ctx, o, time.Since(start).Seconds())
	}
	return e, e.Group("", otelgin.Middleware(service), red)
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go mod tidy && go test ./internal/platform/httpx/`
Expected: PASS.

- [ ] **Step 5: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

### Task 7: Runtime glue — `config`, `mysqlx`, `grpcx`, `runner`

**Files:**
- Create: `internal/platform/config/config.go`, `internal/platform/config/config_test.go`
- Create: `internal/platform/mysqlx/mysqlx.go`, `internal/platform/mysqlx/mysqlx_test.go`
- Create: `internal/platform/grpcx/grpcx.go`, `internal/platform/grpcx/grpcx_test.go`
- Create: `internal/platform/runner/runner.go`, `internal/platform/runner/runner_test.go`

**Interfaces:**
- Consumes: `obs.Telemetry`, `obs.ExemplarLabels`, `obstest.Value`
- Produces:
  - `config.Common{ServiceName, ServiceVersion, LogLevel, HTTPAddr string}` (env `SERVICE_NAME` required, `SERVICE_VERSION`=dev, `LOG_LEVEL`=info, `HTTP_ADDR`=:8080); `(Common).Obs() obs.Config`; `config.Load[T any]() (T, error)`
  - `mysqlx.Open(ctx context.Context, dsn, name string, reg prometheus.Registerer) (*sql.DB, error)`; `mysqlx.IsDuplicateKey(err error) bool`
  - `grpcx.NewServer(tel *obs.Telemetry) *grpcx.Server` (embeds `*grpc.Server`, field `Health *health.Server`, method `Serve(net.Listener) error`)
  - `grpcx.NewDialer(tel *obs.Telemetry) *grpcx.Dialer`; `(*Dialer).Dial(target string, opts ...grpc.DialOption) (*grpc.ClientConn, error)`
  - `runner.Component{Name string; Start func() error; Stop func(context.Context) error}`
  - `runner.Run(ctx context.Context, log *slog.Logger, comps ...Component) error` (stops on SIGINT/SIGTERM or first failure)
  - `runner.HTTP(name string, srv *http.Server) Component`, `runner.GRPC(name, addr string, s *grpcx.Server) Component`, `runner.Every(name string, interval time.Duration, fn func(context.Context)) Component`

- [ ] **Step 1: Write the failing tests**

`internal/platform/config/config_test.go`:
```go
package config

import (
	"testing"
	"time"
)

type sample struct {
	Common
	Timeout time.Duration `env:"TIMEOUT" envDefault:"5s"`
}

func TestLoad(t *testing.T) {
	t.Setenv("SERVICE_NAME", "wallet-svc")
	t.Setenv("TIMEOUT", "2s")
	cfg, err := Load[sample]()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ServiceName != "wallet-svc" || cfg.HTTPAddr != ":8080" || cfg.Timeout != 2*time.Second {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadRequiresServiceName(t *testing.T) {
	t.Setenv("SERVICE_NAME", "")
	if _, err := Load[sample](); err == nil {
		t.Fatal("expected error when SERVICE_NAME is empty")
	}
}
```

`internal/platform/mysqlx/mysqlx_test.go`:
```go
package mysqlx

import (
	"errors"
	"fmt"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestIsDuplicateKey(t *testing.T) {
	dup := fmt.Errorf("insert: %w", &mysql.MySQLError{Number: 1062, Message: "Duplicate entry"})
	if !IsDuplicateKey(dup) {
		t.Fatal("1062 must be a duplicate key")
	}
	if IsDuplicateKey(&mysql.MySQLError{Number: 1213}) || IsDuplicateKey(errors.New("x")) {
		t.Fatal("other errors are not duplicate keys")
	}
}
```

`internal/platform/grpcx/grpcx_test.go`:
```go
package grpcx

import (
	"context"
	"net"
	"testing"

	"google.golang.org/grpc"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/test/bufconn"

	"paylens/internal/platform/obs"
	"paylens/internal/platform/obs/obstest"
)

func TestServerAndDialerRecordMetrics(t *testing.T) {
	tel := obs.Nop()
	srv := NewServer(tel)
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	conn, err := NewDialer(tel).Dial("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	resp, err := healthpb.NewHealthClient(conn).Check(context.Background(), &healthpb.HealthCheckRequest{})
	if err != nil || resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("health = %v, %v", resp, err)
	}

	labels := map[string]string{"grpc_method": "Check", "grpc_code": "OK"}
	if got := obstest.Value(t, tel.Registry, "grpc_server_handled_total", labels); got != 1 {
		t.Fatalf("grpc_server_handled_total = %v", got)
	}
	if got := obstest.Value(t, tel.Registry, "grpc_client_handled_total", labels); got != 1 {
		t.Fatalf("grpc_client_handled_total = %v", got)
	}
}
```

`internal/platform/runner/runner_test.go`:
```go
package runner

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func blocking(stopped *atomic.Bool) Component {
	done := make(chan struct{})
	return Component{
		Name:  "blocking",
		Start: func() error { <-done; return nil },
		Stop:  func(context.Context) error { stopped.Store(true); close(done); return nil },
	}
}

func TestRunStopsComponentsWhenContextEnds(t *testing.T) {
	var stopped atomic.Bool
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := Run(ctx, slog.New(slog.DiscardHandler), blocking(&stopped)); err != nil {
		t.Fatalf("Run = %v", err)
	}
	if !stopped.Load() {
		t.Fatal("component was not stopped")
	}
}

func TestRunReturnsFirstFailureAndStopsOthers(t *testing.T) {
	var stopped atomic.Bool
	boom := Component{
		Name:  "boom",
		Start: func() error { return errors.New("port in use") },
		Stop:  func(context.Context) error { return nil },
	}
	err := Run(context.Background(), slog.New(slog.DiscardHandler), blocking(&stopped), boom)
	if err == nil || !stopped.Load() {
		t.Fatalf("err = %v, stopped = %v", err, stopped.Load())
	}
}
```

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./internal/platform/config/ ./internal/platform/mysqlx/ ./internal/platform/grpcx/ ./internal/platform/runner/`
Expected: FAIL — undefined symbols.

- [ ] **Step 3: Implement `internal/platform/config/config.go`**

```go
// Package config loads service settings from environment variables.
package config

import (
	"github.com/caarlos0/env/v11"

	"paylens/internal/platform/obs"
)

// Common is embedded in every service's settings struct.
type Common struct {
	ServiceName    string `env:"SERVICE_NAME,required,notEmpty"`
	ServiceVersion string `env:"SERVICE_VERSION" envDefault:"dev"`
	LogLevel       string `env:"LOG_LEVEL" envDefault:"info"`
	HTTPAddr       string `env:"HTTP_ADDR" envDefault:":8080"`
}

func (c Common) Obs() obs.Config {
	return obs.Config{ServiceName: c.ServiceName, ServiceVersion: c.ServiceVersion, LogLevel: c.LogLevel}
}

func Load[T any]() (T, error) {
	var cfg T
	err := env.Parse(&cfg)
	return cfg, err
}
```

- [ ] **Step 4: Implement `internal/platform/mysqlx/mysqlx.go`**

```go
// Package mysqlx opens instrumented MySQL connection pools.
package mysqlx

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/XSAM/otelsql"
	"github.com/go-sql-driver/mysql"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"go.opentelemetry.io/otel/attribute"
)

// Open returns a traced pool, registers go_sql_* pool metrics labelled
// db_name=name, and waits up to 30s for MySQL to accept connections.
func Open(ctx context.Context, dsn, name string, reg prometheus.Registerer) (*sql.DB, error) {
	db, err := otelsql.Open("mysql", dsn, otelsql.WithAttributes(attribute.String("db.system.name", "mysql")))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)

	if err := reg.Register(collectors.NewDBStatsCollector(db, name)); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := pingUntil(ctx, db, 30*time.Second); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func pingUntil(ctx context.Context, db *sql.DB, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		err := db.PingContext(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("mysql not reachable: %w", err)
		case <-time.After(time.Second):
		}
	}
}

// IsDuplicateKey reports a unique-constraint violation (MySQL error 1062).
func IsDuplicateKey(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}
```

- [ ] **Step 5: Implement `internal/platform/grpcx/grpcx.go`**

```go
// Package grpcx builds gRPC servers and clients with Prometheus metrics,
// OTel tracing, health checks and panic recovery.
package grpcx

import (
	"context"
	"net"
	"runtime/debug"

	grpcprom "github.com/grpc-ecosystem/go-grpc-middleware/providers/prometheus"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/recovery"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	"paylens/internal/platform/obs"
)

var latencyBuckets = []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5}

type Server struct {
	*grpc.Server
	Health  *health.Server
	metrics *grpcprom.ServerMetrics
}

func NewServer(tel *obs.Telemetry) *Server {
	m := grpcprom.NewServerMetrics(grpcprom.WithServerHandlingTimeHistogram(grpcprom.WithHistogramBuckets(latencyBuckets)))
	tel.Registry.MustRegister(m)

	onPanic := func(ctx context.Context, p any) error {
		tel.Logger.ErrorContext(ctx, "panic in grpc handler", "panic", p, "stack", string(debug.Stack()))
		return status.Error(codes.Internal, "internal error")
	}
	s := grpc.NewServer(
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.ChainUnaryInterceptor(
			m.UnaryServerInterceptor(grpcprom.WithExemplarFromContext(obs.ExemplarLabels)),
			recovery.UnaryServerInterceptor(recovery.WithRecoveryHandlerContext(onPanic)),
		),
	)
	hs := health.NewServer()
	healthpb.RegisterHealthServer(s, hs)
	reflection.Register(s) // lets `buf curl` / grpcurl call services without proto files
	return &Server{Server: s, Health: hs, metrics: m}
}

// Serve pre-creates zero-valued series for every registered method, so
// rate() and absent() behave from the first scrape, then serves.
func (s *Server) Serve(lis net.Listener) error {
	s.metrics.InitializeMetrics(s.Server)
	return s.Server.Serve(lis)
}

// Dialer shares one set of client metrics across all outgoing connections.
type Dialer struct {
	metrics *grpcprom.ClientMetrics
}

func NewDialer(tel *obs.Telemetry) *Dialer {
	m := grpcprom.NewClientMetrics(grpcprom.WithClientHandlingTimeHistogram(grpcprom.WithHistogramBuckets(latencyBuckets)))
	tel.Registry.MustRegister(m)
	return &Dialer{metrics: m}
}

func (d *Dialer) Dial(target string, opts ...grpc.DialOption) (*grpc.ClientConn, error) {
	base := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
		grpc.WithChainUnaryInterceptor(d.metrics.UnaryClientInterceptor(grpcprom.WithExemplarFromContext(obs.ExemplarLabels))),
	}
	return grpc.NewClient(target, append(base, opts...)...)
}
```

- [ ] **Step 6: Implement `internal/platform/runner/runner.go`**

```go
// Package runner runs a service's long-lived components and shuts them all
// down gracefully on SIGINT/SIGTERM or when any of them fails.
package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"paylens/internal/platform/grpcx"
)

type Component struct {
	Name  string
	Start func() error // blocks; returns nil after a graceful Stop
	Stop  func(ctx context.Context) error
}

func Run(ctx context.Context, log *slog.Logger, comps ...Component) error {
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer cancel()

	g, gctx := errgroup.WithContext(ctx)
	for _, c := range comps {
		g.Go(func() error {
			log.Info("component starting", "component", c.Name)
			if err := c.Start(); err != nil {
				return fmt.Errorf("%s: %w", c.Name, err)
			}
			return nil
		})
	}
	g.Go(func() error {
		<-gctx.Done()
		log.Info("shutting down")
		sctx, scancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer scancel()
		var errs []error
		for i := len(comps) - 1; i >= 0; i-- {
			if err := comps[i].Stop(sctx); err != nil {
				errs = append(errs, fmt.Errorf("stop %s: %w", comps[i].Name, err))
			}
		}
		return errors.Join(errs...)
	})
	return g.Wait()
}

func HTTP(name string, srv *http.Server) Component {
	return Component{
		Name: name,
		Start: func() error {
			if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				return err
			}
			return nil
		},
		Stop: srv.Shutdown,
	}
}

func GRPC(name, addr string, s *grpcx.Server) Component {
	return Component{
		Name: name,
		Start: func() error {
			lis, err := net.Listen("tcp", addr)
			if err != nil {
				return err
			}
			return s.Serve(lis)
		},
		Stop: func(ctx context.Context) error {
			s.Health.Shutdown() // report NOT_SERVING first
			done := make(chan struct{})
			go func() { s.GracefulStop(); close(done) }()
			select {
			case <-done:
				return nil
			case <-ctx.Done():
				s.Stop()
				return ctx.Err()
			}
		},
	}
}

// Every calls fn immediately and then at each interval until stopped.
func Every(name string, interval time.Duration, fn func(context.Context)) Component {
	ctx, cancel := context.WithCancel(context.Background())
	return Component{
		Name: name,
		Start: func() error {
			t := time.NewTicker(interval)
			defer t.Stop()
			for {
				fn(ctx)
				select {
				case <-ctx.Done():
					return nil
				case <-t.C:
				}
			}
		},
		Stop: func(context.Context) error { cancel(); return nil },
	}
}
```

- [ ] **Step 7: Run tests**

Run: `go mod tidy && go test ./internal/platform/...`
Expected: PASS.

- [ ] **Step 8: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

> **Gate B** — run the gate and stop for user review.

## Phase C — Ledger (Tasks 8–10)

### Task 8: MySQL schema, seed data and the `infra` compose profile

**Files:**
- Create: `deploy/mysql/init/01-schema.sql`, `deploy/mysql/init/02-seed.sql`, `deploy/docker-compose.yml`

**Interfaces:**
- Produces: tables used by Tasks 9–12 exactly as below; seeded apps `1001`, `1002`, `1003` with keys `k1-<id>-<slug>` / `k2-<id>-<slug>`; wallet accounts for `SYSTEM/bank_clearing` and `MERCHANT/1001..1003`; MySQL on host `127.0.0.1:3306`.

- [ ] **Step 1: Write `deploy/mysql/init/01-schema.sql`**

```sql
CREATE DATABASE IF NOT EXISTS paylens_user;
CREATE DATABASE IF NOT EXISTS paylens_payment;
CREATE DATABASE IF NOT EXISTS paylens_wallet;

CREATE USER IF NOT EXISTS 'paylens'@'%' IDENTIFIED BY 'paylens';
GRANT ALL PRIVILEGES ON paylens_user.* TO 'paylens'@'%';
GRANT ALL PRIVILEGES ON paylens_payment.* TO 'paylens'@'%';
GRANT ALL PRIVILEGES ON paylens_wallet.* TO 'paylens'@'%';

USE paylens_user;

CREATE TABLE users (
  id            CHAR(36)     NOT NULL PRIMARY KEY,
  phone         VARCHAR(20)  NOT NULL,
  name          VARCHAR(100) NOT NULL,
  password_hash VARCHAR(100) NOT NULL,
  status        VARCHAR(16)  NOT NULL DEFAULT 'ACTIVE',
  failed_logins INT          NOT NULL DEFAULT 0,
  created_at    DATETIME(3)  NOT NULL,
  updated_at    DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  UNIQUE KEY uk_phone (phone)
);

USE paylens_payment;

CREATE TABLE apps (
  app_id     VARCHAR(32)  NOT NULL PRIMARY KEY,
  name       VARCHAR(100) NOT NULL,
  key1       VARCHAR(64)  NOT NULL,
  key2       VARCHAR(64)  NOT NULL,
  created_at DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
);

CREATE TABLE orders (
  id              BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
  order_token     CHAR(32)     NOT NULL,
  app_id          VARCHAR(32)  NOT NULL,
  app_trans_id    VARCHAR(40)  NOT NULL,
  app_user        VARCHAR(64)  NOT NULL,
  amount          BIGINT       NOT NULL,
  description     VARCHAR(255) NOT NULL DEFAULT '',
  callback_url    VARCHAR(512) NOT NULL DEFAULT '',
  status          VARCHAR(16)  NOT NULL,
  fail_reason     VARCHAR(64)  NOT NULL DEFAULT '',
  paid_by_user_id VARCHAR(64)  NOT NULL DEFAULT '',
  created_at      DATETIME(3)  NOT NULL,
  updated_at      DATETIME(3)  NOT NULL,
  UNIQUE KEY uk_order_token (order_token),
  UNIQUE KEY uk_app_trans (app_id, app_trans_id)
);

USE paylens_wallet;

CREATE TABLE accounts (
  id         BIGINT      NOT NULL AUTO_INCREMENT PRIMARY KEY,
  owner_type VARCHAR(16) NOT NULL,
  owner_id   VARCHAR(64) NOT NULL,
  balance    BIGINT      NOT NULL DEFAULT 0,
  currency   CHAR(3)     NOT NULL DEFAULT 'VND',
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  UNIQUE KEY uk_owner (owner_type, owner_id)
);

CREATE TABLE transfers (
  id              BIGINT      NOT NULL AUTO_INCREMENT PRIMARY KEY,
  type            VARCHAR(16) NOT NULL,
  ref             VARCHAR(64) NOT NULL,
  from_account_id BIGINT      NOT NULL,
  to_account_id   BIGINT      NOT NULL,
  amount          BIGINT      NOT NULL,
  created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  UNIQUE KEY uk_type_ref (type, ref)
);

CREATE TABLE ledger_entries (
  id          BIGINT      NOT NULL AUTO_INCREMENT PRIMARY KEY,
  transfer_id BIGINT      NOT NULL,
  account_id  BIGINT      NOT NULL,
  amount      BIGINT      NOT NULL,
  created_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  KEY idx_account (account_id, id),
  KEY idx_transfer (transfer_id)
);
```

- [ ] **Step 2: Write `deploy/mysql/init/02-seed.sql`**

```sql
-- Demo merchants. Keys are local-only test values.
INSERT INTO paylens_payment.apps (app_id, name, key1, key2) VALUES
  ('1001', 'Bean & Brew Coffee', 'k1-1001-bean-brew', 'k2-1001-bean-brew'),
  ('1002', 'QuickMart',          'k1-1002-quickmart', 'k2-1002-quickmart'),
  ('1003', 'BookNook',           'k1-1003-booknook',  'k2-1003-booknook');

-- bank_clearing mirrors money outside the wallet; it goes negative on topups
-- so that the sum of all balances stays exactly 0.
INSERT INTO paylens_wallet.accounts (owner_type, owner_id) VALUES
  ('SYSTEM',   'bank_clearing'),
  ('MERCHANT', '1001'),
  ('MERCHANT', '1002'),
  ('MERCHANT', '1003');
```

- [ ] **Step 3: Write `deploy/docker-compose.yml`** (only MySQL for now; Task 14 adds services)

```yaml
name: paylens

services:
  mysql:
    image: mysql:8.4
    profiles: [infra]
    environment:
      MYSQL_ROOT_PASSWORD: root
    ports:
      - "3306:3306"
    volumes:
      - mysql-data:/var/lib/mysql
      - ./mysql/init:/docker-entrypoint-initdb.d:ro
    healthcheck:
      # TCP ping fails during the init phase (networking is off), so the
      # container turns healthy only after init scripts have run.
      test: ["CMD", "mysqladmin", "ping", "-h", "127.0.0.1", "-uroot", "-proot"]
      interval: 5s
      timeout: 3s
      retries: 30
    mem_limit: 768m

volumes:
  mysql-data:
```

- [ ] **Step 4: Start and verify**

Run:
```bash
make up-infra
docker-compose -f deploy/docker-compose.yml -p paylens exec -T mysql \
  mysql -upaylens -ppaylens -e "SELECT app_id FROM paylens_payment.apps; SELECT owner_type, owner_id FROM paylens_wallet.accounts; SHOW TABLES FROM paylens_user;"
```
Expected: 3 apps, 4 accounts, table `users`. (Init scripts only run on an empty volume; after editing them use `make reset` then `make up-infra`.)

- [ ] **Step 5: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

### Task 9: Wallet core — domain, use cases, MySQL and metrics adapters

**Files:**
- Create: `internal/wallet/domain/wallet.go`, `internal/wallet/usecase/ports.go`, `internal/wallet/usecase/service.go`, `internal/wallet/adapter/mysql/repository.go`, `internal/wallet/adapter/prom/metrics.go`
- Test: `internal/wallet/domain/wallet_test.go`, `internal/wallet/usecase/service_test.go`, `internal/wallet/adapter/mysql/repository_integration_test.go`

**Layering:** `domain` imports only the standard library. `usecase` imports `domain` and declares the ports `Repository`, `Tx` and `Metrics`. `adapter/mysql` and `adapter/prom` implement those ports. Nothing imports an adapter except `cmd/wallet-svc`.

**Interfaces:**
- Consumes: `mysqlx.IsDuplicateKey`
- Produces:
  - `domain`:
    - types `OwnerType` (`OwnerUser="USER"`, `OwnerMerchant="MERCHANT"`, `OwnerSystem="SYSTEM"`), `Owner{Type OwnerType; ID string}`, `Account{ID int64; Owner Owner; Balance int64}`, `Entry{AccountID, Amount int64}`;
    - `TransferType` (`TransferTopup="TOPUP"`, `TransferPayment="PAYMENT"`), `Transfer{ID int64; Type TransferType; Ref string; FromID, ToID, Amount int64}` with `(Transfer).Matches(Transfer) bool`, `Transaction{TransferID int64; Type TransferType; Ref string; Amount int64; CreatedAt time.Time}`;
    - const `BankClearing = "bank_clearing"`;
    - errors `ErrInvalidArgument`, `ErrInsufficientFunds`, `ErrAccountNotFound`, `ErrRefConflict`;
    - `PlanTransfer(from, to Account, amount int64) ([]Entry, error)`.
  - `usecase`:
    - ports `Repository`, `Tx`, `Metrics` (exact signatures in Step 5);
    - `ErrDuplicateRef`;
    - result labels `ResultOK="ok"`, `ResultReplayed="replayed"`, `ResultInsufficientFunds="insufficient_funds"`, `ResultInvalid="invalid"`, `ResultAccountNotFound="account_not_found"`, `ResultRefConflict="ref_conflict"`, `ResultError="error"`;
    - `Result{TransferID, Balance int64; Replayed bool}`;
    - `NewService(repo Repository, m Metrics) *Service` with methods `OpenAccount(ctx, domain.Owner) (int64, error)`, `Topup(ctx, userID string, amount int64, ref string) (Result, error)`, `Pay(ctx, userID, appID string, amount int64, ref string) (Result, error)`, `GetBalance(ctx, userID string) (int64, error)`, `ListTransactions(ctx, userID string, limit int) ([]domain.Transaction, error)`, `CheckLedger(ctx) error`.
  - `adapter/mysql`: `NewRepository(db *sql.DB) *Repository`, which implements `usecase.Repository`.
  - `adapter/prom`: `New(reg prometheus.Registerer) *Metrics`, which implements `usecase.Metrics`. Metrics: `paylens_transfers_total{type,result}`, `paylens_transfer_amount_vnd_total{type}`, `paylens_ledger_imbalance`.

- [ ] **Step 1: Write the failing domain test** `internal/wallet/domain/wallet_test.go`

```go
package domain

import (
	"errors"
	"testing"
)

func TestPlanTransfer(t *testing.T) {
	user := Account{ID: 10, Owner: Owner{OwnerUser, "u1"}, Balance: 50_000}
	merchant := Account{ID: 2, Owner: Owner{OwnerMerchant, "1001"}}
	bank := Account{ID: 1, Owner: Owner{OwnerSystem, BankClearing}, Balance: -1_000_000}

	tests := []struct {
		name     string
		from, to Account
		amount   int64
		wantErr  error
	}{
		{"user pays merchant", user, merchant, 30_000, nil},
		{"user pays whole balance", user, merchant, 50_000, nil},
		{"insufficient funds", user, merchant, 50_001, ErrInsufficientFunds},
		{"system may go negative", bank, user, 100_000, nil},
		{"zero amount", user, merchant, 0, ErrInvalidArgument},
		{"negative amount", user, merchant, -1, ErrInvalidArgument},
		{"same account", user, user, 1, ErrInvalidArgument},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries, err := PlanTransfer(tt.from, tt.to, tt.amount)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			var sum int64
			for _, e := range entries {
				sum += e.Amount
			}
			if len(entries) != 2 || sum != 0 {
				t.Fatalf("entries %v must be two legs summing to 0", entries)
			}
			if entries[0] != (Entry{tt.from.ID, -tt.amount}) || entries[1] != (Entry{tt.to.ID, tt.amount}) {
				t.Fatalf("unexpected entries %v", entries)
			}
		})
	}
}

func TestTransferMatchesIgnoresID(t *testing.T) {
	a := Transfer{ID: 1, Type: TransferTopup, Ref: "r", FromID: 1, ToID: 2, Amount: 5}
	b := a
	b.ID = 0
	if !a.Matches(b) {
		t.Fatal("same money movement must match")
	}
	b.Amount = 6
	if a.Matches(b) {
		t.Fatal("different amount must not match")
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./internal/wallet/domain/`
Expected: FAIL — `undefined: Account`.

- [ ] **Step 3: Implement `internal/wallet/domain/wallet.go`**

```go
// Package domain holds the wallet's double-entry rules: every transfer writes
// two entries that sum to zero, so all balances together sum to zero.
package domain

import (
	"errors"
	"time"
)

// OwnerType says who owns an account.
type OwnerType string

const (
	OwnerUser     OwnerType = "USER"
	OwnerMerchant OwnerType = "MERCHANT"
	OwnerSystem   OwnerType = "SYSTEM"
)

// BankClearing is the SYSTEM account that funds topups.
const BankClearing = "bank_clearing"

// TransferType is the business reason for a transfer.
type TransferType string

const (
	TransferTopup   TransferType = "TOPUP"
	TransferPayment TransferType = "PAYMENT"
)

// Owner identifies an account by who owns it.
type Owner struct {
	Type OwnerType
	ID   string
}

// Account holds a balance in VND.
type Account struct {
	ID      int64
	Owner   Owner
	Balance int64
}

// Entry is one leg of a transfer.
type Entry struct {
	AccountID int64
	Amount    int64
}

// Transfer moves Amount between two accounts; (Type, Ref) is unique.
type Transfer struct {
	ID     int64
	Type   TransferType
	Ref    string
	FromID int64
	ToID   int64
	Amount int64
}

// Matches reports whether t and o move the same money, ignoring ids.
func (t Transfer) Matches(o Transfer) bool {
	return t.Type == o.Type && t.Ref == o.Ref && t.FromID == o.FromID && t.ToID == o.ToID && t.Amount == o.Amount
}

// Transaction is a transfer seen from one account.
type Transaction struct {
	TransferID int64
	Type       TransferType
	Ref        string
	Amount     int64 // signed: negative is money out
	CreatedAt  time.Time
}

var (
	ErrInvalidArgument   = errors.New("invalid argument")
	ErrInsufficientFunds = errors.New("insufficient funds")
	ErrAccountNotFound   = errors.New("account not found")
	ErrRefConflict       = errors.New("ref already used with different parameters")
)

// PlanTransfer returns the two entries moving amount between accounts.
// SYSTEM accounts may go negative: they mirror money held outside the wallet.
func PlanTransfer(from, to Account, amount int64) ([]Entry, error) {
	if amount <= 0 || from.ID == to.ID {
		return nil, ErrInvalidArgument
	}
	if from.Owner.Type != OwnerSystem && from.Balance < amount {
		return nil, ErrInsufficientFunds
	}
	return []Entry{{AccountID: from.ID, Amount: -amount}, {AccountID: to.ID, Amount: amount}}, nil
}
```

- [ ] **Step 4: Run domain tests**

Run: `go test ./internal/wallet/domain/`
Expected: PASS.

- [ ] **Step 5: Write the ports** `internal/wallet/usecase/ports.go`

```go
package usecase

import (
	"context"
	"errors"

	"paylens/internal/wallet/domain"
)

// ErrDuplicateRef is returned by Tx.SaveTransfer when a concurrent
// transaction already stored the same (type, ref).
var ErrDuplicateRef = errors.New("duplicate transfer ref")

// Repository persists accounts and transfers. Missing accounts are
// reported as domain.ErrAccountNotFound.
type Repository interface {
	OpenAccount(ctx context.Context, owner domain.Owner) (int64, error)
	Balance(ctx context.Context, owner domain.Owner) (int64, error)
	Transactions(ctx context.Context, owner domain.Owner, limit int) ([]domain.Transaction, error)
	SumBalances(ctx context.Context) (int64, error)
	// InTx runs fn in one transaction and commits only if fn returns nil.
	InTx(ctx context.Context, fn func(Tx) error) error
}

// Tx is what a transfer needs inside one transaction.
type Tx interface {
	AccountID(ctx context.Context, owner domain.Owner) (int64, error)
	// LockAccounts row-locks both accounts in ascending id order, so two
	// transfers over the same pair cannot deadlock.
	LockAccounts(ctx context.Context, a, b int64) (map[int64]domain.Account, error)
	FindTransfer(ctx context.Context, typ domain.TransferType, ref string) (domain.Transfer, bool, error)
	// SaveTransfer stores t and its entries and applies them to balances.
	SaveTransfer(ctx context.Context, t domain.Transfer, entries []domain.Entry) (int64, error)
}

// Metrics records business outcomes.
type Metrics interface {
	TransferDone(typ domain.TransferType, amount int64, result string)
	LedgerImbalance(sum int64)
}
```

- [ ] **Step 6: Write the failing use-case test** `internal/wallet/usecase/service_test.go`

This test shows why the use case depends on ports. Without a database, it reproduces the race where two requests with the same ref both pass `FindTransfer`.

```go
package usecase

import (
	"context"
	"testing"

	"paylens/internal/wallet/domain"
)

type fakeRepo struct {
	Repository // methods this test does not use stay nil
	tx         *fakeTx
	calls      int
}

func (r *fakeRepo) InTx(_ context.Context, fn func(Tx) error) error {
	r.calls++
	return fn(r.tx)
}

type fakeTx struct {
	accounts     []domain.Account
	saved        []domain.Transfer
	racingInsert bool
}

func (f *fakeTx) AccountID(_ context.Context, o domain.Owner) (int64, error) {
	for _, a := range f.accounts {
		if a.Owner == o {
			return a.ID, nil
		}
	}
	return 0, domain.ErrAccountNotFound
}

func (f *fakeTx) LockAccounts(_ context.Context, a, b int64) (map[int64]domain.Account, error) {
	out := map[int64]domain.Account{}
	for _, acc := range f.accounts {
		if acc.ID == a || acc.ID == b {
			out[acc.ID] = acc
		}
	}
	return out, nil
}

func (f *fakeTx) FindTransfer(_ context.Context, typ domain.TransferType, ref string) (domain.Transfer, bool, error) {
	for _, t := range f.saved {
		if t.Type == typ && t.Ref == ref {
			return t, true, nil
		}
	}
	return domain.Transfer{}, false, nil
}

func (f *fakeTx) SaveTransfer(_ context.Context, t domain.Transfer, _ []domain.Entry) (int64, error) {
	t.ID = int64(len(f.saved) + 1)
	f.saved = append(f.saved, t)
	if f.racingInsert {
		f.racingInsert = false
		return 0, ErrDuplicateRef // a concurrent request committed this ref first
	}
	return t.ID, nil
}

type nopMetrics struct{}

func (nopMetrics) TransferDone(domain.TransferType, int64, string) {}
func (nopMetrics) LedgerImbalance(int64)                           {}

func TestTransferReplaysAfterConcurrentDuplicate(t *testing.T) {
	tx := &fakeTx{
		accounts: []domain.Account{
			{ID: 1, Owner: domain.Owner{Type: domain.OwnerSystem, ID: domain.BankClearing}},
			{ID: 2, Owner: domain.Owner{Type: domain.OwnerUser, ID: "u1"}},
		},
		racingInsert: true,
	}
	repo := &fakeRepo{tx: tx}
	res, err := NewService(repo, nopMetrics{}).Topup(context.Background(), "u1", 5_000, "ref-1")
	if err != nil || !res.Replayed || res.TransferID != 1 {
		t.Fatalf("Topup = %+v, %v; want replay of transfer 1", res, err)
	}
	if repo.calls != 2 {
		t.Fatalf("transactions = %d, want 2 (one retry)", repo.calls)
	}
}
```

- [ ] **Step 7: Run to verify it fails**

Run: `go test ./internal/wallet/usecase/`
Expected: FAIL — `undefined: NewService`.

- [ ] **Step 8: Implement `internal/wallet/usecase/service.go`**

```go
// Package usecase implements the wallet's application services on top of
// the ports declared in ports.go.
package usecase

import (
	"context"
	"errors"

	"paylens/internal/wallet/domain"
)

// Transfer results, used as a bounded metric label.
const (
	ResultOK                = "ok"
	ResultReplayed          = "replayed"
	ResultInsufficientFunds = "insufficient_funds"
	ResultInvalid           = "invalid"
	ResultAccountNotFound   = "account_not_found"
	ResultRefConflict       = "ref_conflict"
	ResultError             = "error"
)

// Service runs wallet use cases.
type Service struct {
	repo    Repository
	metrics Metrics
}

// NewService returns a Service using repo for storage.
func NewService(repo Repository, m Metrics) *Service {
	return &Service{repo: repo, metrics: m}
}

// Result reports the transfer and the user's balance after it.
type Result struct {
	TransferID int64
	Balance    int64
	Replayed   bool // ref was already processed; nothing moved this time
}

type transferSpec struct {
	typ      domain.TransferType
	from, to domain.Owner
	user     domain.Owner // whose balance is reported back
	amount   int64
	ref      string
}

// OpenAccount creates the owner's account, or returns the existing one.
func (s *Service) OpenAccount(ctx context.Context, owner domain.Owner) (int64, error) {
	if owner.ID == "" {
		return 0, domain.ErrInvalidArgument
	}
	return s.repo.OpenAccount(ctx, owner)
}

// Topup moves money from bank clearing to the user. Idempotent on ref.
func (s *Service) Topup(ctx context.Context, userID string, amount int64, ref string) (Result, error) {
	user := domain.Owner{Type: domain.OwnerUser, ID: userID}
	bank := domain.Owner{Type: domain.OwnerSystem, ID: domain.BankClearing}
	return s.transfer(ctx, transferSpec{typ: domain.TransferTopup, from: bank, to: user, user: user, amount: amount, ref: ref})
}

// Pay moves money from the user to the merchant app. Idempotent on ref.
func (s *Service) Pay(ctx context.Context, userID, appID string, amount int64, ref string) (Result, error) {
	user := domain.Owner{Type: domain.OwnerUser, ID: userID}
	merchant := domain.Owner{Type: domain.OwnerMerchant, ID: appID}
	return s.transfer(ctx, transferSpec{typ: domain.TransferPayment, from: user, to: merchant, user: user, amount: amount, ref: ref})
}

func (s *Service) transfer(ctx context.Context, sp transferSpec) (res Result, err error) {
	defer func() { s.metrics.TransferDone(sp.typ, sp.amount, transferResult(res, err)) }()
	if sp.amount <= 0 || sp.ref == "" || sp.user.ID == "" {
		return Result{}, domain.ErrInvalidArgument
	}
	// Two requests with the same ref can both pass FindTransfer; the loser
	// gets ErrDuplicateRef on insert and one retry replays the winner.
	res, err = s.transferOnce(ctx, sp)
	if errors.Is(err, ErrDuplicateRef) {
		res, err = s.transferOnce(ctx, sp)
	}
	return res, err
}

func (s *Service) transferOnce(ctx context.Context, sp transferSpec) (Result, error) {
	var res Result
	err := s.repo.InTx(ctx, func(tx Tx) error {
		fromID, err := tx.AccountID(ctx, sp.from)
		if err != nil {
			return err
		}
		toID, err := tx.AccountID(ctx, sp.to)
		if err != nil {
			return err
		}
		accts, err := tx.LockAccounts(ctx, fromID, toID)
		if err != nil {
			return err
		}
		userAcct := accts[fromID]
		if sp.user == sp.to {
			userAcct = accts[toID]
		}

		want := domain.Transfer{Type: sp.typ, Ref: sp.ref, FromID: fromID, ToID: toID, Amount: sp.amount}
		prev, found, err := tx.FindTransfer(ctx, sp.typ, sp.ref)
		if err != nil {
			return err
		}
		if found {
			if !prev.Matches(want) {
				return domain.ErrRefConflict
			}
			res = Result{TransferID: prev.ID, Balance: userAcct.Balance, Replayed: true}
			return nil
		}

		entries, err := domain.PlanTransfer(accts[fromID], accts[toID], sp.amount)
		if err != nil {
			return err
		}
		id, err := tx.SaveTransfer(ctx, want, entries)
		if err != nil {
			return err
		}
		balance := userAcct.Balance
		for _, e := range entries {
			if e.AccountID == userAcct.ID {
				balance += e.Amount
			}
		}
		res = Result{TransferID: id, Balance: balance}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	return res, nil
}

// GetBalance returns the user's balance.
func (s *Service) GetBalance(ctx context.Context, userID string) (int64, error) {
	return s.repo.Balance(ctx, domain.Owner{Type: domain.OwnerUser, ID: userID})
}

// ListTransactions returns the user's latest transactions, newest first.
func (s *Service) ListTransactions(ctx context.Context, userID string, limit int) ([]domain.Transaction, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return s.repo.Transactions(ctx, domain.Owner{Type: domain.OwnerUser, ID: userID}, limit)
}

// CheckLedger publishes the sum of all balances, which must always be 0.
func (s *Service) CheckLedger(ctx context.Context) error {
	sum, err := s.repo.SumBalances(ctx)
	if err != nil {
		return err
	}
	s.metrics.LedgerImbalance(sum)
	return nil
}

func transferResult(res Result, err error) string {
	switch {
	case err == nil && res.Replayed:
		return ResultReplayed
	case err == nil:
		return ResultOK
	case errors.Is(err, domain.ErrInsufficientFunds):
		return ResultInsufficientFunds
	case errors.Is(err, domain.ErrInvalidArgument):
		return ResultInvalid
	case errors.Is(err, domain.ErrAccountNotFound):
		return ResultAccountNotFound
	case errors.Is(err, domain.ErrRefConflict):
		return ResultRefConflict
	default:
		return ResultError
	}
}
```

- [ ] **Step 9: Run use-case tests**

Run: `go test ./internal/wallet/usecase/`
Expected: PASS.

- [ ] **Step 10: Implement `internal/wallet/adapter/prom/metrics.go`**

```go
// Package prom exposes wallet business metrics to Prometheus.
package prom

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"paylens/internal/wallet/domain"
	"paylens/internal/wallet/usecase"
)

// Metrics implements usecase.Metrics.
type Metrics struct {
	transfers *prometheus.CounterVec
	amount    *prometheus.CounterVec
	imbalance prometheus.Gauge
}

// New registers the wallet metrics on reg.
func New(reg prometheus.Registerer) *Metrics {
	f := promauto.With(reg)
	return &Metrics{
		transfers: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_transfers_total",
			Help: "Wallet transfers by type and result.",
		}, []string{"type", "result"}),
		amount: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_transfer_amount_vnd_total",
			Help: "Money moved by newly committed transfers, in VND.",
		}, []string{"type"}),
		imbalance: f.NewGauge(prometheus.GaugeOpts{
			Name: "paylens_ledger_imbalance",
			Help: "Sum of all account balances in VND. A double-entry ledger keeps it at 0.",
		}),
	}
}

// TransferDone counts a transfer; money moved is added only when it committed.
func (m *Metrics) TransferDone(typ domain.TransferType, amount int64, result string) {
	m.transfers.WithLabelValues(string(typ), result).Inc()
	if result == usecase.ResultOK {
		m.amount.WithLabelValues(string(typ)).Add(float64(amount))
	}
}

// LedgerImbalance publishes the latest sum of all balances.
func (m *Metrics) LedgerImbalance(sum int64) {
	m.imbalance.Set(float64(sum))
}
```

- [ ] **Step 11: Write the failing integration test** `internal/wallet/adapter/mysql/repository_integration_test.go`

It drives the real use case over the real repository. That is the only way to prove the locking and the uniqueness constraints.

```go
package mysql_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	"paylens/internal/wallet/adapter/mysql"
	"paylens/internal/wallet/domain"
	"paylens/internal/wallet/usecase"
)

type nopMetrics struct{}

func (nopMetrics) TransferDone(domain.TransferType, int64, string) {}
func (nopMetrics) LedgerImbalance(int64)                           {}

// Integration tests need `make up-infra` and run via `make test-integration`.
func newTestService(t *testing.T) (*usecase.Service, *sql.DB) {
	t.Helper()
	base := os.Getenv("PAYLENS_TEST_MYSQL")
	if base == "" {
		t.Skip("PAYLENS_TEST_MYSQL not set; run `make up-infra test-integration`")
	}
	db, err := sql.Open("mysql", base+"/paylens_wallet?parseTime=true&loc=UTC")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(20)
	t.Cleanup(func() { _ = db.Close() })
	return usecase.NewService(mysql.NewRepository(db), nopMetrics{}), db
}

func uniq(prefix string) string { return prefix + "-" + uuid.NewString()[:8] }

func openPair(t *testing.T, s *usecase.Service) (user, app string) {
	t.Helper()
	ctx := context.Background()
	user, app = uniq("user"), uniq("app")
	if _, err := s.OpenAccount(ctx, domain.Owner{Type: domain.OwnerUser, ID: user}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenAccount(ctx, domain.Owner{Type: domain.OwnerMerchant, ID: app}); err != nil {
		t.Fatal(err)
	}
	return user, app
}

func TestIntegrationTopupThenPay(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	user, app := openPair(t, s)

	if r, err := s.Topup(ctx, user, 100_000, uniq("topup")); err != nil || r.Balance != 100_000 {
		t.Fatalf("topup = %+v, %v", r, err)
	}
	if r, err := s.Pay(ctx, user, app, 30_000, uniq("order")); err != nil || r.Balance != 70_000 {
		t.Fatalf("pay = %+v, %v", r, err)
	}
	if _, err := s.Pay(ctx, user, app, 80_000, uniq("order")); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Fatalf("overdraft err = %v", err)
	}
	txs, err := s.ListTransactions(ctx, user, 10)
	if err != nil || len(txs) != 2 || txs[0].Amount != -30_000 || txs[1].Amount != 100_000 {
		t.Fatalf("transactions = %+v, %v", txs, err)
	}
	if b, err := s.GetBalance(ctx, user); err != nil || b != 70_000 {
		t.Fatalf("balance = %d, %v", b, err)
	}
	if _, err := s.GetBalance(ctx, uniq("nobody")); !errors.Is(err, domain.ErrAccountNotFound) {
		t.Fatalf("missing account err = %v", err)
	}
}

func TestIntegrationIdempotentRef(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	user, _ := openPair(t, s)
	ref := uniq("topup")

	first, err := s.Topup(ctx, user, 50_000, ref)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.Topup(ctx, user, 50_000, ref)
	if err != nil || !again.Replayed || again.TransferID != first.TransferID || again.Balance != 50_000 {
		t.Fatalf("replay = %+v, %v", again, err)
	}
	if _, err := s.Topup(ctx, user, 60_000, ref); !errors.Is(err, domain.ErrRefConflict) {
		t.Fatalf("conflicting replay err = %v", err)
	}
}

func TestIntegrationOpenAccountIsIdempotent(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	owner := domain.Owner{Type: domain.OwnerUser, ID: uniq("user")}
	a, err1 := s.OpenAccount(ctx, owner)
	b, err2 := s.OpenAccount(ctx, owner)
	if err1 != nil || err2 != nil || a != b {
		t.Fatalf("ids %d, %d errs %v %v", a, b, err1, err2)
	}
}

func TestIntegrationConcurrentPaysNeverOverdraw(t *testing.T) {
	s, db := newTestService(t)
	ctx := context.Background()
	user, app := openPair(t, s)
	if _, err := s.Topup(ctx, user, 1_000_000, uniq("topup")); err != nil {
		t.Fatal(err)
	}

	var ok, insufficient atomic.Int64
	var wg sync.WaitGroup
	for range 120 {
		wg.Go(func() {
			_, err := s.Pay(ctx, user, app, 10_000, uniq("order"))
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, domain.ErrInsufficientFunds):
				insufficient.Add(1)
			default:
				t.Errorf("pay: %v", err)
			}
		})
	}
	wg.Wait()

	if ok.Load() != 100 || insufficient.Load() != 20 {
		t.Fatalf("ok=%d insufficient=%d, want 100/20", ok.Load(), insufficient.Load())
	}
	var sum int64
	if err := db.QueryRowContext(ctx, `SELECT CAST(COALESCE(SUM(balance), 0) AS SIGNED) FROM accounts`).Scan(&sum); err != nil || sum != 0 {
		t.Fatalf("ledger sum = %d, %v", sum, err)
	}
}
```

- [ ] **Step 12: Run to verify it fails**

Run: `go mod tidy; make up-infra && make test-integration`
Expected: FAIL to compile — `undefined: mysql.NewRepository`.

- [ ] **Step 13: Implement `internal/wallet/adapter/mysql/repository.go`**

```go
// Package mysql implements the wallet repository on MySQL.
package mysql

import (
	"context"
	"database/sql"
	"errors"

	"paylens/internal/platform/mysqlx"
	"paylens/internal/wallet/domain"
	"paylens/internal/wallet/usecase"
)

var _ usecase.Repository = (*Repository)(nil)

// Repository implements usecase.Repository.
type Repository struct {
	db *sql.DB
}

// NewRepository returns a Repository on db (database paylens_wallet).
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// OpenAccount inserts the account or returns the existing id.
func (r *Repository) OpenAccount(ctx context.Context, owner domain.Owner) (int64, error) {
	// LAST_INSERT_ID(id) makes the existing id come back on duplicates.
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO accounts (owner_type, owner_id) VALUES (?, ?)
		 ON DUPLICATE KEY UPDATE id = LAST_INSERT_ID(id)`, owner.Type, owner.ID)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Balance returns the owner's balance.
func (r *Repository) Balance(ctx context.Context, owner domain.Owner) (int64, error) {
	var b int64
	err := r.db.QueryRowContext(ctx,
		`SELECT balance FROM accounts WHERE owner_type = ? AND owner_id = ?`, owner.Type, owner.ID).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, domain.ErrAccountNotFound
	}
	return b, err
}

// Transactions returns the owner's latest ledger entries, newest first.
func (r *Repository) Transactions(ctx context.Context, owner domain.Owner, limit int) ([]domain.Transaction, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT t.id, t.type, t.ref, e.amount, t.created_at
		   FROM accounts a
		   JOIN ledger_entries e ON e.account_id = a.id
		   JOIN transfers t ON t.id = e.transfer_id
		  WHERE a.owner_type = ? AND a.owner_id = ?
		  ORDER BY e.id DESC
		  LIMIT ?`, owner.Type, owner.ID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Transaction
	for rows.Next() {
		var tr domain.Transaction
		if err := rows.Scan(&tr.TransferID, &tr.Type, &tr.Ref, &tr.Amount, &tr.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, tr)
	}
	return out, rows.Err()
}

// SumBalances returns the sum of every account balance.
func (r *Repository) SumBalances(ctx context.Context) (int64, error) {
	var sum int64
	err := r.db.QueryRowContext(ctx, `SELECT CAST(COALESCE(SUM(balance), 0) AS SIGNED) FROM accounts`).Scan(&sum)
	return sum, err
}

// InTx runs fn in one transaction and commits only if fn returns nil.
func (r *Repository) InTx(ctx context.Context, fn func(usecase.Tx) error) error {
	sqlTx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx{sqlTx}); err != nil {
		_ = sqlTx.Rollback()
		return err
	}
	return sqlTx.Commit()
}

type tx struct {
	tx *sql.Tx
}

func (t tx) AccountID(ctx context.Context, o domain.Owner) (int64, error) {
	var id int64
	err := t.tx.QueryRowContext(ctx,
		`SELECT id FROM accounts WHERE owner_type = ? AND owner_id = ?`, o.Type, o.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, domain.ErrAccountNotFound
	}
	return id, err
}

func (t tx) LockAccounts(ctx context.Context, a, b int64) (map[int64]domain.Account, error) {
	rows, err := t.tx.QueryContext(ctx,
		`SELECT id, owner_type, owner_id, balance FROM accounts WHERE id IN (?, ?) ORDER BY id FOR UPDATE`, a, b)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]domain.Account, 2)
	for rows.Next() {
		var acc domain.Account
		if err := rows.Scan(&acc.ID, &acc.Owner.Type, &acc.Owner.ID, &acc.Balance); err != nil {
			return nil, err
		}
		out[acc.ID] = acc
	}
	return out, rows.Err()
}

func (t tx) FindTransfer(ctx context.Context, typ domain.TransferType, ref string) (domain.Transfer, bool, error) {
	tr := domain.Transfer{Type: typ, Ref: ref}
	err := t.tx.QueryRowContext(ctx,
		`SELECT id, from_account_id, to_account_id, amount FROM transfers WHERE type = ? AND ref = ?`, typ, ref).
		Scan(&tr.ID, &tr.FromID, &tr.ToID, &tr.Amount)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Transfer{}, false, nil
	}
	return tr, err == nil, err
}

func (t tx) SaveTransfer(ctx context.Context, tr domain.Transfer, entries []domain.Entry) (int64, error) {
	res, err := t.tx.ExecContext(ctx,
		`INSERT INTO transfers (type, ref, from_account_id, to_account_id, amount) VALUES (?, ?, ?, ?, ?)`,
		tr.Type, tr.Ref, tr.FromID, tr.ToID, tr.Amount)
	if mysqlx.IsDuplicateKey(err) {
		return 0, usecase.ErrDuplicateRef
	}
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		if _, err := t.tx.ExecContext(ctx,
			`INSERT INTO ledger_entries (transfer_id, account_id, amount) VALUES (?, ?, ?)`, id, e.AccountID, e.Amount); err != nil {
			return 0, err
		}
		if _, err := t.tx.ExecContext(ctx,
			`UPDATE accounts SET balance = balance + ? WHERE id = ?`, e.Amount, e.AccountID); err != nil {
			return 0, err
		}
	}
	return id, nil
}
```

- [ ] **Step 14: Run all wallet tests**

Run: `go mod tidy && go test ./internal/wallet/... && make test-integration`
Expected: PASS. The integration tests must actually run, not skip; confirm with `-v` if unsure.

- [ ] **Step 15: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

### Task 10: wallet-svc gRPC adapter and binary

**Files:**
- Create: `internal/wallet/adapter/grpc/server.go`, `cmd/wallet-svc/main.go`
- Test: `internal/wallet/adapter/grpc/server_test.go`

**Interfaces:**
- Consumes: `usecase.Service`, `domain` errors (Task 9), plus `apierr`, `grpcx`, `runner`, `config`, `mysqlx`, `obs`.
- Produces:
  - `grpc.NewServer(svc *usecase.Service, log *slog.Logger) *Server`, which implements `walletv1.WalletServiceServer`. Importers alias the package as `walletgrpc`.
  - Binary `cmd/wallet-svc`, configured by env:
    - `SERVICE_NAME`
    - `MYSQL_DSN` (required)
    - `GRPC_ADDR` (default `:9090`)
    - `HTTP_ADDR` (default `:8080`)
    - `LEDGER_CHECK_INTERVAL` (default `30s`)
- Error mapping (domain error → gRPC code / apierr reason):

| Domain error | gRPC code | Reason |
|---|---|---|
| `ErrInvalidArgument` | InvalidArgument | `INVALID_ARGUMENT` |
| `ErrInsufficientFunds` | FailedPrecondition | `INSUFFICIENT_FUNDS` |
| `ErrAccountNotFound` | NotFound | `ACCOUNT_NOT_FOUND` |
| `ErrRefConflict` | AlreadyExists | `REF_CONFLICT` |
| anything else | `apierr.Unexpected` | — |

- [ ] **Step 1: Write the failing test** `internal/wallet/adapter/grpc/server_test.go`

```go
package grpc

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"paylens/internal/platform/apierr"
	"paylens/internal/wallet/domain"
)

func TestToStatus(t *testing.T) {
	s := NewServer(nil, slog.New(slog.DiscardHandler))
	tests := []struct {
		err    error
		code   codes.Code
		reason string
	}{
		{domain.ErrInvalidArgument, codes.InvalidArgument, apierr.InvalidArgument},
		{domain.ErrInsufficientFunds, codes.FailedPrecondition, apierr.InsufficientFunds},
		{domain.ErrAccountNotFound, codes.NotFound, apierr.AccountNotFound},
		{domain.ErrRefConflict, codes.AlreadyExists, apierr.RefConflict},
		{errors.New("sql: boom"), codes.Internal, ""},
	}
	for _, tt := range tests {
		err := s.toStatus(context.Background(), tt.err)
		if status.Code(err) != tt.code || apierr.ReasonOf(err) != tt.reason {
			t.Errorf("toStatus(%v) = %v / %q", tt.err, status.Code(err), apierr.ReasonOf(err))
		}
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./internal/wallet/adapter/grpc/`
Expected: FAIL — `undefined: NewServer`.

- [ ] **Step 3: Implement `internal/wallet/adapter/grpc/server.go`**

```go
// Package grpc exposes the wallet use cases as walletv1.WalletService.
package grpc

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	walletv1 "paylens/gen/paylens/wallet/v1"
	"paylens/internal/platform/apierr"
	"paylens/internal/wallet/domain"
	"paylens/internal/wallet/usecase"
)

// Server implements walletv1.WalletServiceServer.
type Server struct {
	walletv1.UnimplementedWalletServiceServer
	svc *usecase.Service
	log *slog.Logger
}

// NewServer returns a Server backed by svc.
func NewServer(svc *usecase.Service, log *slog.Logger) *Server {
	return &Server{svc: svc, log: log}
}

// SYSTEM accounts are seeded, never opened over the API.
var ownerTypes = map[walletv1.OwnerType]domain.OwnerType{
	walletv1.OwnerType_OWNER_TYPE_USER:     domain.OwnerUser,
	walletv1.OwnerType_OWNER_TYPE_MERCHANT: domain.OwnerMerchant,
}

func (s *Server) OpenAccount(ctx context.Context, req *walletv1.OpenAccountRequest) (*walletv1.OpenAccountResponse, error) {
	t, ok := ownerTypes[req.GetOwnerType()]
	if !ok {
		return nil, s.toStatus(ctx, domain.ErrInvalidArgument)
	}
	id, err := s.svc.OpenAccount(ctx, domain.Owner{Type: t, ID: req.GetOwnerId()})
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &walletv1.OpenAccountResponse{AccountId: id}, nil
}

func (s *Server) Topup(ctx context.Context, req *walletv1.TopupRequest) (*walletv1.TopupResponse, error) {
	r, err := s.svc.Topup(ctx, req.GetUserId(), req.GetAmount(), req.GetRef())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &walletv1.TopupResponse{TransferId: r.TransferID, Balance: r.Balance}, nil
}

func (s *Server) Pay(ctx context.Context, req *walletv1.PayRequest) (*walletv1.PayResponse, error) {
	r, err := s.svc.Pay(ctx, req.GetUserId(), req.GetAppId(), req.GetAmount(), req.GetRef())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &walletv1.PayResponse{TransferId: r.TransferID, Balance: r.Balance}, nil
}

func (s *Server) GetBalance(ctx context.Context, req *walletv1.GetBalanceRequest) (*walletv1.GetBalanceResponse, error) {
	b, err := s.svc.GetBalance(ctx, req.GetUserId())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &walletv1.GetBalanceResponse{Balance: b, Currency: "VND"}, nil
}

func (s *Server) ListTransactions(ctx context.Context, req *walletv1.ListTransactionsRequest) (*walletv1.ListTransactionsResponse, error) {
	txs, err := s.svc.ListTransactions(ctx, req.GetUserId(), int(req.GetLimit()))
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	out := make([]*walletv1.Transaction, 0, len(txs))
	for _, t := range txs {
		out = append(out, &walletv1.Transaction{
			TransferId: t.TransferID,
			Type:       string(t.Type),
			Ref:        t.Ref,
			Amount:     t.Amount,
			CreatedAt:  timestamppb.New(t.CreatedAt),
		})
	}
	return &walletv1.ListTransactionsResponse{Transactions: out}, nil
}

func (s *Server) toStatus(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalidArgument):
		return apierr.New(codes.InvalidArgument, apierr.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrInsufficientFunds):
		return apierr.New(codes.FailedPrecondition, apierr.InsufficientFunds, err.Error())
	case errors.Is(err, domain.ErrAccountNotFound):
		return apierr.New(codes.NotFound, apierr.AccountNotFound, err.Error())
	case errors.Is(err, domain.ErrRefConflict):
		return apierr.New(codes.AlreadyExists, apierr.RefConflict, err.Error())
	default:
		return apierr.Unexpected(ctx, s.log, err)
	}
}
```

- [ ] **Step 4: Run test**

Run: `go test ./internal/wallet/adapter/grpc/`
Expected: PASS.

- [ ] **Step 5: Implement `cmd/wallet-svc/main.go`** (composition root)

```go
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	walletv1 "paylens/gen/paylens/wallet/v1"
	"paylens/internal/platform/config"
	"paylens/internal/platform/grpcx"
	"paylens/internal/platform/mysqlx"
	"paylens/internal/platform/obs"
	"paylens/internal/platform/runner"
	walletgrpc "paylens/internal/wallet/adapter/grpc"
	walletmysql "paylens/internal/wallet/adapter/mysql"
	"paylens/internal/wallet/adapter/prom"
	"paylens/internal/wallet/usecase"
)

type settings struct {
	config.Common
	GRPCAddr            string        `env:"GRPC_ADDR" envDefault:":9090"`
	MySQLDSN            string        `env:"MYSQL_DSN,required,notEmpty"`
	LedgerCheckInterval time.Duration `env:"LEDGER_CHECK_INTERVAL" envDefault:"30s"`
}

func main() {
	if err := run(); err != nil {
		slog.Error("wallet-svc exited", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()
	cfg, err := config.Load[settings]()
	if err != nil {
		return err
	}
	tel, err := obs.Setup(ctx, cfg.Obs())
	if err != nil {
		return err
	}
	defer tel.Shutdown(context.Background()) //nolint:errcheck

	db, err := mysqlx.Open(ctx, cfg.MySQLDSN, "wallet", tel.Registry)
	if err != nil {
		return err
	}
	defer db.Close()

	svc := usecase.NewService(walletmysql.NewRepository(db), prom.New(tel.Registry))
	gs := grpcx.NewServer(tel)
	walletv1.RegisterWalletServiceServer(gs, walletgrpc.NewServer(svc, tel.Logger))
	admin := &http.Server{Addr: cfg.HTTPAddr, Handler: obs.AdminHandler(tel, db.PingContext), ReadHeaderTimeout: 5 * time.Second}

	return runner.Run(ctx, tel.Logger,
		runner.GRPC("grpc", cfg.GRPCAddr, gs),
		runner.HTTP("admin", admin),
		runner.Every("ledger-check", cfg.LedgerCheckInterval, func(ctx context.Context) {
			if err := svc.CheckLedger(ctx); err != nil {
				tel.Logger.ErrorContext(ctx, "ledger check failed", "err", err)
			}
		}),
	)
}
```

- [ ] **Step 6: Run it against the compose MySQL and call it**

Terminal (background):
```bash
SERVICE_NAME=wallet-svc GRPC_ADDR=:19093 HTTP_ADDR=:18083 \
MYSQL_DSN='paylens:paylens@tcp(127.0.0.1:3306)/paylens_wallet?parseTime=true&loc=UTC' \
go run ./cmd/wallet-svc
```
Then:
```bash
buf curl --protocol grpc --http2-prior-knowledge \
  --data '{"owner_type":"OWNER_TYPE_USER","owner_id":"manual-1"}' \
  http://localhost:19093/paylens.wallet.v1.WalletService/OpenAccount
buf curl --protocol grpc --http2-prior-knowledge \
  --data '{"user_id":"manual-1","amount":"5000","ref":"manual-topup-1"}' \
  http://localhost:19093/paylens.wallet.v1.WalletService/Topup
curl -s localhost:18083/metrics | grep -E '^paylens_(ledger_imbalance|transfers_total)'
curl -s localhost:18083/readyz
```
Expected:
- OpenAccount returns an `accountId`.
- Topup returns `"balance": "5000"`.
- `/metrics` shows `paylens_ledger_imbalance 0` and `paylens_transfers_total{result="ok",type="TOPUP"} 1`.
- `/readyz` returns `ok`.

Stop the process (Ctrl-C) and confirm it logs a clean "shutting down" line.

- [ ] **Step 7: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

> **Gate C** — run the gate and stop for user review.

## Phase D — Domain services (Tasks 11–12)

### Task 11: user-svc — registration, login lockout, JWT

**Files:**
- Create:
  - `internal/user/domain/user.go`
  - `internal/user/usecase/ports.go`, `internal/user/usecase/service.go`
  - `internal/user/adapter/mysql/repository.go`
  - `internal/user/adapter/walletclient/client.go`
  - `internal/user/adapter/prom/metrics.go`
  - `internal/user/adapter/grpc/server.go`
  - `cmd/user-svc/main.go`
- Test: `internal/user/domain/user_test.go`, `internal/user/usecase/service_test.go`, `internal/user/adapter/grpc/server_test.go`

**Layering:**
- `domain` imports only the standard library.
- `usecase` imports `domain` and bcrypt (a pure hashing library with no I/O), and declares the ports `Repository`, `WalletClient`, `TokenIssuer` and `Metrics`. `*authjwt.Issuer` satisfies `TokenIssuer` as it is.
- The adapters implement the ports, and `cmd/user-svc` wires them together.

**Interfaces:**
- Consumes: `walletv1.WalletServiceClient`, `authjwt.Issuer`, `apierr`, `mysqlx`, `grpcx`, `runner`, `config`, `obs`.
- Produces:
  - `domain`:
    - `User{ID, Phone, Name, PasswordHash, Status string; FailedLogins int; CreatedAt time.Time}`
    - constants `StatusActive="ACTIVE"`, `StatusLocked="LOCKED"`, `MaxFailedLogins=5`
    - errors `ErrInvalidArgument`, `ErrPhoneTaken`, `ErrInvalidCredentials`, `ErrAccountLocked`, `ErrNotFound`
    - `ValidateRegistration(phone, name, password string) (trimmedName string, err error)`
  - `usecase`:
    - ports `Repository`, `WalletClient`, `TokenIssuer`, `Metrics` (exact signatures in Step 5)
    - login result labels `LoginSuccess="success"`, `LoginInvalidCredentials="invalid_credentials"`, `LoginLocked="locked"`, `LoginError="error"`
    - `NewService(repo Repository, wallet WalletClient, tokens TokenIssuer, m Metrics, bcryptCost int) (*Service, error)`
    - `Service` methods: `Register(ctx, phone, name, password) (domain.User, error)`, `Login(ctx, phone, password) (token string, expiresAt time.Time, err error)`, `Get(ctx, id) (domain.User, error)`
  - `adapter/mysql.NewRepository(db *sql.DB) *Repository`
  - `adapter/walletclient.New(c walletv1.WalletServiceClient) *Client`
  - `adapter/prom.New(reg prometheus.Registerer) *Metrics`, with metrics `paylens_logins_total{result}` and `paylens_account_locked_total`
  - `adapter/grpc.NewServer(svc *usecase.Service, log *slog.Logger) *Server`, which implements `userv1.UserServiceServer`; import it as `usergrpc`
  - Binary env: `MYSQL_DSN`, `WALLET_ADDR` and `JWT_PRIVATE_KEY_PATH` (all required); `JWT_TTL` (default `15m`), `BCRYPT_COST` (default `10`), `GRPC_ADDR` (default `:9090`)

- [ ] **Step 1: Write the failing domain test** `internal/user/domain/user_test.go`

```go
package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateRegistration(t *testing.T) {
	tests := []struct {
		phone, name, password string
		wantName              string
		wantErr               error
	}{
		{"0901234567", "  An  ", "secret123", "An", nil},
		{"09012345678", "An", "secret123", "An", nil},
		{"123", "An", "secret123", "", ErrInvalidArgument},
		{"0901234567", " ", "secret123", "", ErrInvalidArgument},
		{"0901234567", "An", "short", "", ErrInvalidArgument},
		{"0901234567", "An", strings.Repeat("x", 73), "", ErrInvalidArgument},
	}
	for _, tt := range tests {
		name, err := ValidateRegistration(tt.phone, tt.name, tt.password)
		if !errors.Is(err, tt.wantErr) || name != tt.wantName {
			t.Errorf("ValidateRegistration(%q, %q) = %q, %v", tt.phone, tt.name, name, err)
		}
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./internal/user/domain/`
Expected: FAIL — `undefined: ValidateRegistration`.

- [ ] **Step 3: Implement `internal/user/domain/user.go`**

```go
// Package domain holds wallet-user rules: registration input, account
// status and the login lockout threshold.
package domain

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

const (
	StatusActive    = "ACTIVE"
	StatusLocked    = "LOCKED"
	MaxFailedLogins = 5
)

// User is a wallet user.
type User struct {
	ID           string
	Phone        string
	Name         string
	PasswordHash string
	Status       string
	FailedLogins int
	CreatedAt    time.Time
}

var (
	ErrInvalidArgument    = errors.New("invalid argument")
	ErrPhoneTaken         = errors.New("phone already registered")
	ErrInvalidCredentials = errors.New("invalid phone or password")
	ErrAccountLocked      = errors.New("account locked")
	ErrNotFound           = errors.New("user not found")
)

// Vietnamese mobile numbers: leading 0 + 9 or 10 digits.
var phonePattern = regexp.MustCompile(`^0\d{9,10}$`)

// ValidateRegistration checks the sign-up input and returns the trimmed name.
func ValidateRegistration(phone, name, password string) (string, error) {
	name = strings.TrimSpace(name)
	// bcrypt only uses the first 72 bytes; reject longer passwords.
	if !phonePattern.MatchString(phone) || name == "" || len(password) < 6 || len(password) > 72 {
		return "", ErrInvalidArgument
	}
	return name, nil
}
```

- [ ] **Step 4: Run domain tests**

Run: `go test ./internal/user/domain/`
Expected: PASS.

- [ ] **Step 5: Write the ports** `internal/user/usecase/ports.go`

```go
package usecase

import (
	"context"
	"time"

	"paylens/internal/user/domain"
)

// Repository persists users. Missing users are reported as domain.ErrNotFound
// and a taken phone as domain.ErrPhoneTaken.
type Repository interface {
	// CreateWith inserts u and commits only if afterInsert succeeds.
	CreateWith(ctx context.Context, u domain.User, afterInsert func(context.Context) error) error
	ByPhone(ctx context.Context, phone string) (domain.User, error)
	ByID(ctx context.Context, id string) (domain.User, error)
	// RecordLoginFailure increments the counter atomically, locks the user
	// once it reaches max, and returns the resulting status.
	RecordLoginFailure(ctx context.Context, id string, max int) (string, error)
	ResetLoginFailures(ctx context.Context, id string) error
}

// WalletClient opens the user's wallet account.
type WalletClient interface {
	OpenUserAccount(ctx context.Context, userID string) error
}

// TokenIssuer issues access tokens.
type TokenIssuer interface {
	Issue(userID string) (string, time.Time, error)
}

// Metrics records login outcomes.
type Metrics interface {
	Login(result string)
	AccountLocked()
}
```

- [ ] **Step 6: Write the failing use-case test** `internal/user/usecase/service_test.go`

```go
package usecase

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"paylens/internal/user/domain"
)

type fakeRepo struct {
	mu    sync.Mutex
	users map[string]domain.User // by phone
}

func (f *fakeRepo) CreateWith(ctx context.Context, u domain.User, after func(context.Context) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.users[u.Phone]; ok {
		return domain.ErrPhoneTaken
	}
	if err := after(ctx); err != nil {
		return err // not stored: mimics rollback
	}
	f.users[u.Phone] = u
	return nil
}

func (f *fakeRepo) ByPhone(_ context.Context, phone string) (domain.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[phone]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (f *fakeRepo) ByID(_ context.Context, id string) (domain.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if u.ID == id {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func (f *fakeRepo) RecordLoginFailure(_ context.Context, id string, max int) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for p, u := range f.users {
		if u.ID == id {
			u.FailedLogins++
			if u.FailedLogins >= max {
				u.Status = domain.StatusLocked
			}
			f.users[p] = u
			return u.Status, nil
		}
	}
	return "", domain.ErrNotFound
}

func (f *fakeRepo) ResetLoginFailures(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for p, u := range f.users {
		if u.ID == id {
			u.FailedLogins = 0
			f.users[p] = u
		}
	}
	return nil
}

type fakeWallet struct {
	err    error
	opened []string
}

func (w *fakeWallet) OpenUserAccount(_ context.Context, userID string) error {
	if w.err != nil {
		return w.err
	}
	w.opened = append(w.opened, userID)
	return nil
}

type fakeTokens struct{}

func (fakeTokens) Issue(userID string) (string, time.Time, error) {
	return "token-" + userID, time.Now().Add(time.Minute), nil
}

type nopMetrics struct{}

func (nopMetrics) Login(string)   {}
func (nopMetrics) AccountLocked() {}

func newTestService(t *testing.T, w *fakeWallet) (*Service, *fakeRepo) {
	t.Helper()
	repo := &fakeRepo{users: map[string]domain.User{}}
	svc, err := NewService(repo, w, fakeTokens{}, nopMetrics{}, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return svc, repo
}

const phone, password = "0901234567", "secret123"

func TestRegisterOpensWallet(t *testing.T) {
	w := &fakeWallet{}
	svc, _ := newTestService(t, w)
	u, err := svc.Register(context.Background(), phone, "An", password)
	if err != nil {
		t.Fatal(err)
	}
	if u.Status != domain.StatusActive || len(w.opened) != 1 || w.opened[0] != u.ID {
		t.Fatalf("user %+v, opened %v", u, w.opened)
	}
	if u.PasswordHash == password {
		t.Fatal("password must be hashed")
	}
}

func TestRegisterRollsBackWhenWalletFails(t *testing.T) {
	svc, repo := newTestService(t, &fakeWallet{err: errors.New("wallet down")})
	if _, err := svc.Register(context.Background(), phone, "An", password); err == nil {
		t.Fatal("expected error")
	}
	if _, err := repo.ByPhone(context.Background(), phone); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("user must not be stored when wallet fails")
	}
}

func TestRegisterRejectsInvalidInputAndTakenPhone(t *testing.T) {
	svc, _ := newTestService(t, &fakeWallet{})
	ctx := context.Background()
	if _, err := svc.Register(ctx, "123", "An", password); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("invalid phone err = %v", err)
	}
	if _, err := svc.Register(ctx, phone, "An", password); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(ctx, phone, "Binh", password); !errors.Is(err, domain.ErrPhoneTaken) {
		t.Fatalf("duplicate phone err = %v", err)
	}
}

func TestLoginIssuesTokenAndResetsFailures(t *testing.T) {
	svc, repo := newTestService(t, &fakeWallet{})
	ctx := context.Background()
	u, _ := svc.Register(ctx, phone, "An", password)

	for range 2 {
		if _, _, err := svc.Login(ctx, phone, "wrong-pass"); !errors.Is(err, domain.ErrInvalidCredentials) {
			t.Fatalf("wrong password err = %v", err)
		}
	}
	tok, _, err := svc.Login(ctx, phone, password)
	if err != nil || tok != "token-"+u.ID {
		t.Fatalf("login = %q, %v", tok, err)
	}
	if got, _ := repo.ByPhone(ctx, phone); got.FailedLogins != 0 {
		t.Fatalf("failed logins = %d, want reset to 0", got.FailedLogins)
	}
}

func TestLoginLocksAfterMaxFailures(t *testing.T) {
	svc, _ := newTestService(t, &fakeWallet{})
	ctx := context.Background()
	_, _ = svc.Register(ctx, phone, "An", password)

	for i := 1; i < domain.MaxFailedLogins; i++ {
		if _, _, err := svc.Login(ctx, phone, "wrong-pass"); !errors.Is(err, domain.ErrInvalidCredentials) {
			t.Fatalf("attempt %d err = %v", i, err)
		}
	}
	if _, _, err := svc.Login(ctx, phone, "wrong-pass"); !errors.Is(err, domain.ErrAccountLocked) {
		t.Fatalf("attempt %d err = %v, want locked", domain.MaxFailedLogins, err)
	}
	if _, _, err := svc.Login(ctx, phone, password); !errors.Is(err, domain.ErrAccountLocked) {
		t.Fatalf("correct password on locked account err = %v", err)
	}
}

func TestLoginUnknownPhone(t *testing.T) {
	svc, _ := newTestService(t, &fakeWallet{})
	if _, _, err := svc.Login(context.Background(), "0999999999", password); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}
}
```

- [ ] **Step 7: Run to verify it fails**

Run: `go test ./internal/user/usecase/`
Expected: FAIL — `undefined: NewService`.

- [ ] **Step 8: Implement `internal/user/usecase/service.go`**

```go
// Package usecase implements user registration and login on top of the
// ports declared in ports.go.
package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"paylens/internal/user/domain"
)

// Login results, used as a bounded metric label.
const (
	LoginSuccess            = "success"
	LoginInvalidCredentials = "invalid_credentials"
	LoginLocked             = "locked"
	LoginError              = "error"
)

// Service runs user use cases.
type Service struct {
	repo       Repository
	wallet     WalletClient
	tokens     TokenIssuer
	metrics    Metrics
	bcryptCost int
	dummyHash  []byte
}

// NewService returns a Service hashing passwords at bcryptCost.
func NewService(repo Repository, wallet WalletClient, tokens TokenIssuer, m Metrics, bcryptCost int) (*Service, error) {
	dummy, err := bcrypt.GenerateFromPassword([]byte("paylens-dummy-password"), bcryptCost)
	if err != nil {
		return nil, err
	}
	return &Service{repo: repo, wallet: wallet, tokens: tokens, metrics: m, bcryptCost: bcryptCost, dummyHash: dummy}, nil
}

// Register creates the user and opens their wallet account atomically.
func (s *Service) Register(ctx context.Context, phone, name, password string) (domain.User, error) {
	name, err := domain.ValidateRegistration(phone, name, password)
	if err != nil {
		return domain.User{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.bcryptCost)
	if err != nil {
		return domain.User{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return domain.User{}, err
	}
	u := domain.User{
		ID: id.String(), Phone: phone, Name: name, PasswordHash: string(hash),
		Status: domain.StatusActive, CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	err = s.repo.CreateWith(ctx, u, func(ctx context.Context) error {
		return s.wallet.OpenUserAccount(ctx, u.ID)
	})
	if err != nil {
		return domain.User{}, err
	}
	return u, nil
}

// Login checks the password and returns an access token. The account locks
// after domain.MaxFailedLogins consecutive failures.
func (s *Service) Login(ctx context.Context, phone, password string) (token string, expiresAt time.Time, err error) {
	defer func() { s.metrics.Login(loginResult(err)) }()

	u, err := s.repo.ByPhone(ctx, phone)
	if errors.Is(err, domain.ErrNotFound) {
		// Spend the same bcrypt time as a real check so response latency
		// does not reveal which phone numbers are registered.
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return "", time.Time{}, domain.ErrInvalidCredentials
	}
	if err != nil {
		return "", time.Time{}, err
	}
	if u.Status == domain.StatusLocked {
		return "", time.Time{}, domain.ErrAccountLocked
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		status, ferr := s.repo.RecordLoginFailure(ctx, u.ID, domain.MaxFailedLogins)
		if ferr != nil {
			return "", time.Time{}, ferr
		}
		if status == domain.StatusLocked {
			s.metrics.AccountLocked()
			return "", time.Time{}, domain.ErrAccountLocked
		}
		return "", time.Time{}, domain.ErrInvalidCredentials
	}
	if u.FailedLogins > 0 {
		if err := s.repo.ResetLoginFailures(ctx, u.ID); err != nil {
			return "", time.Time{}, err
		}
	}
	return s.tokens.Issue(u.ID)
}

// Get returns the user with id.
func (s *Service) Get(ctx context.Context, id string) (domain.User, error) {
	return s.repo.ByID(ctx, id)
}

func loginResult(err error) string {
	switch {
	case err == nil:
		return LoginSuccess
	case errors.Is(err, domain.ErrInvalidCredentials):
		return LoginInvalidCredentials
	case errors.Is(err, domain.ErrAccountLocked):
		return LoginLocked
	default:
		return LoginError
	}
}
```

- [ ] **Step 9: Run use-case tests**

Run: `go mod tidy && go test ./internal/user/...`
Expected: PASS.

- [ ] **Step 10: Implement `internal/user/adapter/mysql/repository.go`**

```go
// Package mysql implements the user repository on MySQL.
package mysql

import (
	"context"
	"database/sql"
	"errors"

	"paylens/internal/platform/mysqlx"
	"paylens/internal/user/domain"
	"paylens/internal/user/usecase"
)

var _ usecase.Repository = (*Repository)(nil)

// Repository implements usecase.Repository.
type Repository struct {
	db *sql.DB
}

// NewRepository returns a Repository on db (database paylens_user).
func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

const userColumns = `id, phone, name, password_hash, status, failed_logins, created_at`

// CreateWith keeps the user row uncommitted while afterInsert (opening the
// wallet over gRPC) runs, so a wallet failure leaves no orphan user.
func (r *Repository) CreateWith(ctx context.Context, u domain.User, afterInsert func(context.Context) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	_, err = tx.ExecContext(ctx,
		`INSERT INTO users (id, phone, name, password_hash, status, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		u.ID, u.Phone, u.Name, u.PasswordHash, u.Status, u.CreatedAt)
	if mysqlx.IsDuplicateKey(err) {
		return domain.ErrPhoneTaken
	}
	if err != nil {
		return err
	}
	if err := afterInsert(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

// ByPhone returns the user registered with phone.
func (r *Repository) ByPhone(ctx context.Context, phone string) (domain.User, error) {
	return scanUser(r.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE phone = ?`, phone))
}

// ByID returns the user with id.
func (r *Repository) ByID(ctx context.Context, id string) (domain.User, error) {
	return scanUser(r.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
}

func scanUser(row *sql.Row) (domain.User, error) {
	var u domain.User
	err := row.Scan(&u.ID, &u.Phone, &u.Name, &u.PasswordHash, &u.Status, &u.FailedLogins, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	return u, err
}

// RecordLoginFailure increments the counter and locks at max.
func (r *Repository) RecordLoginFailure(ctx context.Context, id string, max int) (string, error) {
	// MySQL applies SET assignments left to right, so the IF sees the
	// already-incremented counter.
	if _, err := r.db.ExecContext(ctx,
		`UPDATE users SET failed_logins = failed_logins + 1,
		                  status = IF(failed_logins >= ?, ?, status)
		  WHERE id = ?`, max, domain.StatusLocked, id); err != nil {
		return "", err
	}
	var status string
	err := r.db.QueryRowContext(ctx, `SELECT status FROM users WHERE id = ?`, id).Scan(&status)
	return status, err
}

// ResetLoginFailures sets the failure counter back to 0.
func (r *Repository) ResetLoginFailures(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE users SET failed_logins = 0 WHERE id = ?`, id)
	return err
}
```

- [ ] **Step 11: Implement `internal/user/adapter/walletclient/client.go`**

```go
// Package walletclient calls wallet-svc for user-svc.
package walletclient

import (
	"context"

	walletv1 "paylens/gen/paylens/wallet/v1"
)

// Client implements usecase.WalletClient.
type Client struct {
	c walletv1.WalletServiceClient
}

// New returns a Client over c.
func New(c walletv1.WalletServiceClient) *Client { return &Client{c: c} }

// OpenUserAccount opens the user's wallet account; it is idempotent.
func (w *Client) OpenUserAccount(ctx context.Context, userID string) error {
	_, err := w.c.OpenAccount(ctx, &walletv1.OpenAccountRequest{
		OwnerType: walletv1.OwnerType_OWNER_TYPE_USER,
		OwnerId:   userID,
	})
	return err
}
```

- [ ] **Step 12: Implement `internal/user/adapter/prom/metrics.go`**

```go
// Package prom exposes user business metrics to Prometheus.
package prom

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics implements usecase.Metrics.
type Metrics struct {
	logins        *prometheus.CounterVec
	accountLocked prometheus.Counter
}

// New registers the user metrics on reg.
func New(reg prometheus.Registerer) *Metrics {
	f := promauto.With(reg)
	return &Metrics{
		logins: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_logins_total",
			Help: "Login attempts by result.",
		}, []string{"result"}),
		accountLocked: f.NewCounter(prometheus.CounterOpts{
			Name: "paylens_account_locked_total",
			Help: "Accounts locked after too many failed logins.",
		}),
	}
}

// Login counts a login attempt.
func (m *Metrics) Login(result string) { m.logins.WithLabelValues(result).Inc() }

// AccountLocked counts an account that just got locked.
func (m *Metrics) AccountLocked() { m.accountLocked.Inc() }
```

- [ ] **Step 13: Write the failing adapter test** `internal/user/adapter/grpc/server_test.go`

```go
package grpc

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"paylens/internal/platform/apierr"
	"paylens/internal/user/domain"
)

func TestToStatus(t *testing.T) {
	s := NewServer(nil, slog.New(slog.DiscardHandler))
	tests := []struct {
		err    error
		code   codes.Code
		reason string
	}{
		{domain.ErrInvalidArgument, codes.InvalidArgument, apierr.InvalidArgument},
		{domain.ErrPhoneTaken, codes.AlreadyExists, apierr.PhoneTaken},
		{domain.ErrInvalidCredentials, codes.Unauthenticated, apierr.InvalidCredentials},
		{domain.ErrAccountLocked, codes.PermissionDenied, apierr.AccountLocked},
		{domain.ErrNotFound, codes.NotFound, apierr.UserNotFound},
		{errors.New("sql: boom"), codes.Internal, ""},
	}
	for _, tt := range tests {
		err := s.toStatus(context.Background(), tt.err)
		if status.Code(err) != tt.code || apierr.ReasonOf(err) != tt.reason {
			t.Errorf("toStatus(%v) = %v / %q", tt.err, status.Code(err), apierr.ReasonOf(err))
		}
	}
}
```

- [ ] **Step 14: Implement `internal/user/adapter/grpc/server.go`**

```go
// Package grpc exposes the user use cases as userv1.UserService.
package grpc

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	userv1 "paylens/gen/paylens/user/v1"
	"paylens/internal/platform/apierr"
	"paylens/internal/user/domain"
	"paylens/internal/user/usecase"
)

// Server implements userv1.UserServiceServer.
type Server struct {
	userv1.UnimplementedUserServiceServer
	svc *usecase.Service
	log *slog.Logger
}

// NewServer returns a Server backed by svc.
func NewServer(svc *usecase.Service, log *slog.Logger) *Server {
	return &Server{svc: svc, log: log}
}

func (s *Server) Register(ctx context.Context, req *userv1.RegisterRequest) (*userv1.RegisterResponse, error) {
	u, err := s.svc.Register(ctx, req.GetPhone(), req.GetName(), req.GetPassword())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &userv1.RegisterResponse{User: toProto(u)}, nil
}

func (s *Server) Login(ctx context.Context, req *userv1.LoginRequest) (*userv1.LoginResponse, error) {
	tok, exp, err := s.svc.Login(ctx, req.GetPhone(), req.GetPassword())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &userv1.LoginResponse{AccessToken: tok, ExpiresAt: timestamppb.New(exp)}, nil
}

func (s *Server) GetUser(ctx context.Context, req *userv1.GetUserRequest) (*userv1.GetUserResponse, error) {
	u, err := s.svc.Get(ctx, req.GetId())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &userv1.GetUserResponse{User: toProto(u)}, nil
}

func toProto(u domain.User) *userv1.User {
	return &userv1.User{Id: u.ID, Phone: u.Phone, Name: u.Name, Status: u.Status, CreatedAt: timestamppb.New(u.CreatedAt)}
}

func (s *Server) toStatus(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalidArgument):
		return apierr.New(codes.InvalidArgument, apierr.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrPhoneTaken):
		return apierr.New(codes.AlreadyExists, apierr.PhoneTaken, err.Error())
	case errors.Is(err, domain.ErrInvalidCredentials):
		return apierr.New(codes.Unauthenticated, apierr.InvalidCredentials, err.Error())
	case errors.Is(err, domain.ErrAccountLocked):
		return apierr.New(codes.PermissionDenied, apierr.AccountLocked, err.Error())
	case errors.Is(err, domain.ErrNotFound):
		return apierr.New(codes.NotFound, apierr.UserNotFound, err.Error())
	default:
		return apierr.Unexpected(ctx, s.log, err)
	}
}
```

- [ ] **Step 15: Implement `cmd/user-svc/main.go`** (composition root)

```go
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	userv1 "paylens/gen/paylens/user/v1"
	walletv1 "paylens/gen/paylens/wallet/v1"
	"paylens/internal/platform/authjwt"
	"paylens/internal/platform/config"
	"paylens/internal/platform/grpcx"
	"paylens/internal/platform/mysqlx"
	"paylens/internal/platform/obs"
	"paylens/internal/platform/runner"
	usergrpc "paylens/internal/user/adapter/grpc"
	usermysql "paylens/internal/user/adapter/mysql"
	"paylens/internal/user/adapter/prom"
	"paylens/internal/user/adapter/walletclient"
	"paylens/internal/user/usecase"
)

type settings struct {
	config.Common
	GRPCAddr          string        `env:"GRPC_ADDR" envDefault:":9090"`
	MySQLDSN          string        `env:"MYSQL_DSN,required,notEmpty"`
	WalletAddr        string        `env:"WALLET_ADDR,required,notEmpty"`
	JWTPrivateKeyPath string        `env:"JWT_PRIVATE_KEY_PATH,required,notEmpty"`
	JWTTTL            time.Duration `env:"JWT_TTL" envDefault:"15m"`
	BcryptCost        int           `env:"BCRYPT_COST" envDefault:"10"`
}

func main() {
	if err := run(); err != nil {
		slog.Error("user-svc exited", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()
	cfg, err := config.Load[settings]()
	if err != nil {
		return err
	}
	tel, err := obs.Setup(ctx, cfg.Obs())
	if err != nil {
		return err
	}
	defer tel.Shutdown(context.Background()) //nolint:errcheck

	keyPEM, err := os.ReadFile(cfg.JWTPrivateKeyPath)
	if err != nil {
		return err
	}
	issuer, err := authjwt.NewIssuer(keyPEM, cfg.JWTTTL)
	if err != nil {
		return err
	}
	db, err := mysqlx.Open(ctx, cfg.MySQLDSN, "user", tel.Registry)
	if err != nil {
		return err
	}
	defer db.Close()
	walletConn, err := grpcx.NewDialer(tel).Dial(cfg.WalletAddr)
	if err != nil {
		return err
	}
	defer walletConn.Close()

	svc, err := usecase.NewService(usermysql.NewRepository(db), walletclient.New(walletv1.NewWalletServiceClient(walletConn)),
		issuer, prom.New(tel.Registry), cfg.BcryptCost)
	if err != nil {
		return err
	}
	gs := grpcx.NewServer(tel)
	userv1.RegisterUserServiceServer(gs, usergrpc.NewServer(svc, tel.Logger))
	admin := &http.Server{Addr: cfg.HTTPAddr, Handler: obs.AdminHandler(tel, db.PingContext), ReadHeaderTimeout: 5 * time.Second}

	return runner.Run(ctx, tel.Logger, runner.GRPC("grpc", cfg.GRPCAddr, gs), runner.HTTP("admin", admin))
}
```

- [ ] **Step 16: Verify build and tests**

Run: `go mod tidy && go vet ./... && go test ./internal/user/...`
Expected: PASS, vet clean.

- [ ] **Step 17: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

### Task 12: payment-svc — orders and the pay flow

**Files:**
- Create:
  - `internal/payment/domain/order.go`
  - `internal/payment/usecase/ports.go`, `internal/payment/usecase/service.go`
  - `internal/payment/adapter/mysql/repository.go`
  - `internal/payment/adapter/walletclient/client.go`
  - `internal/payment/adapter/prom/metrics.go`
  - `internal/payment/adapter/grpc/server.go`
  - `cmd/payment-svc/main.go`
- Test: `internal/payment/domain/order_test.go`, `internal/payment/usecase/service_test.go`, `internal/payment/adapter/grpc/server_test.go`

**Layering:**
- `domain` holds the order state machine and the rules for a new order.
- `usecase` declares the ports `Repository`, `WalletClient` and `Metrics`, plus `ErrDuplicateOrder`, which a `Repository` returns when `(app_id, app_trans_id)` already exists.
- The wallet client adapter translates wallet error reasons into payment domain errors.

**Interfaces:**
- Consumes: `walletv1.WalletServiceClient`, `apierr`, `mysqlx`, `grpcx`, `runner`, `config`, `obs`.
- Produces:
  - `domain`:
    - `Status` (`StatusPending`, `StatusSucceeded`, `StatusFailed`) with `CanTransitionTo(next Status) bool`
    - `App{ID, Name, Key1, Key2 string}`
    - `Order{Token, AppID, AppTransID, AppUser string; Amount int64; Description, CallbackURL string; Status Status; FailReason, PaidByUserID string; CreatedAt, UpdatedAt time.Time}`
    - `FailReasonInsufficientFunds = "INSUFFICIENT_FUNDS"`
    - errors `ErrInvalidArgument`, `ErrAppNotFound`, `ErrOrderNotFound`, `ErrOrderFinalized`, `ErrInsufficientFunds`
    - `ValidateNewOrder(appTransID, appUser string, amount int64) error`
  - `usecase`:
    - ports `Repository`, `WalletClient`, `Metrics` (exact signatures in Step 5)
    - `ErrDuplicateOrder`
    - payment result labels `PaymentSucceeded="succeeded"`, `PaymentInsufficientFunds="insufficient_funds"`, `PaymentError="error"`
    - `CreateOrderInput`
    - `NewService(repo Repository, wallet WalletClient, m Metrics) *Service`
    - `Service` methods: `GetApp(ctx, appID) (domain.App, error)`, `CreateOrder(ctx, CreateOrderInput) (domain.Order, bool, error)`, `PayOrder(ctx, token, userID string) (domain.Order, error)`, `QueryOrder(ctx, appID, appTransID string) (domain.Order, error)`
  - `adapter/mysql.NewRepository(db) *Repository`
  - `adapter/walletclient.New(c) *Client`
  - `adapter/prom.New(reg) *Metrics`, with metrics `paylens_orders_created_total{app_id}` and `paylens_payments_total{app_id,result}`
  - `adapter/grpc.NewServer(svc, log) *Server`, which implements `paymentv1.PaymentServiceServer`; import it as `paymentgrpc`
  - Binary env: `MYSQL_DSN`, `WALLET_ADDR`, `GRPC_ADDR`

- [ ] **Step 1: Write the failing domain test** `internal/payment/domain/order_test.go`

```go
package domain

import (
	"errors"
	"testing"
)

func TestStatusTransitions(t *testing.T) {
	tests := []struct {
		from, to Status
		want     bool
	}{
		{StatusPending, StatusSucceeded, true},
		{StatusPending, StatusFailed, true},
		{StatusPending, StatusPending, false},
		{StatusSucceeded, StatusFailed, false},
		{StatusFailed, StatusSucceeded, false},
	}
	for _, tt := range tests {
		if got := tt.from.CanTransitionTo(tt.to); got != tt.want {
			t.Errorf("%s -> %s = %v, want %v", tt.from, tt.to, got, tt.want)
		}
	}
}

func TestValidateNewOrder(t *testing.T) {
	tests := []struct {
		appTransID, appUser string
		amount              int64
		wantErr             error
	}{
		{"261211_order-1", "u1", 30_000, nil},
		{"order-1", "u1", 30_000, ErrInvalidArgument},
		{"261211_", "u1", 30_000, ErrInvalidArgument},
		{"261211_order-1", "", 30_000, ErrInvalidArgument},
		{"261211_order-1", "u1", 0, ErrInvalidArgument},
	}
	for _, tt := range tests {
		if err := ValidateNewOrder(tt.appTransID, tt.appUser, tt.amount); !errors.Is(err, tt.wantErr) {
			t.Errorf("ValidateNewOrder(%q, %q, %d) = %v", tt.appTransID, tt.appUser, tt.amount, err)
		}
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./internal/payment/domain/`
Expected: FAIL — `undefined: Status`.

- [ ] **Step 3: Implement `internal/payment/domain/order.go`**

```go
// Package domain holds merchant apps and the payment order state machine.
package domain

import (
	"errors"
	"regexp"
	"time"
)

// Status is an order's lifecycle state.
type Status string

const (
	StatusPending   Status = "PENDING"
	StatusSucceeded Status = "SUCCEEDED"
	StatusFailed    Status = "FAILED"
)

// CanTransitionTo reports whether an order may move to next: only PENDING
// orders move, and only to a final state.
func (s Status) CanTransitionTo(next Status) bool {
	return s == StatusPending && (next == StatusSucceeded || next == StatusFailed)
}

const FailReasonInsufficientFunds = "INSUFFICIENT_FUNDS"

// App is a merchant integration with its signing keys.
type App struct {
	ID   string
	Name string
	Key1 string
	Key2 string
}

// Order is a merchant's request to be paid.
type Order struct {
	Token        string
	AppID        string
	AppTransID   string
	AppUser      string
	Amount       int64
	Description  string
	CallbackURL  string
	Status       Status
	FailReason   string
	PaidByUserID string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

var (
	ErrInvalidArgument   = errors.New("invalid argument")
	ErrAppNotFound       = errors.New("app not found")
	ErrOrderNotFound     = errors.New("order not found")
	ErrOrderFinalized    = errors.New("order already finalized")
	ErrInsufficientFunds = errors.New("insufficient funds")
)

// app_trans_id = yymmdd_<merchant reference>
var appTransIDPattern = regexp.MustCompile(`^\d{6}_[A-Za-z0-9-]{1,32}$`)

// ValidateNewOrder checks the merchant's input for a new order.
func ValidateNewOrder(appTransID, appUser string, amount int64) error {
	if amount <= 0 || appUser == "" || !appTransIDPattern.MatchString(appTransID) {
		return ErrInvalidArgument
	}
	return nil
}
```

- [ ] **Step 4: Run domain tests**

Run: `go test ./internal/payment/domain/`
Expected: PASS.

- [ ] **Step 5: Write the ports** `internal/payment/usecase/ports.go`

```go
package usecase

import (
	"context"
	"errors"
	"time"

	"paylens/internal/payment/domain"
)

// ErrDuplicateOrder is returned by Repository.InsertOrder when
// (app_id, app_trans_id) already exists.
var ErrDuplicateOrder = errors.New("duplicate app_trans_id")

// Repository persists apps and orders. Missing rows are reported as
// domain.ErrAppNotFound / domain.ErrOrderNotFound.
type Repository interface {
	GetApp(ctx context.Context, appID string) (domain.App, error)
	InsertOrder(ctx context.Context, o domain.Order) error
	OrderByAppTrans(ctx context.Context, appID, appTransID string) (domain.Order, error)
	OrderByToken(ctx context.Context, token string) (domain.Order, error)
	// FinalizeOrder moves a PENDING order to status; false means it was no
	// longer PENDING.
	FinalizeOrder(ctx context.Context, token string, status domain.Status, failReason, userID string, at time.Time) (bool, error)
}

// WalletClient charges the user's wallet.
type WalletClient interface {
	// Pay returns domain.ErrInsufficientFunds or domain.ErrOrderFinalized
	// for business outcomes; anything else is an infrastructure error.
	Pay(ctx context.Context, userID, appID string, amount int64, ref string) error
}

// Metrics records order and payment outcomes.
type Metrics interface {
	OrderCreated(appID string)
	Payment(appID, result string)
}
```

- [ ] **Step 6: Write the failing use-case test** `internal/payment/usecase/service_test.go`

```go
package usecase

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"paylens/internal/payment/domain"
)

type fakeRepo struct {
	mu     sync.Mutex
	apps   map[string]domain.App
	orders map[string]domain.Order // by token
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{apps: map[string]domain.App{"1001": {ID: "1001", Key1: "k1", Key2: "k2"}}, orders: map[string]domain.Order{}}
}

func (f *fakeRepo) GetApp(_ context.Context, appID string) (domain.App, error) {
	a, ok := f.apps[appID]
	if !ok {
		return domain.App{}, domain.ErrAppNotFound
	}
	return a, nil
}

func (f *fakeRepo) InsertOrder(_ context.Context, o domain.Order) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.orders {
		if e.AppID == o.AppID && e.AppTransID == o.AppTransID {
			return ErrDuplicateOrder
		}
	}
	f.orders[o.Token] = o
	return nil
}

func (f *fakeRepo) OrderByAppTrans(_ context.Context, appID, appTransID string) (domain.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, o := range f.orders {
		if o.AppID == appID && o.AppTransID == appTransID {
			return o, nil
		}
	}
	return domain.Order{}, domain.ErrOrderNotFound
}

func (f *fakeRepo) OrderByToken(_ context.Context, token string) (domain.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.orders[token]
	if !ok {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	return o, nil
}

func (f *fakeRepo) FinalizeOrder(_ context.Context, token string, st domain.Status, reason, userID string, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.orders[token]
	if o.Status != domain.StatusPending {
		return false, nil
	}
	o.Status, o.FailReason, o.PaidByUserID, o.UpdatedAt = st, reason, userID, at
	f.orders[token] = o
	return true, nil
}

type fakeWallet struct {
	err   error
	calls []string // refs
}

func (w *fakeWallet) Pay(_ context.Context, _, _ string, _ int64, ref string) error {
	w.calls = append(w.calls, ref)
	return w.err
}

type nopMetrics struct{}

func (nopMetrics) OrderCreated(string)    {}
func (nopMetrics) Payment(string, string) {}

func newTestService(w *fakeWallet) (*Service, *fakeRepo) {
	repo := newFakeRepo()
	return NewService(repo, w, nopMetrics{}), repo
}

var validInput = CreateOrderInput{AppID: "1001", AppTransID: "261211_order-1", AppUser: "u1", Amount: 30_000, Description: "coffee"}

func TestCreateOrderIsIdempotent(t *testing.T) {
	svc, _ := newTestService(&fakeWallet{})
	ctx := context.Background()
	first, dup, err := svc.CreateOrder(ctx, validInput)
	if err != nil || dup || first.Status != domain.StatusPending || len(first.Token) != 32 {
		t.Fatalf("first = %+v, dup %v, err %v", first, dup, err)
	}
	again, dup, err := svc.CreateOrder(ctx, validInput)
	if err != nil || !dup || again.Token != first.Token {
		t.Fatalf("again = %+v, dup %v, err %v", again, dup, err)
	}
}

func TestCreateOrderRejectsInvalidInputAndUnknownApp(t *testing.T) {
	svc, _ := newTestService(&fakeWallet{})
	ctx := context.Background()
	bad := validInput
	bad.Amount = 0
	if _, _, err := svc.CreateOrder(ctx, bad); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("invalid input err = %v", err)
	}
	unknown := validInput
	unknown.AppID = "9999"
	if _, _, err := svc.CreateOrder(ctx, unknown); !errors.Is(err, domain.ErrAppNotFound) {
		t.Fatalf("unknown app err = %v", err)
	}
}

func TestPayOrderSucceeds(t *testing.T) {
	w := &fakeWallet{}
	svc, _ := newTestService(w)
	ctx := context.Background()
	o, _, _ := svc.CreateOrder(ctx, validInput)

	paid, err := svc.PayOrder(ctx, o.Token, "user-1")
	if err != nil || paid.Status != domain.StatusSucceeded || paid.PaidByUserID != "user-1" {
		t.Fatalf("paid = %+v, err %v", paid, err)
	}
	if len(w.calls) != 1 || w.calls[0] != o.Token {
		t.Fatalf("wallet must be charged once with ref = order token, calls %v", w.calls)
	}
	if _, err := svc.PayOrder(ctx, o.Token, "user-1"); !errors.Is(err, domain.ErrOrderFinalized) {
		t.Fatalf("second pay err = %v", err)
	}
}

func TestPayOrderInsufficientFundsFailsOrder(t *testing.T) {
	svc, repo := newTestService(&fakeWallet{err: domain.ErrInsufficientFunds})
	ctx := context.Background()
	o, _, _ := svc.CreateOrder(ctx, validInput)

	got, err := svc.PayOrder(ctx, o.Token, "user-1")
	if !errors.Is(err, domain.ErrInsufficientFunds) || got.Status != domain.StatusFailed {
		t.Fatalf("got %+v, err %v", got, err)
	}
	stored, _ := repo.OrderByToken(ctx, o.Token)
	if stored.Status != domain.StatusFailed || stored.FailReason != domain.FailReasonInsufficientFunds {
		t.Fatalf("stored = %+v", stored)
	}
}

func TestPayOrderWalletOutageKeepsPending(t *testing.T) {
	svc, repo := newTestService(&fakeWallet{err: errors.New("wallet unavailable")})
	ctx := context.Background()
	o, _, _ := svc.CreateOrder(ctx, validInput)

	if _, err := svc.PayOrder(ctx, o.Token, "user-1"); err == nil {
		t.Fatal("expected error")
	}
	if stored, _ := repo.OrderByToken(ctx, o.Token); stored.Status != domain.StatusPending {
		t.Fatalf("status = %s, want PENDING so the pay can be retried", stored.Status)
	}
}
```

- [ ] **Step 7: Run to verify it fails**

Run: `go test ./internal/payment/usecase/`
Expected: FAIL — `undefined: NewService`.

- [ ] **Step 8: Implement `internal/payment/usecase/service.go`**

```go
// Package usecase implements the payment order flow on top of the ports
// declared in ports.go.
package usecase

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"paylens/internal/payment/domain"
)

// Payment results, used as a bounded metric label.
const (
	PaymentSucceeded         = "succeeded"
	PaymentInsufficientFunds = "insufficient_funds"
	PaymentError             = "error"
)

// Service runs payment use cases.
type Service struct {
	repo    Repository
	wallet  WalletClient
	metrics Metrics
	now     func() time.Time
}

// NewService returns a Service using repo for storage and wallet for charging.
func NewService(repo Repository, wallet WalletClient, m Metrics) *Service {
	return &Service{repo: repo, wallet: wallet, metrics: m, now: time.Now}
}

// CreateOrderInput is a merchant's create-order request.
type CreateOrderInput struct {
	AppID       string
	AppTransID  string
	AppUser     string
	Amount      int64
	Description string
	CallbackURL string
}

// GetApp returns the merchant app with its keys.
func (s *Service) GetApp(ctx context.Context, appID string) (domain.App, error) {
	return s.repo.GetApp(ctx, appID)
}

// CreateOrder creates a PENDING order. Repeating (app_id, app_trans_id)
// returns the stored order with duplicate = true.
func (s *Service) CreateOrder(ctx context.Context, in CreateOrderInput) (order domain.Order, duplicate bool, err error) {
	if err := domain.ValidateNewOrder(in.AppTransID, in.AppUser, in.Amount); err != nil {
		return domain.Order{}, false, err
	}
	if _, err := s.repo.GetApp(ctx, in.AppID); err != nil {
		return domain.Order{}, false, err
	}
	now := s.now().UTC().Truncate(time.Millisecond)
	o := domain.Order{
		Token: newToken(), AppID: in.AppID, AppTransID: in.AppTransID, AppUser: in.AppUser,
		Amount: in.Amount, Description: in.Description, CallbackURL: in.CallbackURL,
		Status: domain.StatusPending, CreatedAt: now, UpdatedAt: now,
	}
	err = s.repo.InsertOrder(ctx, o)
	if errors.Is(err, ErrDuplicateOrder) {
		existing, err := s.repo.OrderByAppTrans(ctx, in.AppID, in.AppTransID)
		return existing, true, err
	}
	if err != nil {
		return domain.Order{}, false, err
	}
	s.metrics.OrderCreated(in.AppID)
	return o, false, nil
}

// PayOrder charges userID's wallet for the order and finalizes it.
func (s *Service) PayOrder(ctx context.Context, token, userID string) (domain.Order, error) {
	if token == "" || userID == "" {
		return domain.Order{}, domain.ErrInvalidArgument
	}
	o, err := s.repo.OrderByToken(ctx, token)
	if err != nil {
		return domain.Order{}, err
	}
	if o.Status != domain.StatusPending {
		return o, domain.ErrOrderFinalized
	}

	// The order token is the wallet ref, so a retried or concurrent pay can
	// never charge twice.
	payErr := s.wallet.Pay(ctx, userID, o.AppID, o.Amount, o.Token)
	next, reason := domain.StatusSucceeded, ""
	switch {
	case payErr == nil:
	case errors.Is(payErr, domain.ErrInsufficientFunds):
		next, reason = domain.StatusFailed, domain.FailReasonInsufficientFunds
	default:
		// Includes ErrOrderFinalized (another user's pay won the ref) and
		// outages; the order stays PENDING and the outcome is decided later.
		s.metrics.Payment(o.AppID, PaymentError)
		return o, payErr
	}
	if !o.Status.CanTransitionTo(next) {
		return o, domain.ErrOrderFinalized
	}

	now := s.now().UTC().Truncate(time.Millisecond)
	ok, err := s.repo.FinalizeOrder(ctx, token, next, reason, userID, now)
	if err != nil {
		return o, err
	}
	if !ok {
		cur, err := s.repo.OrderByToken(ctx, token)
		if err != nil {
			return o, err
		}
		return cur, domain.ErrOrderFinalized
	}
	o.Status, o.FailReason, o.PaidByUserID, o.UpdatedAt = next, reason, userID, now
	if next == domain.StatusFailed {
		s.metrics.Payment(o.AppID, PaymentInsufficientFunds)
		return o, domain.ErrInsufficientFunds
	}
	s.metrics.Payment(o.AppID, PaymentSucceeded)
	return o, nil
}

// QueryOrder returns the merchant's order by app_trans_id.
func (s *Service) QueryOrder(ctx context.Context, appID, appTransID string) (domain.Order, error) {
	return s.repo.OrderByAppTrans(ctx, appID, appTransID)
}

func newToken() string {
	return strings.ReplaceAll(uuid.Must(uuid.NewV7()).String(), "-", "")
}
```

- [ ] **Step 9: Run use-case tests**

Run: `go test ./internal/payment/...`
Expected: PASS.

- [ ] **Step 10: Implement `internal/payment/adapter/mysql/repository.go`**

```go
// Package mysql implements the payment repository on MySQL.
package mysql

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"paylens/internal/payment/domain"
	"paylens/internal/payment/usecase"
	"paylens/internal/platform/mysqlx"
)

var _ usecase.Repository = (*Repository)(nil)

// Repository implements usecase.Repository.
type Repository struct {
	db *sql.DB
}

// NewRepository returns a Repository on db (database paylens_payment).
func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

const orderColumns = `order_token, app_id, app_trans_id, app_user, amount, description, callback_url,
	status, fail_reason, paid_by_user_id, created_at, updated_at`

// GetApp returns the app with its keys.
func (r *Repository) GetApp(ctx context.Context, appID string) (domain.App, error) {
	var a domain.App
	err := r.db.QueryRowContext(ctx, `SELECT app_id, name, key1, key2 FROM apps WHERE app_id = ?`, appID).
		Scan(&a.ID, &a.Name, &a.Key1, &a.Key2)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.App{}, domain.ErrAppNotFound
	}
	return a, err
}

// InsertOrder stores a new order.
func (r *Repository) InsertOrder(ctx context.Context, o domain.Order) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO orders (order_token, app_id, app_trans_id, app_user, amount, description, callback_url,
		                     status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.Token, o.AppID, o.AppTransID, o.AppUser, o.Amount, o.Description, o.CallbackURL,
		o.Status, o.CreatedAt, o.UpdatedAt)
	if mysqlx.IsDuplicateKey(err) {
		return usecase.ErrDuplicateOrder
	}
	return err
}

// OrderByAppTrans returns the order for the merchant's app_trans_id.
func (r *Repository) OrderByAppTrans(ctx context.Context, appID, appTransID string) (domain.Order, error) {
	return scanOrder(r.db.QueryRowContext(ctx,
		`SELECT `+orderColumns+` FROM orders WHERE app_id = ? AND app_trans_id = ?`, appID, appTransID))
}

// OrderByToken returns the order with token.
func (r *Repository) OrderByToken(ctx context.Context, token string) (domain.Order, error) {
	return scanOrder(r.db.QueryRowContext(ctx, `SELECT `+orderColumns+` FROM orders WHERE order_token = ?`, token))
}

func scanOrder(row *sql.Row) (domain.Order, error) {
	var o domain.Order
	err := row.Scan(&o.Token, &o.AppID, &o.AppTransID, &o.AppUser, &o.Amount, &o.Description, &o.CallbackURL,
		&o.Status, &o.FailReason, &o.PaidByUserID, &o.CreatedAt, &o.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	return o, err
}

// FinalizeOrder updates only a still-PENDING order.
func (r *Repository) FinalizeOrder(ctx context.Context, token string, status domain.Status, failReason, userID string, at time.Time) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE orders SET status = ?, fail_reason = ?, paid_by_user_id = ?, updated_at = ?
		  WHERE order_token = ? AND status = ?`,
		status, failReason, userID, at, token, domain.StatusPending)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
```

- [ ] **Step 11: Implement `internal/payment/adapter/walletclient/client.go`**

```go
// Package walletclient calls wallet-svc for payment-svc.
package walletclient

import (
	"context"

	walletv1 "paylens/gen/paylens/wallet/v1"
	"paylens/internal/payment/domain"
	"paylens/internal/platform/apierr"
)

// Client implements usecase.WalletClient.
type Client struct {
	c walletv1.WalletServiceClient
}

// New returns a Client over c.
func New(c walletv1.WalletServiceClient) *Client { return &Client{c: c} }

// Pay charges the user, translating wallet reasons into payment errors.
func (w *Client) Pay(ctx context.Context, userID, appID string, amount int64, ref string) error {
	_, err := w.c.Pay(ctx, &walletv1.PayRequest{UserId: userID, AppId: appID, Amount: amount, Ref: ref})
	switch apierr.ReasonOf(err) {
	case apierr.InsufficientFunds:
		return domain.ErrInsufficientFunds
	case apierr.RefConflict:
		// The order token was already charged with different parameters,
		// i.e. another user paid this order first.
		return domain.ErrOrderFinalized
	}
	return err
}
```

- [ ] **Step 12: Implement `internal/payment/adapter/prom/metrics.go`**

```go
// Package prom exposes payment business metrics to Prometheus.
package prom

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics implements usecase.Metrics. app_id is a safe label: it only takes
// values of apps that exist.
type Metrics struct {
	ordersCreated *prometheus.CounterVec
	payments      *prometheus.CounterVec
}

// New registers the payment metrics on reg.
func New(reg prometheus.Registerer) *Metrics {
	f := promauto.With(reg)
	return &Metrics{
		ordersCreated: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_orders_created_total",
			Help: "Orders created (duplicates excluded) by merchant app.",
		}, []string{"app_id"}),
		payments: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_payments_total",
			Help: "Pay attempts on pending orders by merchant app and result.",
		}, []string{"app_id", "result"}),
	}
}

// OrderCreated counts a new order.
func (m *Metrics) OrderCreated(appID string) { m.ordersCreated.WithLabelValues(appID).Inc() }

// Payment counts a pay attempt.
func (m *Metrics) Payment(appID, result string) { m.payments.WithLabelValues(appID, result).Inc() }
```

- [ ] **Step 13: Write the failing adapter test** `internal/payment/adapter/grpc/server_test.go`

```go
package grpc

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"paylens/internal/payment/domain"
	"paylens/internal/platform/apierr"
)

func TestToStatus(t *testing.T) {
	s := NewServer(nil, slog.New(slog.DiscardHandler))
	tests := []struct {
		err    error
		code   codes.Code
		reason string
	}{
		{domain.ErrInvalidArgument, codes.InvalidArgument, apierr.InvalidArgument},
		{domain.ErrAppNotFound, codes.NotFound, apierr.AppNotFound},
		{domain.ErrOrderNotFound, codes.NotFound, apierr.OrderNotFound},
		{domain.ErrOrderFinalized, codes.FailedPrecondition, apierr.OrderFinalized},
		{domain.ErrInsufficientFunds, codes.FailedPrecondition, apierr.InsufficientFunds},
		{errors.New("sql: boom"), codes.Internal, ""},
	}
	for _, tt := range tests {
		err := s.toStatus(context.Background(), tt.err)
		if status.Code(err) != tt.code || apierr.ReasonOf(err) != tt.reason {
			t.Errorf("toStatus(%v) = %v / %q", tt.err, status.Code(err), apierr.ReasonOf(err))
		}
	}
}
```

- [ ] **Step 14: Implement `internal/payment/adapter/grpc/server.go`**

```go
// Package grpc exposes the payment use cases as paymentv1.PaymentService.
package grpc

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	paymentv1 "paylens/gen/paylens/payment/v1"
	"paylens/internal/payment/domain"
	"paylens/internal/payment/usecase"
	"paylens/internal/platform/apierr"
)

// Server implements paymentv1.PaymentServiceServer.
type Server struct {
	paymentv1.UnimplementedPaymentServiceServer
	svc *usecase.Service
	log *slog.Logger
}

// NewServer returns a Server backed by svc.
func NewServer(svc *usecase.Service, log *slog.Logger) *Server {
	return &Server{svc: svc, log: log}
}

func (s *Server) GetApp(ctx context.Context, req *paymentv1.GetAppRequest) (*paymentv1.GetAppResponse, error) {
	a, err := s.svc.GetApp(ctx, req.GetAppId())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &paymentv1.GetAppResponse{App: &paymentv1.App{AppId: a.ID, Name: a.Name, Key1: a.Key1, Key2: a.Key2}}, nil
}

func (s *Server) CreateOrder(ctx context.Context, req *paymentv1.CreateOrderRequest) (*paymentv1.CreateOrderResponse, error) {
	o, dup, err := s.svc.CreateOrder(ctx, usecase.CreateOrderInput{
		AppID: req.GetAppId(), AppTransID: req.GetAppTransId(), AppUser: req.GetAppUser(),
		Amount: req.GetAmount(), Description: req.GetDescription(), CallbackURL: req.GetCallbackUrl(),
	})
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &paymentv1.CreateOrderResponse{Order: toProto(o), Duplicate: dup}, nil
}

func (s *Server) PayOrder(ctx context.Context, req *paymentv1.PayOrderRequest) (*paymentv1.PayOrderResponse, error) {
	o, err := s.svc.PayOrder(ctx, req.GetOrderToken(), req.GetUserId())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &paymentv1.PayOrderResponse{Order: toProto(o)}, nil
}

func (s *Server) QueryOrder(ctx context.Context, req *paymentv1.QueryOrderRequest) (*paymentv1.QueryOrderResponse, error) {
	o, err := s.svc.QueryOrder(ctx, req.GetAppId(), req.GetAppTransId())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &paymentv1.QueryOrderResponse{Order: toProto(o)}, nil
}

var statusToProto = map[domain.Status]paymentv1.OrderStatus{
	domain.StatusPending:   paymentv1.OrderStatus_ORDER_STATUS_PENDING,
	domain.StatusSucceeded: paymentv1.OrderStatus_ORDER_STATUS_SUCCEEDED,
	domain.StatusFailed:    paymentv1.OrderStatus_ORDER_STATUS_FAILED,
}

func toProto(o domain.Order) *paymentv1.Order {
	return &paymentv1.Order{
		OrderToken: o.Token, AppId: o.AppID, AppTransId: o.AppTransID, AppUser: o.AppUser,
		Amount: o.Amount, Description: o.Description, CallbackUrl: o.CallbackURL,
		Status: statusToProto[o.Status], FailReason: o.FailReason, PaidByUserId: o.PaidByUserID,
		CreatedAt: timestamppb.New(o.CreatedAt), UpdatedAt: timestamppb.New(o.UpdatedAt),
	}
}

func (s *Server) toStatus(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalidArgument):
		return apierr.New(codes.InvalidArgument, apierr.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrAppNotFound):
		return apierr.New(codes.NotFound, apierr.AppNotFound, err.Error())
	case errors.Is(err, domain.ErrOrderNotFound):
		return apierr.New(codes.NotFound, apierr.OrderNotFound, err.Error())
	case errors.Is(err, domain.ErrOrderFinalized):
		return apierr.New(codes.FailedPrecondition, apierr.OrderFinalized, err.Error())
	case errors.Is(err, domain.ErrInsufficientFunds):
		return apierr.New(codes.FailedPrecondition, apierr.InsufficientFunds, err.Error())
	default:
		return apierr.Unexpected(ctx, s.log, err)
	}
}
```

- [ ] **Step 15: Implement `cmd/payment-svc/main.go`** (composition root)

```go
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	paymentv1 "paylens/gen/paylens/payment/v1"
	walletv1 "paylens/gen/paylens/wallet/v1"
	paymentgrpc "paylens/internal/payment/adapter/grpc"
	paymentmysql "paylens/internal/payment/adapter/mysql"
	"paylens/internal/payment/adapter/prom"
	"paylens/internal/payment/adapter/walletclient"
	"paylens/internal/payment/usecase"
	"paylens/internal/platform/config"
	"paylens/internal/platform/grpcx"
	"paylens/internal/platform/mysqlx"
	"paylens/internal/platform/obs"
	"paylens/internal/platform/runner"
)

type settings struct {
	config.Common
	GRPCAddr   string `env:"GRPC_ADDR" envDefault:":9090"`
	MySQLDSN   string `env:"MYSQL_DSN,required,notEmpty"`
	WalletAddr string `env:"WALLET_ADDR,required,notEmpty"`
}

func main() {
	if err := run(); err != nil {
		slog.Error("payment-svc exited", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()
	cfg, err := config.Load[settings]()
	if err != nil {
		return err
	}
	tel, err := obs.Setup(ctx, cfg.Obs())
	if err != nil {
		return err
	}
	defer tel.Shutdown(context.Background()) //nolint:errcheck

	db, err := mysqlx.Open(ctx, cfg.MySQLDSN, "payment", tel.Registry)
	if err != nil {
		return err
	}
	defer db.Close()
	walletConn, err := grpcx.NewDialer(tel).Dial(cfg.WalletAddr)
	if err != nil {
		return err
	}
	defer walletConn.Close()

	svc := usecase.NewService(paymentmysql.NewRepository(db),
		walletclient.New(walletv1.NewWalletServiceClient(walletConn)), prom.New(tel.Registry))
	gs := grpcx.NewServer(tel)
	paymentv1.RegisterPaymentServiceServer(gs, paymentgrpc.NewServer(svc, tel.Logger))
	admin := &http.Server{Addr: cfg.HTTPAddr, Handler: obs.AdminHandler(tel, db.PingContext), ReadHeaderTimeout: 5 * time.Second}

	return runner.Run(ctx, tel.Logger, runner.GRPC("grpc", cfg.GRPCAddr, gs), runner.HTTP("admin", admin))
}
```

- [ ] **Step 16: Verify**

Run: `go mod tidy && go vet ./... && go test ./internal/payment/...`
Expected: PASS, vet clean.

- [ ] **Step 17: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

> **Gate D** — run the gate and stop for user review.

## Phase E — Edge & end-to-end (Tasks 13–14)

### Task 13: api-gateway — merchant (MAC) and app (JWT) routes

**Files:**
- Create:
  - `internal/gateway/adapter/rest/router.go`, `response.go`, `auth.go`, `merchant.go`, `app.go`
  - `internal/gateway/adapter/prom/metrics.go`
  - `cmd/api-gateway/main.go`
- Test: `internal/gateway/adapter/rest/router_test.go`

**Layering:**
- The gateway owns no business rules, so it has no domain or usecase layer.
- `adapter/rest` is the inbound HTTP adapter. It authenticates the request, translates it to gRPC, and maps the result to `return_code` / `sub_return_code`.
- It declares its own `Metrics` port, which `adapter/prom` implements.
- The package is named `rest`, not `http`, so it never shadows `net/http`.

**Interfaces:**
- Consumes:
  - generated clients `paymentv1.PaymentServiceClient`, `userv1.UserServiceClient`, `walletv1.WalletServiceClient`
  - `authjwt.Verifier`, `sign`, `apierr`, `httpx`, `grpcx`, `runner`, `config`, `obs`
- Produces:
  - `rest.Metrics` interface: `MACFailed(appID string)`, `JWTFailed(reason string)`
  - `rest.Deps{Payment, User, Wallet clients; Verifier *authjwt.Verifier; Metrics Metrics; AppKeyTTL, RequestTimeout time.Duration}`
  - `rest.Register(r *gin.RouterGroup, d Deps)`
  - Routes:
    - `POST /merchant/v2/orders`
    - `POST /merchant/v2/orders/query`
    - `POST /app/v1/auth/register`
    - `POST /app/v1/auth/login`
    - `GET /app/v1/me`
    - `GET /app/v1/me/balance`
    - `GET /app/v1/me/transactions`
    - `POST /app/v1/topup`
    - `POST /app/v1/orders/:order_token/pay`
  - `prom.New(reg) *Metrics`, with metrics `paylens_mac_verify_failed_total{app_id}` (`unknown` for apps that don't exist) and `paylens_jwt_verify_failed_total{reason}`
  - Binary env: `PAYMENT_ADDR`, `USER_ADDR`, `WALLET_ADDR` and `JWT_PUBLIC_KEY_PATH` (all required); `APP_KEY_CACHE_TTL` (default `60s`); `REQUEST_TIMEOUT` (default `5s`)

**HTTP status rules:**
- Success: 200.
- Client errors: 4xx.
- Business decline (insufficient funds): 200 with `return_code=2`.
- Infrastructure trouble: 503 with `return_code=3`, meaning "result unknown, query later".

- [ ] **Step 1: Write the failing test** `internal/gateway/adapter/rest/router_test.go`

```go
package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	paymentv1 "paylens/gen/paylens/payment/v1"
	"paylens/internal/platform/apierr"
	"paylens/internal/platform/authjwt"
	"paylens/internal/platform/sign"
)

type fakePayment struct {
	paymentv1.PaymentServiceClient
	payErr error
}

func (f *fakePayment) GetApp(_ context.Context, in *paymentv1.GetAppRequest, _ ...grpc.CallOption) (*paymentv1.GetAppResponse, error) {
	if in.GetAppId() != "1001" {
		return nil, apierr.New(codes.NotFound, apierr.AppNotFound, "no app")
	}
	return &paymentv1.GetAppResponse{App: &paymentv1.App{AppId: "1001", Key1: "k1-test"}}, nil
}

func (f *fakePayment) CreateOrder(_ context.Context, in *paymentv1.CreateOrderRequest, _ ...grpc.CallOption) (*paymentv1.CreateOrderResponse, error) {
	return &paymentv1.CreateOrderResponse{Order: &paymentv1.Order{
		OrderToken: "tok-1", AppId: in.GetAppId(), AppTransId: in.GetAppTransId(), Amount: in.GetAmount(),
		Status: paymentv1.OrderStatus_ORDER_STATUS_PENDING,
	}}, nil
}

func (f *fakePayment) PayOrder(_ context.Context, _ *paymentv1.PayOrderRequest, _ ...grpc.CallOption) (*paymentv1.PayOrderResponse, error) {
	if f.payErr != nil {
		return nil, f.payErr
	}
	return &paymentv1.PayOrderResponse{Order: &paymentv1.Order{OrderToken: "tok-1", Status: paymentv1.OrderStatus_ORDER_STATUS_SUCCEEDED}}, nil
}

type fakeMetrics struct {
	mu  sync.Mutex
	mac map[string]int
	jwt map[string]int
}

func (m *fakeMetrics) MACFailed(appID string)  { m.mu.Lock(); m.mac[appID]++; m.mu.Unlock() }
func (m *fakeMetrics) JWTFailed(reason string) { m.mu.Lock(); m.jwt[reason]++; m.mu.Unlock() }

type harness struct {
	engine  *gin.Engine
	metrics *fakeMetrics
	token   string
}

func newHarness(t *testing.T, fp *fakePayment) harness {
	t.Helper()
	priv, pub, err := authjwt.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	iss, _ := authjwt.NewIssuer(priv, time.Minute)
	ver, _ := authjwt.NewVerifier(pub)
	tok, _, _ := iss.Issue("user-1")

	gin.SetMode(gin.TestMode)
	e := gin.New()
	m := &fakeMetrics{mac: map[string]int{}, jwt: map[string]int{}}
	Register(e.Group(""), Deps{Payment: fp, Verifier: ver, Metrics: m, AppKeyTTL: time.Minute, RequestTimeout: time.Second})
	return harness{engine: e, metrics: m, token: tok}
}

func (h harness) do(t *testing.T, method, path string, body any, token string) (int, envelope) {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.engine.ServeHTTP(rec, req)
	var env envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return rec.Code, env
}

type envelope struct {
	ReturnCode    int            `json:"return_code"`
	SubReturnCode int            `json:"sub_return_code"`
	Data          map[string]any `json:"data"`
}

func orderBody(appID, mac string) map[string]any {
	return map[string]any{"app_id": appID, "app_trans_id": "261211_o1", "app_user": "u1",
		"amount": 30000, "description": "coffee", "mac": mac}
}

func TestCreateOrderWithValidMAC(t *testing.T) {
	h := newHarness(t, &fakePayment{})
	mac := sign.MAC("k1-test", sign.CreateOrderFields("1001", "261211_o1", "u1", 30000, "coffee")...)
	code, env := h.do(t, http.MethodPost, "/merchant/v2/orders", orderBody("1001", mac), "")
	if code != 200 || env.ReturnCode != 1 || env.Data["order_token"] != "tok-1" || env.Data["status"] != "PENDING" {
		t.Fatalf("%d %+v", code, env)
	}
}

func TestCreateOrderRejectsBadMAC(t *testing.T) {
	h := newHarness(t, &fakePayment{})
	code, env := h.do(t, http.MethodPost, "/merchant/v2/orders", orderBody("1001", "deadbeef"), "")
	if code != 400 || env.ReturnCode != 2 || env.SubReturnCode != subInvalidMAC {
		t.Fatalf("%d %+v", code, env)
	}
	if h.metrics.mac["1001"] != 1 {
		t.Fatalf("mac failures = %v", h.metrics.mac)
	}
}

func TestCreateOrderUnknownAppIsLabelledUnknown(t *testing.T) {
	h := newHarness(t, &fakePayment{})
	code, env := h.do(t, http.MethodPost, "/merchant/v2/orders", orderBody("9999", "deadbeef"), "")
	if code != 400 || env.SubReturnCode != subAppNotFound {
		t.Fatalf("%d %+v", code, env)
	}
	if h.metrics.mac["unknown"] != 1 || h.metrics.mac["9999"] != 0 {
		t.Fatalf("mac failures = %v, want only \"unknown\"", h.metrics.mac)
	}
}

func TestPayRequiresToken(t *testing.T) {
	h := newHarness(t, &fakePayment{})
	code, env := h.do(t, http.MethodPost, "/app/v1/orders/tok-1/pay", map[string]any{}, "")
	if code != 401 || env.SubReturnCode != subUnauthenticated {
		t.Fatalf("%d %+v", code, env)
	}
	if h.metrics.jwt[authjwt.ReasonMissing] != 1 {
		t.Fatalf("jwt failures = %v", h.metrics.jwt)
	}
}

func TestPayOutcomes(t *testing.T) {
	tests := []struct {
		name       string
		payErr     error
		httpStatus int
		rc, sub    int
	}{
		{"success", nil, 200, rcSuccess, subSuccess},
		{"insufficient funds is a business decline", apierr.New(codes.FailedPrecondition, apierr.InsufficientFunds, ""), 200, rcFail, subInsufficientFunds},
		{"already paid", apierr.New(codes.FailedPrecondition, apierr.OrderFinalized, ""), 409, rcFail, subOrderFinalized},
		{"payment-svc down means result unknown", status.Error(codes.Unavailable, "down"), 503, rcProcessing, subSystemError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, &fakePayment{payErr: tt.payErr})
			code, env := h.do(t, http.MethodPost, "/app/v1/orders/tok-1/pay", map[string]any{}, h.token)
			if code != tt.httpStatus || env.ReturnCode != tt.rc || env.SubReturnCode != tt.sub {
				t.Fatalf("%d %+v", code, env)
			}
		})
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./internal/gateway/...`
Expected: FAIL — `undefined: Register`.

- [ ] **Step 3: Implement `internal/gateway/adapter/rest/response.go`**

```go
package rest

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	paymentv1 "paylens/gen/paylens/payment/v1"
	"paylens/internal/platform/apierr"
)

// return_code: what happened to the business operation.
const (
	rcSuccess    = 1
	rcFail       = 2
	rcProcessing = 3 // outcome unknown; the merchant must query later
)

// sub_return_code: the detailed reason. Positive = accepted, negative = rejected.
const (
	subSuccess            = 1
	subDuplicate          = 2
	subInvalidArgument    = -2
	subInvalidMAC         = -3
	subAppNotFound        = -4
	subOrderNotFound      = -5
	subOrderFinalized     = -6
	subInsufficientFunds  = -7
	subUnauthenticated    = -8
	subInvalidCredentials = -9
	subAccountLocked      = -10
	subPhoneTaken         = -11
	subRefConflict        = -12
	subAccountNotFound    = -13
	subUserNotFound       = -14
	subSystemError        = -99
)

type outcome struct {
	httpStatus int
	rc, sub    int
	msg        string
}

var (
	outcomeInvalidArgument = outcome{http.StatusBadRequest, rcFail, subInvalidArgument, "invalid argument"}
	outcomeInvalidMAC      = outcome{http.StatusBadRequest, rcFail, subInvalidMAC, "invalid mac"}
	outcomeUnauthenticated = outcome{http.StatusUnauthorized, rcFail, subUnauthenticated, "missing or invalid access token"}
	outcomeSystemError     = outcome{http.StatusServiceUnavailable, rcProcessing, subSystemError, "system busy, query the result later"}
)

var outcomeByReason = map[string]outcome{
	apierr.InvalidArgument:    outcomeInvalidArgument,
	apierr.AppNotFound:        {http.StatusBadRequest, rcFail, subAppNotFound, "app not found"},
	apierr.OrderNotFound:      {http.StatusNotFound, rcFail, subOrderNotFound, "order not found"},
	apierr.OrderFinalized:     {http.StatusConflict, rcFail, subOrderFinalized, "order already finalized"},
	apierr.InsufficientFunds:  {http.StatusOK, rcFail, subInsufficientFunds, "insufficient funds"},
	apierr.InvalidCredentials: {http.StatusUnauthorized, rcFail, subInvalidCredentials, "invalid phone or password"},
	apierr.AccountLocked:      {http.StatusForbidden, rcFail, subAccountLocked, "account locked"},
	apierr.PhoneTaken:         {http.StatusConflict, rcFail, subPhoneTaken, "phone already registered"},
	apierr.RefConflict:        {http.StatusConflict, rcFail, subRefConflict, "ref reused with different parameters"},
	apierr.AccountNotFound:    {http.StatusNotFound, rcFail, subAccountNotFound, "wallet account not found"},
	apierr.UserNotFound:       {http.StatusNotFound, rcFail, subUserNotFound, "user not found"},
}

type envelopeBody struct {
	ReturnCode    int    `json:"return_code"`
	SubReturnCode int    `json:"sub_return_code"`
	ReturnMessage string `json:"return_message"`
	Data          any    `json:"data,omitempty"`
}

func writeOK(c *gin.Context, sub int, data any) {
	c.JSON(http.StatusOK, envelopeBody{rcSuccess, sub, "success", data})
}

func writeOutcome(c *gin.Context, o outcome) {
	c.JSON(o.httpStatus, envelopeBody{o.rc, o.sub, o.msg, nil})
}

// writeError maps an upstream gRPC error to the public envelope. Errors
// without a known reason are infrastructure trouble: logged, 503, rc=3.
func writeError(c *gin.Context, err error) {
	o, ok := outcomeByReason[apierr.ReasonOf(err)]
	if !ok {
		slog.ErrorContext(c.Request.Context(), "upstream call failed", "err", err, "route", c.FullPath())
		o = outcomeSystemError
	}
	writeOutcome(c, o)
}

type orderView struct {
	OrderToken  string    `json:"order_token"`
	AppID       string    `json:"app_id"`
	AppTransID  string    `json:"app_trans_id"`
	AppUser     string    `json:"app_user"`
	Amount      int64     `json:"amount"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	FailReason  string    `json:"fail_reason,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func toOrderView(o *paymentv1.Order) orderView {
	return orderView{
		OrderToken: o.GetOrderToken(), AppID: o.GetAppId(), AppTransID: o.GetAppTransId(), AppUser: o.GetAppUser(),
		Amount: o.GetAmount(), Description: o.GetDescription(),
		Status:     strings.TrimPrefix(o.GetStatus().String(), "ORDER_STATUS_"),
		FailReason: o.GetFailReason(),
		CreatedAt:  o.GetCreatedAt().AsTime(), UpdatedAt: o.GetUpdatedAt().AsTime(),
	}
}
```

- [ ] **Step 4: Implement `internal/gateway/adapter/rest/auth.go`**

```go
package rest

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	paymentv1 "paylens/gen/paylens/payment/v1"
	"paylens/internal/platform/apierr"
	"paylens/internal/platform/authjwt"
	"paylens/internal/platform/sign"
)

const userIDKey = "user_id"

// appKeys caches merchant apps so MAC checks don't call payment-svc on
// every request. Unknown app ids are not cached.
type appKeys struct {
	client paymentv1.PaymentServiceClient
	ttl    time.Duration
	mu     sync.Mutex
	cache  map[string]cachedApp
}

type cachedApp struct {
	app     *paymentv1.App
	expires time.Time
}

func newAppKeys(client paymentv1.PaymentServiceClient, ttl time.Duration) *appKeys {
	return &appKeys{client: client, ttl: ttl, cache: map[string]cachedApp{}}
}

func (k *appKeys) get(ctx context.Context, appID string) (*paymentv1.App, error) {
	k.mu.Lock()
	c, ok := k.cache[appID]
	k.mu.Unlock()
	if ok && time.Now().Before(c.expires) {
		return c.app, nil
	}
	resp, err := k.client.GetApp(ctx, &paymentv1.GetAppRequest{AppId: appID})
	if err != nil {
		return nil, err
	}
	k.mu.Lock()
	k.cache[appID] = cachedApp{app: resp.GetApp(), expires: time.Now().Add(k.ttl)}
	k.mu.Unlock()
	return resp.GetApp(), nil
}

// verifyMAC writes the error response itself and returns false on failure.
func (h *handler) verifyMAC(c *gin.Context, appID, mac string, fields []string) bool {
	app, err := h.keys.get(c.Request.Context(), appID)
	if err != nil {
		if apierr.ReasonOf(err) == apierr.AppNotFound {
			// Never label with an arbitrary client-supplied id.
			h.metrics.MACFailed("unknown")
		}
		writeError(c, err)
		return false
	}
	if !sign.Verify(app.GetKey1(), mac, fields...) {
		h.metrics.MACFailed(appID)
		writeOutcome(c, outcomeInvalidMAC)
		return false
	}
	return true
}

// requireUser verifies the bearer token locally and stores the user id.
func (h *handler) requireUser(c *gin.Context) {
	token, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	userID, err := h.verifier.Verify(token)
	if err != nil {
		reason := authjwt.ReasonInvalid
		var ve *authjwt.VerifyError
		if errors.As(err, &ve) {
			reason = ve.Reason
		}
		h.metrics.JWTFailed(reason)
		writeOutcome(c, outcomeUnauthenticated)
		c.Abort()
		return
	}
	c.Set(userIDKey, userID)
	c.Next()
}
```

- [ ] **Step 5: Implement `internal/gateway/adapter/rest/merchant.go`**

```go
package rest

import (
	"github.com/gin-gonic/gin"

	paymentv1 "paylens/gen/paylens/payment/v1"
	"paylens/internal/platform/sign"
)

type createOrderRequest struct {
	AppID       string `json:"app_id" binding:"required"`
	AppTransID  string `json:"app_trans_id" binding:"required"`
	AppUser     string `json:"app_user" binding:"required"`
	Amount      int64  `json:"amount" binding:"required,gt=0"`
	Description string `json:"description"`
	CallbackURL string `json:"callback_url" binding:"omitempty,url"`
	MAC         string `json:"mac" binding:"required"`
}

func (h *handler) createOrder(c *gin.Context) {
	var req createOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeOutcome(c, outcomeInvalidArgument)
		return
	}
	fields := sign.CreateOrderFields(req.AppID, req.AppTransID, req.AppUser, req.Amount, req.Description)
	if !h.verifyMAC(c, req.AppID, req.MAC, fields) {
		return
	}
	resp, err := h.payment.CreateOrder(c.Request.Context(), &paymentv1.CreateOrderRequest{
		AppId: req.AppID, AppTransId: req.AppTransID, AppUser: req.AppUser,
		Amount: req.Amount, Description: req.Description, CallbackUrl: req.CallbackURL,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	sub := subSuccess
	if resp.GetDuplicate() {
		sub = subDuplicate
	}
	writeOK(c, sub, toOrderView(resp.GetOrder()))
}

type queryOrderRequest struct {
	AppID      string `json:"app_id" binding:"required"`
	AppTransID string `json:"app_trans_id" binding:"required"`
	MAC        string `json:"mac" binding:"required"`
}

func (h *handler) queryOrder(c *gin.Context) {
	var req queryOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeOutcome(c, outcomeInvalidArgument)
		return
	}
	if !h.verifyMAC(c, req.AppID, req.MAC, sign.QueryOrderFields(req.AppID, req.AppTransID)) {
		return
	}
	resp, err := h.payment.QueryOrder(c.Request.Context(), &paymentv1.QueryOrderRequest{
		AppId: req.AppID, AppTransId: req.AppTransID,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, toOrderView(resp.GetOrder()))
}
```

- [ ] **Step 6: Implement `internal/gateway/adapter/rest/app.go`**

```go
package rest

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	paymentv1 "paylens/gen/paylens/payment/v1"
	userv1 "paylens/gen/paylens/user/v1"
	walletv1 "paylens/gen/paylens/wallet/v1"
)

type userView struct {
	ID        string    `json:"id"`
	Phone     string    `json:"phone"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

func toUserView(u *userv1.User) userView {
	return userView{ID: u.GetId(), Phone: u.GetPhone(), Name: u.GetName(), Status: u.GetStatus(), CreatedAt: u.GetCreatedAt().AsTime()}
}

type registerRequest struct {
	Phone    string `json:"phone" binding:"required"`
	Name     string `json:"name" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (h *handler) register(c *gin.Context) {
	var req registerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeOutcome(c, outcomeInvalidArgument)
		return
	}
	resp, err := h.user.Register(c.Request.Context(), &userv1.RegisterRequest{Phone: req.Phone, Name: req.Name, Password: req.Password})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, toUserView(resp.GetUser()))
}

type loginRequest struct {
	Phone    string `json:"phone" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (h *handler) login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeOutcome(c, outcomeInvalidArgument)
		return
	}
	resp, err := h.user.Login(c.Request.Context(), &userv1.LoginRequest{Phone: req.Phone, Password: req.Password})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, gin.H{"access_token": resp.GetAccessToken(), "expires_at": resp.GetExpiresAt().AsTime()})
}

func (h *handler) me(c *gin.Context) {
	resp, err := h.user.GetUser(c.Request.Context(), &userv1.GetUserRequest{Id: c.GetString(userIDKey)})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, toUserView(resp.GetUser()))
}

func (h *handler) balance(c *gin.Context) {
	resp, err := h.wallet.GetBalance(c.Request.Context(), &walletv1.GetBalanceRequest{UserId: c.GetString(userIDKey)})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, gin.H{"balance": resp.GetBalance(), "currency": resp.GetCurrency()})
}

func (h *handler) transactions(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit")) // 0 → server default
	resp, err := h.wallet.ListTransactions(c.Request.Context(), &walletv1.ListTransactionsRequest{
		UserId: c.GetString(userIDKey), Limit: int32(limit),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]gin.H, 0, len(resp.GetTransactions()))
	for _, t := range resp.GetTransactions() {
		out = append(out, gin.H{"transfer_id": t.GetTransferId(), "type": t.GetType(), "ref": t.GetRef(),
			"amount": t.GetAmount(), "created_at": t.GetCreatedAt().AsTime()})
	}
	writeOK(c, subSuccess, gin.H{"transactions": out})
}

type topupRequest struct {
	Amount int64  `json:"amount" binding:"required,gt=0"`
	Ref    string `json:"ref" binding:"required,max=64"`
}

func (h *handler) topup(c *gin.Context) {
	var req topupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeOutcome(c, outcomeInvalidArgument)
		return
	}
	resp, err := h.wallet.Topup(c.Request.Context(), &walletv1.TopupRequest{
		UserId: c.GetString(userIDKey), Amount: req.Amount, Ref: req.Ref,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, gin.H{"transfer_id": resp.GetTransferId(), "balance": resp.GetBalance()})
}

func (h *handler) payOrder(c *gin.Context) {
	resp, err := h.payment.PayOrder(c.Request.Context(), &paymentv1.PayOrderRequest{
		OrderToken: c.Param("order_token"), UserId: c.GetString(userIDKey),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, toOrderView(resp.GetOrder()))
}
```

- [ ] **Step 7: Implement `internal/gateway/adapter/rest/router.go`**

```go
// Package rest is the public HTTP API: merchant routes authenticated by MAC
// (key1) and app routes authenticated by JWT. It authenticates, translates
// to gRPC and maps results to return_code / sub_return_code.
package rest

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"

	paymentv1 "paylens/gen/paylens/payment/v1"
	userv1 "paylens/gen/paylens/user/v1"
	walletv1 "paylens/gen/paylens/wallet/v1"
	"paylens/internal/platform/authjwt"
)

// Metrics records authentication failures.
type Metrics interface {
	MACFailed(appID string)
	JWTFailed(reason string)
}

// Deps are the upstream clients and settings the routes need.
type Deps struct {
	Payment        paymentv1.PaymentServiceClient
	User           userv1.UserServiceClient
	Wallet         walletv1.WalletServiceClient
	Verifier       *authjwt.Verifier
	Metrics        Metrics
	AppKeyTTL      time.Duration
	RequestTimeout time.Duration
}

type handler struct {
	payment  paymentv1.PaymentServiceClient
	user     userv1.UserServiceClient
	wallet   walletv1.WalletServiceClient
	verifier *authjwt.Verifier
	metrics  Metrics
	keys     *appKeys
}

// Register mounts the merchant and app routes on r.
func Register(r *gin.RouterGroup, d Deps) {
	h := &handler{
		payment: d.Payment, user: d.User, wallet: d.Wallet,
		verifier: d.Verifier, metrics: d.Metrics, keys: newAppKeys(d.Payment, d.AppKeyTTL),
	}
	r.Use(withTimeout(d.RequestTimeout))

	merchant := r.Group("/merchant/v2")
	merchant.POST("/orders", h.createOrder)
	merchant.POST("/orders/query", h.queryOrder)

	app := r.Group("/app/v1")
	app.POST("/auth/register", h.register)
	app.POST("/auth/login", h.login)

	authed := app.Group("", h.requireUser)
	authed.GET("/me", h.me)
	authed.GET("/me/balance", h.balance)
	authed.GET("/me/transactions", h.transactions)
	authed.POST("/topup", h.topup)
	authed.POST("/orders/:order_token/pay", h.payOrder)
}

// withTimeout bounds every upstream call made while serving the request.
func withTimeout(d time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), d)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}
```

- [ ] **Step 8: Run the gateway tests**

Run: `go test ./internal/gateway/...`
Expected: PASS.

- [ ] **Step 9: Implement `internal/gateway/adapter/prom/metrics.go`**

```go
// Package prom exposes gateway authentication metrics to Prometheus.
package prom

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics implements rest.Metrics.
type Metrics struct {
	macFailed *prometheus.CounterVec
	jwtFailed *prometheus.CounterVec
}

// New registers the gateway metrics on reg.
func New(reg prometheus.Registerer) *Metrics {
	f := promauto.With(reg)
	return &Metrics{
		macFailed: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_mac_verify_failed_total",
			Help: "Merchant requests rejected for a bad MAC; app_id is \"unknown\" for apps that do not exist.",
		}, []string{"app_id"}),
		jwtFailed: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_jwt_verify_failed_total",
			Help: "App requests rejected for a missing, expired or invalid access token.",
		}, []string{"reason"}),
	}
}

// MACFailed counts a rejected merchant signature.
func (m *Metrics) MACFailed(appID string) { m.macFailed.WithLabelValues(appID).Inc() }

// JWTFailed counts a rejected access token.
func (m *Metrics) JWTFailed(reason string) { m.jwtFailed.WithLabelValues(reason).Inc() }
```

- [ ] **Step 10: Implement `cmd/api-gateway/main.go`** (composition root)

```go
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	paymentv1 "paylens/gen/paylens/payment/v1"
	userv1 "paylens/gen/paylens/user/v1"
	walletv1 "paylens/gen/paylens/wallet/v1"
	"paylens/internal/gateway/adapter/prom"
	"paylens/internal/gateway/adapter/rest"
	"paylens/internal/platform/authjwt"
	"paylens/internal/platform/config"
	"paylens/internal/platform/grpcx"
	"paylens/internal/platform/httpx"
	"paylens/internal/platform/obs"
	"paylens/internal/platform/runner"
)

type settings struct {
	config.Common
	PaymentAddr      string        `env:"PAYMENT_ADDR,required,notEmpty"`
	UserAddr         string        `env:"USER_ADDR,required,notEmpty"`
	WalletAddr       string        `env:"WALLET_ADDR,required,notEmpty"`
	JWTPublicKeyPath string        `env:"JWT_PUBLIC_KEY_PATH,required,notEmpty"`
	AppKeyTTL        time.Duration `env:"APP_KEY_CACHE_TTL" envDefault:"60s"`
	RequestTimeout   time.Duration `env:"REQUEST_TIMEOUT" envDefault:"5s"`
}

func main() {
	if err := run(); err != nil {
		slog.Error("api-gateway exited", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()
	cfg, err := config.Load[settings]()
	if err != nil {
		return err
	}
	tel, err := obs.Setup(ctx, cfg.Obs())
	if err != nil {
		return err
	}
	defer tel.Shutdown(context.Background()) //nolint:errcheck

	pubPEM, err := os.ReadFile(cfg.JWTPublicKeyPath)
	if err != nil {
		return err
	}
	verifier, err := authjwt.NewVerifier(pubPEM)
	if err != nil {
		return err
	}

	dialer := grpcx.NewDialer(tel)
	paymentConn, err := dialer.Dial(cfg.PaymentAddr)
	if err != nil {
		return err
	}
	defer paymentConn.Close()
	userConn, err := dialer.Dial(cfg.UserAddr)
	if err != nil {
		return err
	}
	defer userConn.Close()
	walletConn, err := dialer.Dial(cfg.WalletAddr)
	if err != nil {
		return err
	}
	defer walletConn.Close()

	engine, api := httpx.New(tel, cfg.ServiceName, nil)
	rest.Register(api, rest.Deps{
		Payment:        paymentv1.NewPaymentServiceClient(paymentConn),
		User:           userv1.NewUserServiceClient(userConn),
		Wallet:         walletv1.NewWalletServiceClient(walletConn),
		Verifier:       verifier,
		Metrics:        prom.New(tel.Registry),
		AppKeyTTL:      cfg.AppKeyTTL,
		RequestTimeout: cfg.RequestTimeout,
	})
	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: engine, ReadHeaderTimeout: 5 * time.Second}

	return runner.Run(ctx, tel.Logger, runner.HTTP("http", srv))
}
```

- [ ] **Step 11: Verify everything compiles and passes**

Run: `go mod tidy && go vet ./... && go test ./...`
Expected: PASS (integration tests skip without `PAYLENS_TEST_MYSQL`).

- [ ] **Step 12: Checkpoint** — `git status` shows only this task's files. Do not commit yet: the phase is committed once at its gate.

---

### Task 14: Containers, the `app` compose profile and the smoke test

**Files:**
- Create: `Dockerfile`, `scripts/smoke.sh`, `README.md` (replace the empty one)
- Modify: `deploy/docker-compose.yml` (add the four services)

**Interfaces:**
- Consumes: all four binaries and their env (Tasks 10–13), dev keys (Task 4), seeds (Task 8)
- Produces: host ports — api-gateway `8080`; admin (`/metrics`) user `8081`, payment `8082`, wallet `8083`; gRPC user `9091`, payment `9092`, wallet `9093`. `make up`, `make smoke`.

- [ ] **Step 1: Write `Dockerfile`**

```dockerfile
# syntax=docker/dockerfile:1
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG SERVICE
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/${SERVICE}

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
ENTRYPOINT ["/app"]
```

- [ ] **Step 2: Add the services to `deploy/docker-compose.yml`**

Insert this block at the top (after `name: paylens`):
```yaml
x-go-service: &go-service
  profiles: [app]
  restart: unless-stopped
  mem_limit: 128m
```

Append under `services:` (after `mysql`):
```yaml
  wallet-svc:
    <<: *go-service
    image: paylens/wallet-svc:dev
    build: { context: .., args: { SERVICE: wallet-svc } }
    environment:
      SERVICE_NAME: wallet-svc
      MYSQL_DSN: paylens:paylens@tcp(mysql:3306)/paylens_wallet?parseTime=true&loc=UTC
    ports: ["8083:8080", "9093:9090"]
    depends_on:
      mysql: { condition: service_healthy }

  user-svc:
    <<: *go-service
    image: paylens/user-svc:dev
    build: { context: .., args: { SERVICE: user-svc } }
    mem_limit: 256m # bcrypt is CPU and memory hungry
    environment:
      SERVICE_NAME: user-svc
      MYSQL_DSN: paylens:paylens@tcp(mysql:3306)/paylens_user?parseTime=true&loc=UTC
      WALLET_ADDR: wallet-svc:9090
      JWT_PRIVATE_KEY_PATH: /keys/jwt_private.pem
    volumes:
      - ./dev-keys:/keys:ro
    ports: ["8081:8080", "9091:9090"]
    depends_on:
      mysql: { condition: service_healthy }
      wallet-svc: { condition: service_started }

  payment-svc:
    <<: *go-service
    image: paylens/payment-svc:dev
    build: { context: .., args: { SERVICE: payment-svc } }
    environment:
      SERVICE_NAME: payment-svc
      MYSQL_DSN: paylens:paylens@tcp(mysql:3306)/paylens_payment?parseTime=true&loc=UTC
      WALLET_ADDR: wallet-svc:9090
    ports: ["8082:8080", "9092:9090"]
    depends_on:
      mysql: { condition: service_healthy }
      wallet-svc: { condition: service_started }

  api-gateway:
    <<: *go-service
    image: paylens/api-gateway:dev
    build: { context: .., args: { SERVICE: api-gateway } }
    environment:
      SERVICE_NAME: api-gateway
      PAYMENT_ADDR: payment-svc:9090
      USER_ADDR: user-svc:9090
      WALLET_ADDR: wallet-svc:9090
      JWT_PUBLIC_KEY_PATH: /keys/jwt_public.pem
    volumes:
      - ./dev-keys:/keys:ro
    ports: ["8080:8080"]
    depends_on:
      user-svc: { condition: service_started }
      payment-svc: { condition: service_started }
      wallet-svc: { condition: service_started }
```

- [ ] **Step 3: Write `scripts/smoke.sh`** and `chmod +x scripts/smoke.sh`

```bash
#!/usr/bin/env bash
# End-to-end check of the synchronous money flow against `make up`.
set -euo pipefail

GW=${GW:-http://localhost:8080}
APP_ID=1001
KEY1=k1-1001-bean-brew
COMPOSE=(docker-compose -f deploy/docker-compose.yml -p paylens)

fail() { echo "FAIL: $*" >&2; exit 1; }
mac() { printf '%s' "$1" | openssl dgst -sha256 -hmac "$KEY1" | awk '{print $NF}'; }
post() { curl -sS -X POST "$GW$1" -H 'Content-Type: application/json' ${3:+-H "Authorization: Bearer $3"} -d "$2"; }
get() { curl -sS "$GW$1" -H "Authorization: Bearer $2"; }
sql() { "${COMPOSE[@]}" exec -T mysql mysql -N -s -upaylens -ppaylens -e "$1" 2>/dev/null; }
expect_rc() { [[ $(jq -r .return_code <<<"$1") == "$2" ]] || fail "$3: expected return_code $2, got $1"; }
merchant_balance() { sql "SELECT balance FROM paylens_wallet.accounts WHERE owner_type='MERCHANT' AND owner_id='$APP_ID'"; }

PHONE="09$(printf '%08d' $(( (RANDOM * 32768 + RANDOM) % 100000000 )))"

echo "1. register $PHONE"
R=$(post /app/v1/auth/register "{\"phone\":\"$PHONE\",\"name\":\"Smoke Test\",\"password\":\"secret123\"}")
expect_rc "$R" 1 register

echo "2. login"
R=$(post /app/v1/auth/login "{\"phone\":\"$PHONE\",\"password\":\"secret123\"}")
expect_rc "$R" 1 login
TOKEN=$(jq -r .data.access_token <<<"$R")

echo "3. topup 100000"
R=$(post /app/v1/topup "{\"amount\":100000,\"ref\":\"smoke-$PHONE\"}" "$TOKEN")
expect_rc "$R" 1 topup

echo "4. merchant $APP_ID creates an order of 30000"
TRANS_ID="$(date +%y%m%d)_smoke-$RANDOM$RANDOM"
SIG=$(mac "$APP_ID|$TRANS_ID|$PHONE|30000|smoke coffee")
R=$(post /merchant/v2/orders "{\"app_id\":\"$APP_ID\",\"app_trans_id\":\"$TRANS_ID\",\"app_user\":\"$PHONE\",\"amount\":30000,\"description\":\"smoke coffee\",\"mac\":\"$SIG\"}")
expect_rc "$R" 1 create-order
ORDER=$(jq -r .data.order_token <<<"$R")
MERCHANT_BEFORE=$(merchant_balance)

echo "5. user pays the order"
R=$(post "/app/v1/orders/$ORDER/pay" '{}' "$TOKEN")
expect_rc "$R" 1 pay

echo "6. merchant queries the order"
R=$(post /merchant/v2/orders/query "{\"app_id\":\"$APP_ID\",\"app_trans_id\":\"$TRANS_ID\",\"mac\":\"$(mac "$APP_ID|$TRANS_ID")\"}")
[[ $(jq -r .data.status <<<"$R") == SUCCEEDED ]] || fail "query: $R"

echo "7. money moved: user -30000, merchant +30000"
R=$(get /app/v1/me/balance "$TOKEN")
[[ $(jq -r .data.balance <<<"$R") == 70000 ]] || fail "user balance: $R"
(( $(merchant_balance) - MERCHANT_BEFORE == 30000 )) || fail "merchant balance did not grow by 30000"

echo "8. ledger sums to zero"
[[ $(sql "SELECT CAST(SUM(balance) AS SIGNED) FROM paylens_wallet.accounts") == 0 ]] || fail "ledger imbalance"

echo "9. every service exposes Prometheus metrics"
# Read the whole body first: `curl | grep -q` fails under pipefail when grep exits early.
metrics() { curl -fsS "localhost:$1/metrics"; }
for port in 8080 8081 8082 8083; do
  grep -q '^go_goroutines' <<<"$(metrics "$port")" || fail "no /metrics on :$port"
done
grep -q 'http_server_request_duration_seconds_count{.*route="/merchant/v2/orders"' <<<"$(metrics 8080)" \
  || fail "gateway RED metrics missing"
grep -q '^paylens_ledger_imbalance' <<<"$(metrics 8083)" || fail "ledger gauge missing"

echo "SMOKE OK"
```

- [ ] **Step 4: Write `README.md`**

````markdown
# paylens

A small payment gateway (merchant orders, wallet users, double-entry ledger) built to learn
production-grade monitoring of Go microservices with Prometheus, Grafana, Loki, Tempo and OpenTelemetry.

Design: [docs/.superpower/specs/2026-12-11-paylens-bootstrap-design.md](docs/.superpower/specs/2026-12-11-paylens-bootstrap-design.md)

## Quick start

Requirements: Go 1.27+, docker + docker-compose + docker-buildx, colima with at least 6 CPU / 8 GiB
(`colima start --cpu 6 --memory 8`), `buf`, `jq`, `openssl`.

```bash
make up      # build and start MySQL + services
make smoke   # register → login → topup → order → pay → query
make down    # stop (make reset also wipes MySQL data)
```

| Service | Public / admin | gRPC |
|---|---|---|
| api-gateway | http://localhost:8080 (API + /metrics) | — |
| user-svc | http://localhost:8081/metrics | localhost:9091 |
| payment-svc | http://localhost:8082/metrics | localhost:9092 |
| wallet-svc | http://localhost:8083/metrics | localhost:9093 |

Call a gRPC service directly (server reflection is on):

```bash
buf curl --protocol grpc --http2-prior-knowledge --data '{"user_id":"<id>"}' \
  http://localhost:9093/paylens.wallet.v1.WalletService/GetBalance
```

## Development

```bash
make proto             # buf lint + generate
make test              # unit tests
make up-infra test-integration   # wallet tests against real MySQL
```
````

- [ ] **Step 5: Bring the stack up**

Run: `make reset; make up`
Expected: all five containers healthy/running (`docker-compose -f deploy/docker-compose.yml -p paylens ps`). If a service restarts, read `make logs` before changing anything.

- [ ] **Step 6: Run the smoke test**

Run: `make smoke`
Expected: steps 1–9 print and the script ends with `SMOKE OK`.

- [ ] **Step 7: Confirm an outage is logged with a trace id and surfaces as rc=3**

Happy-path requests log nothing, so cause an upstream failure on purpose: stop wallet-svc, then register a user (user-svc needs wallet to open the account). Run it with bash; zsh does not word-split `$C`.
```bash
C="docker-compose -f deploy/docker-compose.yml -p paylens --profile infra --profile app"
$C stop wallet-svc
curl -s -w ' HTTP %{http_code}\n' -XPOST localhost:8080/app/v1/auth/register -H 'Content-Type: application/json' \
  -d "{\"phone\":\"09$(date +%s | tail -c 9)\",\"name\":\"Outage\",\"password\":\"secret123\"}"
$C logs --no-log-prefix api-gateway | grep '"level":"ERROR"' | tail -1
$C logs --no-log-prefix user-svc | grep -c '"level":"ERROR"'
$C start wallet-svc
```
Expected:
- The response is `{"return_code":3,"sub_return_code":-99,...} HTTP 503`. Timing depends on the gRPC channel state:
  - fast, with `Unavailable`; or
  - after `REQUEST_TIMEOUT` (5s), with `DeadlineExceeded`, when user-svc's call waits for a connection until the gateway's deadline cancels it.
- The gateway logs `upstream call failed` as JSON with `trace_id` and `span_id`.
- user-svc logs `0` ERROR lines. `apierr.Unexpected` passes `Unavailable`, `DeadlineExceeded` and `Canceled` through without logging: a dependency outage, or a caller giving up, is not a bug here.

- [ ] **Step 8: Full verification**

Run: `go vet ./... && go test ./... && make test-integration && make smoke`
Expected: all green.

- [ ] **Step 9: Checkpoint** — `git status`; show the user the summary. The phase is committed once at Gate E.

> **Gate E** — run the gate and stop for user review. Plan 1 is done when Gate E passes.

---

## Self-review notes (for the plan author)

- Spec coverage for Plan 1: §2.1 API (all routes), §2.2 four services, §2.3 double-entry + imbalance gauge, §2.4 MySQL, §3.1 metrics/traces/logs plumbing (exporters wait for Plan 2's collector), §3.4 conventions and business metrics except Kafka/webhook ones, §4 structure, §5 error handling (outbox gap is Plan 2), §7 unit + integration + smoke. Deferred to Plan 2/3 by design: Kafka/RabbitMQ/notification/merchant-mock, observability containers, dashboards, alerts, promtool, k6, roadmap doc, `docs/conventions.md`.
- Names cross-checked: `apierr.*` reasons, `obs.ExemplarLabels`, `grpcx.Server.Health`, `runner.GRPC`, `walletgrpc.NewServer(svc, log)`, `payment.ErrOrderFinalized` mapping from wallet `REF_CONFLICT`, gateway `sub*` constants used in tests.
