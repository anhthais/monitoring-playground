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
