# Database schema (with ER diagram)

- [ER-diagram.puml](ER-diagram.puml)

# Concurrency and idempotency strategy

This wallet service is designed with one main principle:

- **Money must always be correct, even when requests are concurrent or retried.**

To achieve this, we clearly separate who owns financial truth and who helps with coordination.

- **MySQL** is the **single source of truth** for all money and transactions
- **Redis** is used to help with **retries, limits, and temporary state**
- The service itself is stateless and can scale horizontally

---

## Concurrency Control

### Source of Truth

- MySQL (InnoDB) is the single source of truth for all monetary state:
  - Wallet balances
  - Transaction records
  - Final transaction outcomes
- Redis is never used to store or derive wallet balances.

---

### Transactional Model

All operations that change a wallet’s balance (deposit / withdraw):

1. Run inside an explicit database transaction
2. Lock the wallet row before changing the balance

- Key characteristics:
  - Explicit BEGIN / COMMIT / ROLLBACK
  - autocommit disabled for money‑moving paths
  - Wallet rows are locked before balance mutation using pessimistic locking
- This guarantees:
  - No lost updates
  - No negative balances
  - Serialized balance changes per wallet
  - Deterministic ordering of concurrent operations

---

### Horizontal Scaling Considerations

The service is stateless and horizontally scalable.

- Concurrency safety is ensured by:
  - Database row‑level locks (cross‑instance safe)
  - Redis‑backed coordination for idempotency and limits

Scaling out adds throughput without compromising correctness.

---

## Idempotency Strategy

All write operations (deposit, withdraw, wallet creation) require an Idempotency‑Key supplied by the client.

- The system guarantees:
  - Duplicate requests with the same idempotency key will not duplicate side effects
  - Safe retries under network failures
  - Exactly‑once semantics from the client’s perspective

---

### Redis‑Backed Idempotency Keys

Redis is used for cross‑instance idempotency coordination.

- Key design:
  - idempotency:{wallet_id}:{idempotency_key}
- Stored value includes:
  - Request hash (payload fingerprint)
  - Final response (status + body)
  - Timestamp
- TTL:
  - Configurable (24 hours)

---

### Idempotent Write Flow

1. Client sends request with Idempotency-Key
2. Service checks Redis:
  ✅ Key exists → return cached response
    ❌ Key missing → continue
3. Begin MySQL transaction
4. Lock wallet row (SELECT … FOR UPDATE)
5. Execute business logic
6. Commit transaction
7. Store response in Redis under idempotency key
8. Return response to client

- This ordering guarantees:
  - No duplicate deposits or withdrawals
  - No partial side effects
  - Safe retries even across service restarts

---

### Conflict Detection

- If the same idempotency key is reused with a different request payload, the request is rejected with:
  - 409 Conflict
- This prevents ambiguous or malicious reuse.

---

### In case Redis is down

- The system may become slower or stricter
- Database transactions still protect wallet balances
- Money remains correct

Redis improves performance and coordination, but the system stays safe without it.

---

# Error handling & retry strategy

This wallet service is designed to fail safely while **never compromising financial correctness**.

The core principles are:

- **Money is never partially moved**
- **Retries must always be safe**
- **Errors are explicit and predictable**
- **External failures must not corrupt internal state**

---

## Error Classification

Errors are handled differently depending on their source and whether retries are safe.

### Client Errors (4xx)

Errors caused by invalid input or business rule violations.

**Examples**

- Invalid request parameters  
- Insufficient balance  
- Exceeded daily or weekly limits
- Invalid or reused idempotency key

**Handling**

- Request is rejected immediately  
- No retries  
- No database side effects  
- Clear error message returned to the client

---

### Server Errors (5xx)

Errors caused by internal system failures.

**Examples**

- Database connectivity issues  
- Unexpected application errors  
- Internal serialization or logic failures

**Handling**

- Database transaction is rolled back  
- Error is logged with a correlation ID  
- Client may retry using the same idempotency key

---

### External Dependency Errors

Failures from mocked external services (e.g. bank deposit or payout APIs).

**Examples**

- Timeout  
- Temporary failure  
- Service unavailable

**Handling**

- Operation is treated as failed  
- Wallet balance is not updated unless the external call succeeds  
- Safe retries are supported through idempotency

---

## Transaction Safety and Rollbacks

All balance-changing operations run inside **explicit database transactions**.

