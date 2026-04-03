# digital-wallet-prototype-go

This project is a **Digital Wallet backend service** for a sample e‑commerce platform. It is designed to safely handle wallet balances, deposits, withdrawals, and transaction history, even when many requests happen at the same time.

The service is built with **Golang, MySQL, and Redis**.  
- **Golang** is used to build a fast, simple, and stateless API service.  
- **MySQL (InnoDB)** stores all wallet balances and transactions and guarantees data consistency using database transactions.  
- **Redis** is used for temporary and shared data such as idempotency keys, rate limits, and OTP validation.

The overall design focuses on **correct money handling**, safe retries, and the ability to scale by running multiple service instances.

---
## Architecture diagram (UML, C4, or simple flowchart – PNG/SVG/PDF)

- [`Architecture.puml`](Architecture.puml)


## High-level design decisions and trade-offs 
## Setup & run instructions (including Docker) 
## API documentation (Swagger UI link or OpenAPI JSON file) 
## Environment variables reference 
## How to run tests and seed sample data

### Quick docs

- Database: `README-db.md`
- API server: `README-api.md`
