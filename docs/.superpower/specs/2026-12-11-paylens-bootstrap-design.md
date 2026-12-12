# paylens — Bootstrap Design (walking skeleton)

- Date: 2026-12-11
- Status: Approved (brainstorming)
- Goal: pet project để học monitoring microservice chuyên sâu (Prometheus + LGTM + OpenTelemetry) trên một domain payment gateway có nghĩa, chạy hoàn toàn local bằng Docker.

## 1. Phạm vi

Bootstrap = **walking skeleton**: tất cả service chạy được, happy path end-to-end (đăng ký → nạp tiền → merchant tạo order → user thanh toán → callback), RED metrics + traces + logs chảy vào Grafana, 2 dashboard, các alert mẫu, load generator. Những phần nâng cao (SLO, outbox, native histograms, HA...) là các bài học sau, mỗi bài có spec/plan riêng.

Ngoài phạm vi bootstrap: transactional outbox, refund, P2P transfer, rút tiền, settlement, order-expiry sweeper, refresh token, payment PIN, fault injection trong wallet, HA/long-term storage, Kubernetes.

Branding: tên trung lập `paylens`. Mượn các pattern **public** của payment gateway VN (mô hình order, MAC key1/key2, callback, query, return_code) — không dùng thương hiệu hay kiến thức nội bộ của bất kỳ công ty nào.

## 2. Domain & flow

```
k6(merchant) ─MAC─┐
                  ├─► api-gateway (Gin) ── verify JWT local bằng public key
k6(user)   ─JWT───┘      │ gRPC
           ┌─────────────┼──────────────┐
           ▼             ▼              ▼
       user-svc ──► payment-svc ──► wallet-svc
       db:user       db:payment      db:wallet (double-entry ledger)
           └── Register → wallet.OpenAccount ──┘
                         │ Kafka: payment.events
                         ▼
                 notification-svc
                  ├─ Kafka consumer group → publish job vào RabbitMQ (webhook.delivery)
                  └─ RabbitMQ consumer → HTTP POST callback ──► merchant-mock
                       retry: TTL retry-queue (backoff); quá N lần → webhook.delivery.dlq
```

Vòng tiền khép kín: `bank_clearing` (SYSTEM) → user (topup) → merchant (payment).

### 2.1 Public API (api-gateway)

**Merchant routes** — auth bằng MAC HMAC-SHA256 với `key1` của app:

| Method | Path | Mô tả |
|---|---|---|
| POST | `/merchant/v2/orders` | Tạo order. Body: `app_id`, `app_trans_id` (`yymmdd_xxx`, unique theo `app_id`), `app_user`, `amount`, `description`, `callback_url`, `mac`. Trả `order_token`, trạng thái `PENDING`. Trùng `app_trans_id` → trả lại order cũ (idempotent). |
| POST | `/merchant/v2/orders/query` | Merchant poll trạng thái theo `app_id` + `app_trans_id` + `mac`. |

**App routes** — người dùng ví:

| Method | Path | Auth | Mô tả |
|---|---|---|---|
| POST | `/app/v1/auth/register` | — | `phone`, `name`, `password` → tạo user + ví |
| POST | `/app/v1/auth/login` | — | `phone`, `password` → `access_token` (JWT) |
| GET | `/app/v1/me` | JWT | Thông tin user |
| GET | `/app/v1/me/balance` | JWT | Số dư ví |
| GET | `/app/v1/me/transactions` | JWT | Lịch sử giao dịch (ledger entries của user) |
| POST | `/app/v1/topup` | JWT | Nạp tiền từ ngân hàng giả: `amount`, `ref` (idempotent) |
| POST | `/app/v1/orders/{order_token}/pay` | JWT | User xác nhận thanh toán order; `user_id` lấy từ token |

- Callback tới merchant ký bằng `key2`; merchant trả `return_code=1` mới tính ack.
- Response chung: `return_code` (1 = success, 2 = fail, 3 = processing/unknown), `sub_return_code` (mã chi tiết, tập hữu hạn), `return_message`.
- Apps (`app_id`, `key1`, `key2`) và merchant accounts seed sẵn; 3–4 app với hành vi khác nhau để demo phân tách theo merchant.
- JWT: Ed25519, TTL 15 phút, claim `sub` = user_id. Dev keypair ở `deploy/dev-keys/` (ghi rõ chỉ dùng local); gateway đọc public key lúc khởi động, user-svc đọc private key.

### 2.2 Services

