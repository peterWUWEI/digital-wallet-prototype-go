## API server (Gin)

### Run

```bash
go run ./cmd/api
```

By default it listens on `:8080`.

### Swagger / OpenAPI

Interactive docs (Swagger UI) and the machine-readable spec:

- **UI:** [http://localhost:8080/docs](http://localhost:8080/docs)
- **OpenAPI 3 YAML:** [http://localhost:8080/openapi.yaml](http://localhost:8080/openapi.yaml)

No authentication is required to view these. Each operation in the spec includes **sample requests and responses**.

### Auth (JWT)

These routes require `Authorization: Bearer <token>`:

- All of `/api/v1/*`

Public routes (no JWT): `GET /health`, `GET /docs`, `GET /openapi.yaml`, and `/mock/payment-gateway/v1/*`.

Supported verification modes:

- **JWKS (RS256)**: set `JWT_JWKS_URL` (and optionally `JWT_ISSUER`, `JWT_AUDIENCE`)
- **HS256 (dev only)**: set `JWT_HS256_SECRET`

The service expects:

- **`sub` claim**: treated as `user_id` (UUID string)
- **`email` claim**: used for withdraw OTP delivery

### API routes (v1)

- `POST /api/v1/wallet` (one wallet per user; returns 409 if a wallet already exists)
- `GET /api/v1/wallet`
- `POST /api/v1/wallet/deposit` (requires `Idempotency-Key`)
- `POST /api/v1/wallet/withdraw/otp`
- `POST /api/v1/wallet/withdraw` (requires `Idempotency-Key` + `otp_code`)
- `GET /api/v1/transactions`

### Withdraw OTP (email)

For now, OTP “email sending” is implemented as a **local/dev logger** output (so you can proceed with API flows).
If `REDIS_ENABLED=true`, OTP state is stored in Redis; otherwise it falls back to in-memory storage.

### Redis quick start (recommended for OTP)

```bash
docker compose -f docker-compose.local.yml up --build
```

Then set:

- `REDIS_ENABLED=true`
- `REDIS_ADDR=127.0.0.1:6379`