If any step fails:

- The transaction is rolled back  
- Wallet balance remains unchanged  
- The transaction record is marked as `FAILED` (if created)

This guarantees:

- No partial updates  
- No half-completed money movements  
- The database always remains in a consistent state

---

## Retry Strategy

### Client-Side Retries (Recommended)

Clients are expected to retry failed requests using the **same Idempotency-Key**.

This ensures:

- Duplicate requests do not create duplicate deposits or withdrawals  
- Retries are safe after timeouts or network errors

---

### Server-Side Retries (Used Carefully)

The service may retry **only safe operations**, such as:

- External API calls  
- Redis read/write operations

Retry behavior:

- Limited retry count  
- Exponential backoff  
- No retries for business rule or validation failures

---

### Operations That Are Never Automatically Retried

- Balance updates  
- Database commits  
- Requests that have already completed successfully

Money movement happens **once or not at all**.

---

## Handling External Payment Failures

For deposit and withdrawal flows involving external services:

- External calls are executed **before finalizing balance updates**
- If the external call fails:
  - Database transaction is rolled back  
  - Transaction is marked as `FAILED`  
  - Client can retry safely using the same idempotency key

This prevents:

- Charging without crediting  
- Crediting without charging

---

## Idempotency and Error Recovery

Idempotency ensures the system can recover safely from:

- Client retries  
- Network timeouts  
- Service restarts

If a request is retried:

- The previously stored response is returned  
- No duplicate side effects occur

---

## Logging and Observability

All errors are logged with:

- Request or correlation ID  
- Wallet ID  
- Transaction ID (if available)  
- Error category (client, server, external)

Sensitive information (e.g. OTPs, tokens) is **never logged**.

This supports:

- Debugging  
- Auditing  
- Incident analysis

---

## Failure Scenarios Summary


| Scenario                  | System Behavior                         |
| ------------------------- | --------------------------------------- |
| Invalid input             | Request rejected, no side effects       |
| Insufficient balance      | Request rejected, no side effects       |
| Concurrent withdrawals    | Serialized by database locks            |
| External API timeout      | Transaction rolled back, safe retry     |
| Redis unavailable         | Reduced functionality, money still safe |
| Service crash mid-request | Database rollback, idempotent retry     |


---

# Security considerations

Security is a core requirement for this wallet service, given that it handles financial data and balance‑changing operations. The design follows a **defense‑in‑depth** approach, ensuring that failures or compromises in one layer do not lead to financial loss or data exposure.

---

## Authentication and Authorization

### Authentication

- All APIs are protected using **JWT-based authentication**
- JWTs are issued by an external identity provider
- Each request is validated for:
  - Token signature
  - Expiration time
  - Issuer and audience claims

The wallet service does **not** manage user credentials directly.

---

### Authorization

- User identity (`user_id`) is extracted from the validated JWT
- Wallet access is strictly scoped:
  - Users may only access their own wallet
- Authorization checks are enforced at the API and service layers

---

## Sensitive Operations Protection

### Withdrawals

Withdrawals are treated as high‑risk operations and require additional validation:

- An **OTP (One‑Time Password)** is required for withdrawal requests
- OTPs are:
  - Time‑limited
  - Stored temporarily in Redis
  - Restricted to a limited number of attempts

This reduces the impact of stolen or compromised access tokens.

---

## Input Validation

All incoming requests are validated to prevent malformed or malicious input:

- Required fields must be present
- Numeric values (amounts, limits) are strictly validated
- Amounts must be positive and within configured limits
- Request payloads are validated before any database interaction

Invalid requests are rejected early with clear error messages.

---

## Data Protection

### Data in Transit

- All communication is expected to occur over **HTTPS (TLS)**
- TLS terminates at load balancers or API gateways in production
- Internal service‑to‑service communication also uses encrypted channels

---

### Data at Rest

In production environments:

- Database disks are encrypted using cloud‑provider managed encryption
- Sensitive configuration values (e.g. secrets, keys) are stored securely and never hard‑coded

Wallet balances and transaction data are protected by database access controls and encryption mechanisms.

---

## Handling Secrets and Configuration

- Secrets (database credentials, Redis credentials, JWT public keys) are injected via environment variables or secret managers
- No secrets are stored in source code or version control
- `.env.example` files contain placeholders only

---

## Idempotency and Replay Protection