| Service | Transport | Storage | Trách nhiệm |
|---|---|---|---|
| api-gateway | HTTP (Gin); gRPC client | — | Verify MAC (key1 lấy từ payment-svc, cache in-memory) và JWT; map gRPC status ↔ return_code |
| user-svc | gRPC | MySQL `paylens_user` (users) | `Register` (tạo user + `wallet.OpenAccount` trong cùng flow; wallet lỗi → rollback user; `OpenAccount` idempotent theo `owner_id` nên retry an toàn), `Login` (bcrypt, phát JWT; sai 5 lần → `LOCKED`), `GetUser` |
| payment-svc | gRPC server; gRPC client → wallet | MySQL `paylens_payment` (apps, orders) | State machine `PENDING → SUCCEEDED/FAILED`; `Pay` gọi `wallet.Pay`; publish `payment.events` sau commit; `GetApp` cho gateway |
| wallet-svc | gRPC | MySQL `paylens_wallet` (accounts, transfers, ledger_entries) | Double-entry ledger; `OpenAccount`, `Topup`, `Pay`, `GetBalance`, `ListTransactions`; lỗi `INSUFFICIENT_FUNDS` |
| notification-svc | Kafka consumer, RabbitMQ pub/sub, HTTP client | — | Bridge event → webhook job; deliver callback ký `key2`; retry/DLQ |
| merchant-mock | HTTP | — | Nhận callback; env cấu hình error rate & latency |

### 2.3 Wallet double-entry model

- `accounts(id, owner_type USER|MERCHANT|SYSTEM, owner_id, balance, currency=VND)` — một account/user, một account/merchant (`app_id`), một SYSTEM `bank_clearing` (được phép âm).
- `transfers(id, type TOPUP|PAYMENT, ref, amount, created_at)`, unique `(type, ref)` → chống xử lý trùng.
- `ledger_entries(id, transfer_id, account_id, amount)` — mỗi transfer đúng 2 entry, tổng = 0.
- Transaction: lock các account bằng `SELECT ... FOR UPDATE` theo thứ tự id tăng dần (tránh deadlock), kiểm tra số dư (trừ SYSTEM), ghi transfer + 2 entries, cập nhật balance.
- Invariant: tổng `balance` mọi account = 0. Job định kỳ (30s) trong wallet-svc export gauge `paylens_ledger_imbalance`; alert `LedgerImbalance` khi ≠ 0.

### 2.4 Infra
MySQL 8.4 LTS (1 instance, 3 DB: `paylens_user`, `paylens_payment`, `paylens_wallet`), Kafka 4.x KRaft single broker, RabbitMQ 4.x (management + prometheus plugin).

## 3. Observability

### 3.1 Signal paths (Approach A: Prometheus pull + OTel)
- **Metrics**: `prometheus/client_golang`, mỗi service expose `/metrics`; Prometheus scrape (pull). Exemplars gắn `trace_id`.
- **Traces**: OTel SDK → OTLP → OTel Collector (contrib) → Tempo. Tempo metrics-generator (span metrics + service graph) remote_write vào Prometheus.
- **Logs**: `log/slog` JSON ra stdout + otelslog bridge → OTLP → Collector → Loki (OTLP native). Log có `trace_id`, `span_id`.
- **Alerting**: Prometheus rules → Alertmanager → webhook receiver (log console).

### 3.2 Components
Prometheus 3.x, Alertmanager, Grafana 12.x, Loki 3.x, Tempo 2.x, otel-collector-contrib, mysqld_exporter, kafka-exporter, RabbitMQ built-in `:15692`, cAdvisor, node-exporter. Meta-monitoring: Prometheus, Collector, Loki, Tempo tự scrape.

### 3.3 As-code
- Grafana provisioning: datasources (Prometheus/Loki/Tempo với exemplar → trace → log links), dashboards JSON.
- Prometheus: `recording.rules.yml`, `alerts.rules.yml`, kèm `promtool check` + `promtool test rules`.
- Skeleton artifacts: dashboard **Service Overview (RED)** (biến `service`), dashboard **Infra** (MySQL/Kafka/RabbitMQ); alerts: `HighHttp5xxRate`, `HighLatencyP99`, `KafkaConsumerLagHigh`, `LedgerImbalance`.

### 3.4 Metric conventions (chi tiết ở `docs/conventions.md`)
- Đơn vị trong tên (`_seconds`, `_bytes`, `_total`); metric nghiệp vụ prefix `paylens_`.
- Label có giới hạn: `service`, `route` (template, không raw path), `app_id`, `return_code`, `sub_return_code`, gRPC `code`, `reason`, `result`. Không bao giờ dùng id (order_token, app_trans_id, user_id, phone) làm label.
- Classic histograms trong skeleton.
- Business metrics tối thiểu:
  - `paylens_orders_created_total{app_id}`, `paylens_payments_total{app_id,result}`
  - `paylens_mac_verify_failed_total{app_id}`, `paylens_jwt_verify_failed_total{reason}`
  - `paylens_logins_total{result}`, `paylens_account_locked_total`
  - `paylens_transfers_total{type,result}`, `paylens_transfer_amount_vnd_total{type}`, `paylens_ledger_imbalance`
  - `paylens_event_publish_failed_total`, `paylens_webhook_deliveries_total{result}`

## 4. Code structure

Một Go module (Go latest stable; Docker build dùng `golang` image cùng version).

