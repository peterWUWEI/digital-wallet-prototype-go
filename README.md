# digital-wallet-prototype-go

This project is a **Digital Wallet backend service** for a sample e‑commerce platform. It is designed to safely handle wallet balances, deposits, withdrawals, and transaction history, even when many requests happen at the same time.

The service is built with **Golang, MySQL, and Redis**.

- **Golang** is used to build a fast, simple, and stateless API service.
- **MySQL (InnoDB)** stores all wallet balances and transactions and guarantees data consistency using database transactions.
- **Redis** is used for temporary and shared data such as idempotency keys, OTP validation, and (when `REDIS_ENABLED=true`) per-user **deposit** vs **withdraw** daily/weekly volume counters for limit enforcement (`WALLET_*_DEPOSIT_LIMIT_CENTS` / `WALLET_*_WITHDRAW_LIMIT_CENTS`; see `[.env.example](.env.example)`).

The overall design focuses on **correct money handling**, safe retries, and the ability to scale by running multiple service instances.

---

## Architecture Diagram

- `[Architecture.puml](Architecture.puml)`

For deeper design notes, see `[DESIGN.md](DESIGN.md)`.

---

## High-level design decisions and trade-offs

- **MySQL is the system of record.** Balances and ledger rows live in InnoDB; money-moving paths use explicit transactions and `SELECT … FOR UPDATE` on the wallet row so concurrent deposits and withdrawals serialize per wallet and cannot produce lost updates or negative balances.

- **Idempotency is enforced in the database, not only in application logic.** `transaction.idempotency_key` is globally unique. The API looks up an existing row before doing work; duplicate keys with a different wallet, type, or amount return **409 Conflict**. Races on insert are handled so retries stay safe without a separate idempotency cache. *Trade-off:* retries always consult MySQL; there is no Redis layer caching full idempotency responses (see also [DESIGN.md](DESIGN.md) for broader retry and failure discussion).

- **Redis is optional but recommended for multi-instance setups.** When `REDIS_ENABLED=true`, Redis backs withdraw OTP codes, distributed wrong-OTP counters (wallet freezes after `OTP_MAX_ATTEMPTS` **consecutive** invalid non-empty OTP checks, even when no OTP is cached), and **deposit/withdraw volume reservations** for configurable daily/weekly caps (`WALLET_*_LIMIT_CENTS`). With Redis off, OTP and failure counts are **in-memory per process** (not shared across replicas), and volume limits fall back to summing **COMPLETED** rows in MySQL—correct but heavier under load.

- **Payment integration is mocked in-repo.** Deposit and withdrawal call a mock gateway so the service can demonstrate “external PSP first, then ledger commit” style ordering without a real processor. Production would swap the `paymentgateway.Gateway` implementation and tighten timeouts/retries.

- **Amounts are integer cents.** This avoids floating-point rounding in financial code.

- **Fraud detection and abuse controls (implemented vs future).** **Today** the service uses **rule-based, synchronous** checks rather than a dedicated fraud suite: **withdrawal OTP** (Redis-backed when enabled) so a stolen JWT alone cannot drain a wallet; **wallet freeze** after too many consecutive invalid OTP attempts (`OTP_MAX_ATTEMPTS`), including when no OTP is stored; **per-user deposit and withdrawal velocity limits** (daily/weekly caps in cents, Redis counters with MySQL fallback); **idempotent deposits/withdrawals** to prevent replay-style double spends; **JWT-scoped access** (users only see their own wallet); and **FROZEN** wallet status blocking money movement until unfreeze. **Further hardening** could include: **(1) Real-time, pre-transaction** screening—geolocation, device ID, IP and ASN reputation, velocity across accounts—fed into a **risk scoring engine** that approves, challenges, or blocks before the ledger or PSP is touched. **(2) Asynchronous fraud analysis**—stream or batch **pattern** and **graph** analysis (shared devices, counterparty rings), plus **ML** on labeled outcomes, using columnar stores such as **ClickHouse** or **BigQuery** for scale; the wallet API would publish events or mirror data while online paths stay fast.

- **Auth is JWT-only; the service does not store passwords.** `sub` maps to `user_id`; JWKS (RS256) or HS256 (local dev) is configured via env. Withdrawals add an OTP step (logged to stdout in dev instead of real email).

- **Operational guardrails.** One wallet per user is enforced with a unique `user_id` on `wallet`. `POST /wallet/unfreeze` is restricted to loopback clients by default so it is harder to expose accidentally; Docker Compose sets `WALLET_UNFREEZE_ALLOW_NON_LOOPBACK` where the client IP is not `127.0.0.1`.