- All write operations require an **Idempotency-Key**
- Idempotency keys prevent:
  - Duplicate deposits or withdrawals
  - Replay attacks due to retries or timeouts
- Reuse of an idempotency key with different payloads is rejected

---

## Rate Limiting and Abuse Prevention

Rate limiting and basic fraud prevention mechanisms are applied:

- Maximum number of withdrawals within a time window
- Limits on failed OTP attempts
- Velocity checks for suspicious activity

Redis is used for distributed rate tracking, ensuring consistency across service instances.

---

## Logging and Auditability

### Logging

- Structured logs include:
  - Request ID / correlation ID
  - Wallet ID
  - Transaction ID (when applicable)
- Sensitive data (passwords, OTPs, tokens) is **never logged**

---

### Audit Trail

- All balance‑changing operations are auditable
- Transaction records include:
  - Amount
  - Type
  - Status
  - Timestamp
- This supports operational debugging and financial audits

---

## Database Security

- Database access is restricted via least‑privilege credentials
- Application users have access only to required schemas and tables
- All balance updates are protected by:
  - Database transactions
  - Row‑level locks

This ensures that unauthorized or concurrent access cannot corrupt financial state.

---

## Failure and Attack Resilience

If a component fails or is attacked:

- Database transactions prevent partial balance updates
- Idempotency prevents duplicate side effects
- Redis failure degrades functionality but does not compromise money safety

The system may temporarily reject requests, but it never guesses or invents money.

# Scalability & future extensibility plan

This wallet service is designed to scale incrementally while maintaining financial correctness. The architecture favors **simple, safe defaults today**, with **clear paths for growth** as usage increases.

---

## Scalability Strategy

### Stateless Service Design

- The service is fully **stateless**
- No session or user state is stored in memory
- All state is externalized in MySQL or Redis

This allows:

- Horizontal scaling by adding more service instances
- Zero coordination required between instances
- Safe rolling deployments

---

### Database Scalability

MySQL is the system of record for all financial data.

**Current approach**

- Single primary database
- ACID transactions with row‑level locking
- Strong consistency for balance updates

**Planned scaling strategies**

- Read replicas for transaction history and wallet reads
- Proper indexing on:
  - `wallet_id`
  - `created_at`
  - transaction type and date ranges
- Table partitioning for large transaction volumes (e.g. by date)

Balance updates remain strictly on the primary database to preserve correctness.

---

### Redis Scalability

Redis is used for coordination and short‑lived data that must be shared across instances.

- Idempotency keys
- Rate limits
- OTP tracking
- Velocity and fraud signals

Redis can be scaled independently and clustered when needed, without affecting database consistency.

---

### Load Balancing

- Requests are distributed across instances using a load balancer
- Sticky sessions are not required
- All instances are interchangeable

This supports:

- High availability
- Zero‑downtime deployments
- Easy capacity expansion

---

## Performance Optimization Opportunities

As traffic grows, the system can be optimized without architectural rewrites:

- Introduce caching for read‑only wallet metadata
- Asynchronous processing for non‑critical workflows (e.g. notifications)
- Bulk or batched background jobs for archiving old data

All optimizations preserve the rule that **money movement remains synchronous and transactional**.

---

## Future Extensibility

The service is structured to support new features with minimal refactoring.

### New Financial Features

Potential extensions include:

- Multi‑currency wallets
- Fee and commission handling
- Wallet freeze and compliance rules
- Refunds and chargeback flows

These can be implemented by extending:

- Transaction types
- Business rules
- Configuration, not core balance logic

---

### Event‑Driven Architecture

Future integration with other systems can be achieved by:

- Publishing wallet and transaction events
- Integrating message queues (e.g. Kafka or RabbitMQ)

Use cases:

- Notifications
- Reconciliation
- Fraud detection
- Analytics pipelines

The core wallet logic remains unchanged.

---

### API Evolution

- Versioned APIs allow backward‑compatible changes
- New endpoints and features can be introduced without breaking clients
- OpenAPI documentation ensures clarity for consumers

---

## Operational Scalability

### Observability

As usage increases:

- Metrics can be added for latency, throughput, and error rates
- Tracing can be enabled to diagnose performance issues
- Logs remain structured and queryable

---

### Configuration and Limits

- Business limits are configurable via environment variables
- Limits can be adjusted without redeploying code
- Feature flags can be introduced for controlled rollouts

---
