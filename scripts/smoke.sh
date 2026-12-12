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