For concurrency, idempotency details, security notes, and scaling ideas, see [DESIGN.md](DESIGN.md).

## Setup & run instructions

**Docker Compose (this repo’s MySQL image):** On the **first** start with an **empty** data volume, the official MySQL entrypoint runs `sql/*.sql` in name order (see `[Dockerfile.mysql](Dockerfile.mysql)`), so both the schema and seed run automatically. If you need a clean slate, use `docker compose … down -v` and bring the stack up again.

**Manual MySQL** (Perform only if you did a clean restart):

```bash
mysql -h 127.0.0.1 -P 3306 -u app -p digital_wallet < sql/001_init_schema.sql
mysql -h 127.0.0.1 -P 3306 -u app -p digital_wallet < sql/002_seed_test_data.sql
```

Adjust host, port, and user to match your setup. The seed step is optional if you only want an empty schema.

### Docker (MySQL, Redis, API)

#### Full stack (MySQL + Redis + Gin API)

Copy `[.env.example](.env.example)` to `.env` at the project root, then change any values you need for your machine.

Starts MySQL (with schema from `sql/`), Redis, and the API on **[http://localhost:8080](http://localhost:8080)**:

```bash
docker compose -f docker-compose.local.yml up --build
```

The API container uses `DB_HOST=mysql`, `REDIS_ADDR=redis:6379`, and `REDIS_ENABLED=true`. It loads the project-root `**.env**` via `env_file`; the `environment` block overrides `DB_HOST`, Redis, and JWT so values meant for host `go run` do not break in-cluster DB/Redis. Put `**WALLET_*_LIMIT_CENTS**` (and other settings) in `.env`. At startup the API logs the effective wallet limits and `redis=true/false`.

#### Database credentials

- **database**: `digital_wallet`
- **root user**: `root` / `root`
- **app user**: `app` / `app`

#### Stop services

```bash
docker compose -f docker-compose.local.yml down
```

#### Reset data (removes volumes)

```bash
docker compose -f docker-compose.local.yml down -v
```

---

### API documentation

#### Swagger / OpenAPI

- **Testing Bearer Token (HS256 dev mode):** With the API using **`JWT_HS256_SECRET`** and **`JWT_JWKS_URL` empty** (the default local setup), generate a token from the repo root:

  ```bash
  go run ./scripts/gen_jwt.go
  ```

  The script calls `config.LoadDotEnv()`, so it picks up your project **`.env`**. It signs with `JWT_HS256_SECRET` (default `dev-secret` if unset — match the API, e.g. Compose overrides the container to `dev-secret`). Claims come from **`JWT_SUB`** (maps to `user_id`; default matches `[sql/002_seed_test_data.sql](sql/002_seed_test_data.sql)`) and **`JWT_EMAIL`** (for withdraw OTP flows). The token is valid for **24 hours**; run the command again anytime you need a fresh one.

  Copy the printed line and use it as **`Authorization: Bearer <token>`** in curl or in Swagger UI (**Authorize** — paste the token only, not the word `Bearer`, unless the UI asks for the full header value).

  If the API has **`JWT_ISSUER`** or **`JWT_AUDIENCE`** set, the verifier expects matching `iss` / `aud` on the token; the current generator does not add those, so leave those env vars empty for typical local testing, or sign tokens that include the same claims.

- **UI:** [http://localhost:8080/docs](http://localhost:8080/docs)
- **OpenAPI 3 YAML:** [http://localhost:8080/openapi.yaml](http://localhost:8080/openapi.yaml)

No authentication is required to view these. Each operation includes sample requests and responses.

---

### API server (Gin)

#### Run locally (Go toolchain)

Point at MySQL/Redis on the host (see `[.env.example](.env.example)`):

```bash
go run ./cmd/api
```

By default the server listens on `:8080`.

#### Auth (JWT)

These routes require `Authorization: Bearer <token>`:

- All of `/api/v1/*`

Public routes (no JWT): `GET /health`, `GET /docs`, `GET /openapi.yaml`, and `/mock/payment-gateway/v1/*`.

Supported verification modes:

- **JWKS (RS256)**: set `JWT_JWKS_URL` (and optionally `JWT_ISSUER`, `JWT_AUDIENCE`)
- **HS256 (dev only)**: set `JWT_HS256_SECRET`

The service expects:

- `**sub` claim**: treated as `user_id` (UUID string)
- `**email` claim**: used for withdraw OTP delivery

Dev tokens: `go run ./scripts/gen_jwt.go` (reads `.env` when present).

#### API routes (v1)

- `POST /api/v1/wallet` (one wallet per user; returns 409 if a wallet already exists)
- `GET /api/v1/wallet`
- `POST /api/v1/wallet/unfreeze` (JWT required; dev testing: `FROZEN` → `ACTIVE` and clears OTP failure counter). By default the TCP client must be **loopback** (`RemoteAddr`). With **Docker** port mapping, use `**WALLET_UNFREEZE_ALLOW_NON_LOOPBACK=true`** (set in `docker-compose.local.yml` for the API service) so calls from the host work.
- `POST /api/v1/wallet/deposit` (requires `Idempotency-Key`)
- `POST /api/v1/wallet/withdraw/otp`
- `POST /api/v1/wallet/withdraw` (requires `Idempotency-Key` + `otp_code`)
- `GET /api/v1/transactions` — paginated (`page`, `page_size` default 10, max 100); optional filters `type`, `created_from` / `created_to` (RFC3339), `min_amount_cents` / `max_amount_cents`; response `{ items, page, page_size, total }`

#### Withdraw OTP (email)

OTP delivery is a **local/dev logger** by default so you can exercise flows without real email.

If `REDIS_ENABLED=true`, OTP state is stored in Redis; otherwise it uses in-memory storage.

#### Redis when running the API on the host

If you use Docker only for Redis (or the full stack without the `api` service), start dependencies then set in `.env`:

- `REDIS_ENABLED=true`
- `REDIS_ADDR=127.0.0.1:6379`

---

## Environment variables reference

See `[.env.example](.env.example)` for HTTP, database, JWT, Redis, OTP, and wallet limit settings.

---

## Unit/Integration Tests

```bash
go test ./...
```

### Test coverage

Per-package percentages print if you add `-cover`:

```bash
go test ./... -cover
```

To merge coverage from all packages into a single profile and inspect it:

```bash
go test ./... -coverprofile=coverage.out
go tool cover -func coverage.out
```

The last line of the `go tool cover` output is the **total** statement coverage across included packages. For a **browser report** (highlighted lines):

```bash
go tool cover -html coverage.out -o coverage.html
```

Coverage artifacts (`coverage.out`, `coverage.html`, etc.) match `coverage.*` in [`.gitignore`](.gitignore) and are not committed.

**Windows (PowerShell):** quote the profile flag so it is not parsed as a separate argument:

```powershell
go test ./... "-coverprofile=coverage.out"
go tool cover -func coverage.out
go tool cover -html coverage.out -o coverage.html
```

For loading schema and seed rows, see **Load SQL schema and sample test data** above.

---

## Launch this Project in AWS

### Production Setup Plan

A typical production layout keeps the same logical split as local development: **Aurora MySQL** for durable money state, **Redis** for shared ephemeral and coordination data, **ECS** for stateless API tasks, and optionally **Amazon S3** for long-term retention of older ledger data.

**Amazon Aurora MySQL** (or Aurora-compatible engine) fits this service because balances and transactions already assume a strongly consistent relational store with row-level locking. Run the schema from [`sql/001_init_schema.sql`](sql/001_init_schema.sql) against the cluster, use a dedicated database user with least privilege, and point the API at the **writer endpoint** for all balance-changing traffic. Read replicas can serve read-heavy paths later (for example transaction history), while wallet updates should stay on the primary.

**Amazon S3** is a natural place to **archive or soft-delete aged transactions** (for example after **90 days**) so the primary database stays small and fast while you keep an auditable history. A common pattern is a **scheduled job** (Lambda, ECS scheduled task, or Step Functions) that selects rows older than the retention window, writes them to S3 as **JSON Lines, Parquet, or CSV** under a prefix such as `transactions/year=YYYY/month=MM/`, optionally **verifies** the upload, then either **removes** those rows from MySQL or marks them **archived** (soft delete via `archived_at` / `s3_key` columns—an extension beyond the current prototype schema). Enable **default encryption** (SSE-S3 or SSE-KMS), **block public access**, and use **lifecycle rules** to transition objects to **S3 Glacier** or Glacier Deep Archive if you need cheaper multi-year retention. Compliance and dispute workflows can read historical data from S3 (Athena, Glue, or ad hoc tools) without loading the operational cluster. This repository does not implement export or archival jobs; treat them as part of your platform layer alongside Terraform and ECS.

**Amazon ElastiCache for Redis** is the managed option that matches `REDIS_ENABLED=true` in this repo. Redis here is **not** a cache for wallet balances; it holds **OTP state**, **wrong-OTP counters** (wallet freeze), and **per-user deposit/withdraw volume reservations** for limit enforcement. Use a replication group in the same VPC as ECS, enable TLS and auth where your client supports it, and set `REDIS_ADDR` (and password if used) from configuration. If Redis is unavailable, the API can still protect money using MySQL, but multi-instance OTP and fast volume accounting degrade—so treat Redis as a **dependency for correct multi-replica behavior**, not an optional performance tweak.

**Amazon ECS** (often **Fargate** for operations simplicity) runs the Gin API as one or more tasks behind an **Application Load Balancer**. The tasks are stateless: scale on CPU, memory, or request count; no sticky sessions are required. Inject secrets (`DB_PASSWORD`, `JWT_JWKS_URL` or signing keys, `REDIS_PASSWORD`) via **Secrets Manager** or **SSM Parameter Store**, and map the rest from [`.env.example`](.env.example) into the task definition environment. Use **IAM roles for tasks** for AWS API access, and terminate TLS at the ALB.

**Networking and security:** Place Aurora, ElastiCache, and ECS tasks in private subnets; allow the security group for ECS tasks to reach Aurora and Redis on the database/cache ports only. Restrict admin access to the data tier. For JWT validation in production, prefer **JWKS** (`JWT_JWKS_URL`) against your identity provider rather than shared HS256 secrets.

**Encryption in transit:** Expose the API to clients only over **HTTPS** on the ALB (modern TLS policy, optional HTTP→HTTPS redirect). Traffic between the ALB and ECS targets can use **TLS to the container** if your threat model requires encryption inside the VPC; otherwise it often stays HTTP on the private listener while still protected by network isolation. From ECS tasks to **Aurora**, enable **SSL/TLS for MySQL** (Aurora supports TLS to the cluster endpoint; use a client configuration that verifies the server certificate—`go-sql-driver/mysql` accepts DSN options such as `tls=true` or a registered TLS config name once you align with your CA bundle). From tasks to **ElastiCache**, turn on **in-transit encryption** for the replication group and connect with a **TLS-enabled Redis client** (for example a `rediss://` URL or TLS options in the Go Redis driver) so OTPs and limit state are not sent in cleartext on the wire. Together, these layers ensure user and inter-service data moves over encrypted channels where it leaves a trusted boundary or crosses sensitive segments.

**Encryption at rest:** **Aurora** storage is encrypted with **AWS KMS** when you create the cluster with encryption enabled (default for new clusters in many flows); automated backups, snapshots, and replicas use the same key material. **ElastiCache for Redis** offers **at-rest encryption** for the replication group so persisted RDB/AOF-style data and replicas are stored encrypted. **Secrets Manager** and **SSM Parameter Store** (SecureString) encrypt secret values at rest with KMS; inject DB and Redis credentials from there rather than baking them into images. For **ECS on Fargate**, ephemeral task storage is encrypted; if you use **ECS on EC2**, enable encryption for the **EBS** volumes backing the hosts. **CloudWatch Logs** for container logs can use KMS-backed log groups if log lines might contain sensitive metadata. Operational rule of thumb: enable encryption when creating each data store (harder to retrofit), use **customer-managed KMS keys** where compliance requires key rotation and ownership, and restrict `kms:Decrypt` to the roles that need it.

### Infrastructure as Code (Terraform)

**Terraform** is a practical way to turn the layout above into **repeatable, reviewable infrastructure**: declare the VPC, subnets, security groups, Aurora cluster, ElastiCache replication group, ECS cluster and services, load balancer, **S3 buckets** (transaction archive with encryption and lifecycle rules), IAM roles, and KMS keys as code, then apply changes through `terraform plan` / `terraform apply`. Use **remote state** (for example an **S3** bucket with **DynamoDB** state locking) so teams share one source of truth and CI pipelines can run plans safely. Split large environments into **modules** (network, data stores, compute) so staging and production differ mainly by variables, not copy-pasted resources. Keep **secrets out of `.tf` files**—reference Secrets Manager or SSM data sources, or inject values at apply time from your CI secret store. This repository does not ship Terraform modules; treat them as a separate IaC project that provisions AWS and outputs connection details your container task definition maps to [`.env.example`](.env.example)-style variables.

This stack is one reasonable AWS mapping; equivalents such as EKS, RDS for MySQL instead of Aurora, or a standalone Redis-compatible service follow the same principles: **MySQL owns money, Redis coordinates cross-instance behavior, the API scales horizontally, and S3 (with jobs you add) can hold cold transaction history after a retention window such as 90 days.**

