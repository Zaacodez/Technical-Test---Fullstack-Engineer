# Simple Order Service (Go + PostgreSQL)

A simple REST API for managing **Users**, **Products**, and **Orders** with transactional stock management that is safe under concurrent requests.

## Tech Stack

- **Language:** Go
- **HTTP Router:** `github.com/go-chi/chi/v5` (lightweight, idiomatic, 100% `net/http` compatible)
- **Database:** PostgreSQL 16
- **DB Driver:** `github.com/jackc/pgx/v5` (`pgxpool` + explicit SQL for clear transaction and row-lock control)
- **Migrations:** Embedded SQL (`//go:embed migrations/*.sql`), automatically applied on startup
- **Containerization:** Docker & Docker Compose

## Architecture & Design

The codebase is organized by domain (`user`, `product`, `order`) with a clean 3-layer separation:

- **Handler (`handler.go`):** HTTP decoding, URL/query parameter validation, and mapping domain errors to HTTP status codes (`400`, `404`, `409`, `500`).
- **Service (`service.go`):** Business rules and input normalization (email normalization, non-negative price/stock checks, merging duplicate order items, and sorting `product_id`).
- **Repository (`repository.go`):** Explicit PostgreSQL queries and ACID transactions (`Begin`, `Commit`, `Rollback`).

### Database Schema

1. **`users`**: `id`, `name`, `email` (`UNIQUE`), `created_at`.
2. **`products`**: `id`, `name`, `description`, `price` (`BIGINT` minor currency units), `stock` (`INT`, `CHECK (stock >= 0)`), `created_at`, `updated_at`.
3. **`orders`**: `id`, `user_id` (FK to `users`), `status` (`CREATED` | `CANCELLED`), `total_price` (`BIGINT`), `created_at`, `cancelled_at`.
4. **`order_items`**: `id`, `order_id`, `product_id`, `quantity`, `unit_price` (`BIGINT` snapshot of product price at purchase time), `UNIQUE (order_id, product_id)`.

### Transaction & Concurrency Strategy

- **Preventing Overselling (`Create Order`):**
  Stock validation, stock reservation, order creation, and order item inserts execute inside a **single transaction**. Product rows are locked using `SELECT ... FOR UPDATE`, updated conditionally (`WHERE id = $2 AND stock >= $1`), and guarded by a database `CHECK (stock >= 0)` constraint. If any item has insufficient stock, the entire transaction rolls back atomically.
- **Preventing Deadlocks (Multi-Item Orders):**
  Before opening a transaction, duplicate `product_id` items are merged and sorted **ascending**. Both `Create` and `Cancel` acquire product row locks in ascending `id` order (`ORDER BY id ASC FOR UPDATE`), preventing circular lock waits across concurrent multi-item transactions.
- **Idempotent Cancellation (No Double Stock Return):**
  `Cancel` locks the order row (`SELECT ... FOR UPDATE`), flips status atomically (`WHERE id = $2 AND status = 'CREATED'`), and restores stock within the same transaction. Sequential or concurrent duplicate cancel requests receive `409 Conflict` and never restore stock twice.
- **N+1 Query Avoidance:**
  `GET /api/v1/orders` batch-loads all `order_items` in a single `WHERE order_id = ANY($1)` query.

## Running the Service

### 1. Using Docker Compose (Recommended)

```bash
docker compose up --build
```

The API listens on `http://localhost:8080` and runs SQL migrations automatically on startup.

### 2. Running Locally

1. Start PostgreSQL:
   ```bash
   docker compose up -d postgres
   ```
2. (Optional) Copy environment config:
   ```bash
   cp .env.example .env
   ```
3. Run the API server:
   ```bash
   go run ./cmd/api
   ```

## API Endpoints

Base URL: `http://localhost:8080`

| Resource | Method | Path | Description |
| :--- | :--- | :--- | :--- |
| Health | `GET` | `/health` | Service and database health check |
| User | `POST` | `/api/v1/users` | Create a user |
| User | `GET` | `/api/v1/users` | List all users |
| User | `GET` | `/api/v1/users/{id}` | Get user by ID |
| Product | `POST` | `/api/v1/products` | Create a product |
| Product | `GET` | `/api/v1/products` | List all products |
| Product | `GET` | `/api/v1/products/{id}` | Get product by ID |
| Product | `PUT` / `PATCH` | `/api/v1/products/{id}` | Update a product (supports partial updates) |
| Order | `POST` | `/api/v1/orders` | Create an order and reserve stock |
| Order | `GET` | `/api/v1/orders` | List orders (optional `?user_id=` and `?status=` filters) |
| Order | `GET` | `/api/v1/orders/{id}` | Get order detail with items |
| Order | `POST` | `/api/v1/orders/{id}/cancel` | Cancel an order and restore stock |

## Automated Testing

- **Unit tests (no database required):**
  ```bash
  go test ./...
  ```
- **Unit + PostgreSQL integration & concurrency tests:**
  ```bash
  # Linux / macOS
  TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/orderservice?sslmode=disable" go test -v -count=1 ./...
  ```
  ```powershell
  # PowerShell
  $env:TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/orderservice?sslmode=disable"
  go test -v -count=1 ./...
  ```

Integration tests cover full order/stock lifecycle, atomic multi-item rollback, 20-goroutine concurrent oversell prevention, 16-goroutine opposite-order deadlock prevention, and 10-goroutine concurrent cancel idempotency.

## API Documentation (Postman)

Import [postman_collection.json](./postman_collection.json) into Postman to test all endpoints and stock-management scenarios.