```
cmd/{api-gateway,user-svc,payment-svc,wallet-svc,notification-svc,merchant-mock}/main.go
internal/{gateway,user,payment,wallet,notification,mock}/   # domain + handler + repo
internal/platform/{config,obs,httpx,grpcx,mysqlx,kafkax,rabbitx,sign,authjwt}/
proto/paylens/{user,payment,wallet}/v1/*.proto              # buf lint + generate
deploy/docker-compose.yml                                   # profiles: infra, app, obs, load
deploy/{mysql/init,dev-keys,prometheus,alertmanager,grafana,loki,tempo,otel-collector,k6}/
docs/{conventions.md,lessons/00-roadmap.md,.superpower/}
Dockerfile   # multi-stage, ARG SERVICE, distroless runtime
Makefile     # up, down, proto, build, test, smoke, rules-test
```

Libraries: Gin + `otelgin`; grpc-go + `otelgrpc` stats handler + `go-grpc-middleware/providers/prometheus`; `franz-go` + `kprom`/`kotel`; `amqp091-go` (instrument thủ công, propagate trace qua headers); `database/sql` + `go-sql-driver/mysql` + `otelsql` + `collectors.NewDBStatsCollector`; `golang-jwt/jwt/v5`; `golang.org/x/crypto/bcrypt`; env config. Không ORM; schema bằng init SQL.

Mọi service: `/metrics`, `/healthz`, `/readyz` (gRPC services thêm grpc health), graceful shutdown, resource attributes `service.name`/`service.version`.

## 5. Error handling
- gRPC status → `return_code`/`sub_return_code` tại gateway.
- Lỗi nghiệp vụ (`INSUFFICIENT_FUNDS`, sai mật khẩu, MAC sai, token hết hạn) là kết quả bình thường: đếm bằng label `result`/`reason`, **không** tính là 5xx, không alert theo từng lỗi.
- Lỗi hạ tầng (DB/Kafka down) → `return_code=3` + log error, không panic.
- Kafka publish fail sau DB commit: log + `paylens_event_publish_failed_total` (gap có chủ đích → bài outbox).
- Webhook: non-2xx hoặc `return_code != 1` → retry qua TTL queue; vượt max attempts → DLQ.

## 6. Load generation
k6:
- `setup`: đăng ký N user, login, topup.
- Vòng lặp: merchant tạo order → user pay bằng JWT → merchant query (một phần poll trước khi pay xong).
- Gặp 401 (token hết hạn) → login lại.
- Trộn: tỉ lệ user hết tiền, duplicate `app_trans_id`, một app ký sai MAC ~5%, một nhóm user cố tình sai mật khẩu (tín hiệu brute-force).
- Kết quả k6 có thể remote_write vào Prometheus.

## 7. Testing
- Unit: `sign` (MAC), `authjwt`, payment state machine, wallet transfer logic (fake repo: double-entry tổng = 0, lock order, idempotent ref), user login lock-out.
- `promtool test rules` cho alerts.
- `make smoke`: register → login → topup → create order → pay → query; assert số dư user giảm và merchant tăng đúng amount; assert `up == 1` mọi target (Prometheus API); assert có trace chứa span của gateway/payment/wallet/notification (Tempo API).

## 8. Definition of Done (bootstrap)
1. Từ máy sạch: `make up` dựng toàn bộ stack; `make smoke` pass.
2. Grafana: 2 dashboard có data khi k6 chạy.
3. Exemplar trên panel latency → trace trong Tempo → logs trong Loki.
4. Tắt merchant-mock → DLQ tăng; k6 tải nặng → ít nhất một alert firing trong Alertmanager.
5. `paylens_ledger_imbalance == 0` suốt quá trình chạy k6.
6. README (setup + `colima start --cpu 6 --memory 8`) và `docs/lessons/00-roadmap.md`.

## 9. Resource budget
Ước tính ~5–6GB RAM cho toàn stack. Compose profiles để bật dần; đặt memory limit cho từng container.

## 10. Learning roadmap (sau bootstrap)
1. PromQL fundamentals (rate/irate/increase, histogram_quantile, staleness)
2. Metric design & cardinality
3. Recording rules + SLO multi-window multi-burn-rate
4. Alerting best practice (routing, inhibition, silence, runbook)
5. Business metrics: funnel theo app_id, dashboard Money Flow (topup vs payment, số dư theo owner_type)
6. Async monitoring: Kafka lag, RabbitMQ DLQ, transactional outbox
7. MySQL: slow query, lock wait (hot merchant account), connection pool
8. Auth & security signals: brute-force detection, bcrypt CPU cost, JWT failures
9. Native histograms, exemplars nâng cao
10. Tracing nâng cao: tail-based sampling, span metrics, service graph
11. Logs: LogQL, log-based metrics, structured metadata
12. Scale: HA Prometheus, remote_write, Thanos/Mimir/VictoriaMetrics
13. Bonus: Pyroscope profiling, blackbox exporter, chaos
