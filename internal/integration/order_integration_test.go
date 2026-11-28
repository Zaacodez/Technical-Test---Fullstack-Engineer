package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Zaacodez/order-service/internal/db"
	"github.com/Zaacodez/order-service/internal/httpapi"
	"github.com/Zaacodez/order-service/internal/order"
	"github.com/Zaacodez/order-service/internal/product"
	"github.com/Zaacodez/order-service/internal/user"
	"github.com/jackc/pgx/v5/pgxpool"
)

type testEnv struct {
	pool   *pgxpool.Pool
	server *httptest.Server
	client *http.Client
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL (or DATABASE_URL) to run PostgreSQL integration tests")
	}

	ctx := context.Background()
	pool, err := db.NewPool(ctx, dsn)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		pool.Close()
		t.Fatalf("migrate test database: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE order_items, orders, products, users RESTART IDENTITY CASCADE`); err != nil {
		pool.Close()
		t.Fatalf("truncate tables: %v", err)
	}

	router := httpapi.NewRouter(httpapi.Dependencies{
		Pinger:   pool,
		Users:    user.NewHandler(user.NewService(user.NewPostgresRepository(pool))),
		Products: product.NewHandler(product.NewService(product.NewPostgresRepository(pool))),
		Orders:   order.NewHandler(order.NewService(order.NewPostgresRepository(pool))),
	})
	srv := httptest.NewServer(router)

	t.Cleanup(func() {
		srv.Close()
		pool.Close()
	})

	return &testEnv{
		pool:   pool,
		server: srv,
		client: srv.Client(),
	}
}

func (e *testEnv) doJSON(t *testing.T, method, path string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}
	req, err := http.NewRequest(method, e.server.URL+path, &buf)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("execute %s %s: %v", method, path, err)
	}
	return resp
}

func decodeResp[T any](t *testing.T, resp *http.Response) T {
	t.Helper()
	defer resp.Body.Close()
	var v T
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return v
}

func (e *testEnv) createUser(t *testing.T, name, email string) user.User {
	t.Helper()
	resp := e.doJSON(t, http.MethodPost, "/api/v1/users", user.CreateInput{Name: name, Email: email})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create user status: got %d, want 201", resp.StatusCode)
	}
	return decodeResp[user.User](t, resp)
}

func (e *testEnv) createProduct(t *testing.T, name string, price int64, stock int) product.Product {
	t.Helper()
	resp := e.doJSON(t, http.MethodPost, "/api/v1/products", product.CreateInput{
		Name:  name,
		Price: price,
		Stock: stock,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create product status: got %d, want 201", resp.StatusCode)
	}
	return decodeResp[product.Product](t, resp)
}

func (e *testEnv) getProduct(t *testing.T, id int64) product.Product {
	t.Helper()
	resp := e.doJSON(t, http.MethodGet, fmt.Sprintf("/api/v1/products/%d", id), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get product status: got %d, want 200", resp.StatusCode)
	}
	return decodeResp[product.Product](t, resp)
}

func TestOrderLifecycleAndStockRules(t *testing.T) {
	env := setupTestEnv(t)

	u := env.createUser(t, "Budi", "budi@example.com")
	pA := env.createProduct(t, "Keyboard", 500000, 10)
	pB := env.createProduct(t, "Mousepad", 100000, 2)

	// 1. Order creation reserves stock immediately (10 -> 7).
	resp := env.doJSON(t, http.MethodPost, "/api/v1/orders", order.CreateInput{
		UserID: u.ID,
		Items:  []order.CreateItemInput{{ProductID: pA.ID, Quantity: 3}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create order status: got %d, want 201", resp.StatusCode)
	}
	o1 := decodeResp[order.Order](t, resp)
	if o1.TotalPrice != 1500000 || o1.Status != order.StatusCreated {
		t.Fatalf("unexpected order: %+v", o1)
	}
	if got := env.getProduct(t, pA.ID).Stock; got != 7 {
		t.Fatalf("stock after order: got %d, want 7", got)
	}

	// 2. Price update later must not alter historical order unit_price snapshot.
	newPrice := int64(650000)
	updResp := env.doJSON(t, http.MethodPut, fmt.Sprintf("/api/v1/products/%d", pA.ID), product.UpdateInput{Price: &newPrice})
	updResp.Body.Close()
	if updResp.StatusCode != http.StatusOK {
		t.Fatalf("update product price status: got %d, want 200", updResp.StatusCode)
	}
	detailResp := env.doJSON(t, http.MethodGet, fmt.Sprintf("/api/v1/orders/%d", o1.ID), nil)
	detail := decodeResp[order.Order](t, detailResp)
	if detail.Items[0].UnitPrice != 500000 {
		t.Fatalf("expected preserved snapshot unit_price=500000, got %d", detail.Items[0].UnitPrice)
	}

	// 3. Multi-item order with insufficient stock on second product must roll back all stock changes.
	failResp := env.doJSON(t, http.MethodPost, "/api/v1/orders", order.CreateInput{
		UserID: u.ID,
		Items: []order.CreateItemInput{
			{ProductID: pA.ID, Quantity: 2},
			{ProductID: pB.ID, Quantity: 5},
		},
	})
	failResp.Body.Close()
	if failResp.StatusCode != http.StatusConflict {
		t.Fatalf("insufficient stock status: got %d, want 409", failResp.StatusCode)
	}
	if got := env.getProduct(t, pA.ID).Stock; got != 7 {
		t.Fatalf("product A stock must remain 7 after rollback, got %d", got)
	}
	if got := env.getProduct(t, pB.ID).Stock; got != 2 {
		t.Fatalf("product B stock must remain 2 after rollback, got %d", got)
	}

	// 4. Cancel returns reserved stock (7 -> 10).
	cancelResp := env.doJSON(t, http.MethodPost, fmt.Sprintf("/api/v1/orders/%d/cancel", o1.ID), nil)
	if cancelResp.StatusCode != http.StatusOK {
		t.Fatalf("cancel order status: got %d, want 200", cancelResp.StatusCode)
	}
	cancelled := decodeResp[order.Order](t, cancelResp)
	if cancelled.Status != order.StatusCancelled || cancelled.CancelledAt == nil {
		t.Fatalf("expected CANCELLED order with timestamp, got %+v", cancelled)
	}
	if got := env.getProduct(t, pA.ID).Stock; got != 10 {
		t.Fatalf("stock after cancel: got %d, want 10", got)
	}

	// 5. Repeating cancel must fail with 409 and never return stock twice.
	cancelAgain := env.doJSON(t, http.MethodPost, fmt.Sprintf("/api/v1/orders/%d/cancel", o1.ID), nil)
	cancelAgain.Body.Close()
	if cancelAgain.StatusCode != http.StatusConflict {
		t.Fatalf("second cancel status: got %d, want 409", cancelAgain.StatusCode)
	}
	if got := env.getProduct(t, pA.ID).Stock; got != 10 {
		t.Fatalf("stock after second cancel must remain 10, got %d", got)
	}
}

func TestConcurrentOrderCreationPreventsOverselling(t *testing.T) {
	env := setupTestEnv(t)

	u := env.createUser(t, "Racer", "racer@example.com")
	p := env.createProduct(t, "Limited Edition GPU", 10000000, 5)

	const workers = 20
	start := make(chan struct{})
	var wg sync.WaitGroup
	var succeeded, conflicts, unexpected atomic.Int32

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			resp := env.doJSON(t, http.MethodPost, "/api/v1/orders", order.CreateInput{
				UserID: u.ID,
				Items:  []order.CreateItemInput{{ProductID: p.ID, Quantity: 1}},
			})
			resp.Body.Close()
			switch resp.StatusCode {
			case http.StatusCreated:
				succeeded.Add(1)
			case http.StatusConflict:
				conflicts.Add(1)
			default:
				unexpected.Add(1)
			}
		}()
	}

	close(start)
	wg.Wait()

	if unexpected.Load() != 0 {
		t.Fatalf("unexpected HTTP statuses: %d", unexpected.Load())
	}
	if succeeded.Load() != 5 || conflicts.Load() != 15 {
		t.Fatalf("got %d succeeded and %d conflicts, want 5 and 15", succeeded.Load(), conflicts.Load())
	}
	if stock := env.getProduct(t, p.ID).Stock; stock != 0 {
		t.Fatalf("final stock: got %d, want 0", stock)
	}
}

func TestConcurrentMultiItemOrdersNoDeadlock(t *testing.T) {
	env := setupTestEnv(t)

	u := env.createUser(t, "Multi", "multi@example.com")
	p1 := env.createProduct(t, "Item A", 10000, 20)
	p2 := env.createProduct(t, "Item B", 20000, 20)

	const workers = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	var succeeded, failed atomic.Int32

	for i := range workers {
		wg.Add(1)
		reverse := i%2 == 1
		go func() {
			defer wg.Done()
			items := []order.CreateItemInput{
				{ProductID: p1.ID, Quantity: 1},
				{ProductID: p2.ID, Quantity: 1},
			}
			if reverse {
				items[0], items[1] = items[1], items[0]
			}
			<-start
			resp := env.doJSON(t, http.MethodPost, "/api/v1/orders", order.CreateInput{
				UserID: u.ID,
				Items:  items,
			})
			resp.Body.Close()
			if resp.StatusCode == http.StatusCreated {
				succeeded.Add(1)
			} else {
				failed.Add(1)
			}
		}()
	}

	close(start)
	wg.Wait()

	if failed.Load() != 0 || succeeded.Load() != workers {
		t.Fatalf("got %d succeeded and %d failed, want %d and 0", succeeded.Load(), failed.Load(), workers)
	}
	if s1, s2 := env.getProduct(t, p1.ID).Stock, env.getProduct(t, p2.ID).Stock; s1 != 4 || s2 != 4 {
		t.Fatalf("final stocks: got (%d, %d), want (4, 4)", s1, s2)
	}
}

func TestConcurrentCancelReturnsStockExactlyOnce(t *testing.T) {
	env := setupTestEnv(t)

	u := env.createUser(t, "Canceller", "cancel@example.com")
	p := env.createProduct(t, "Headset", 300000, 10)

	createResp := env.doJSON(t, http.MethodPost, "/api/v1/orders", order.CreateInput{
		UserID: u.ID,
		Items:  []order.CreateItemInput{{ProductID: p.ID, Quantity: 4}},
	})
	o := decodeResp[order.Order](t, createResp)
	if stock := env.getProduct(t, p.ID).Stock; stock != 6 {
		t.Fatalf("stock after create: got %d, want 6", stock)
	}

	const workers = 10
	start := make(chan struct{})
	var wg sync.WaitGroup
	var succeeded, conflicts, unexpected atomic.Int32

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			resp := env.doJSON(t, http.MethodPost, fmt.Sprintf("/api/v1/orders/%d/cancel", o.ID), nil)
			resp.Body.Close()
			switch resp.StatusCode {
			case http.StatusOK:
				succeeded.Add(1)
			case http.StatusConflict:
				conflicts.Add(1)
			default:
				unexpected.Add(1)
			}
		}()
	}

	close(start)
	wg.Wait()

	if unexpected.Load() != 0 {
		t.Fatalf("unexpected HTTP statuses: %d", unexpected.Load())
	}
	if succeeded.Load() != 1 || conflicts.Load() != workers-1 {
		t.Fatalf("got %d succeeded and %d conflicts, want 1 and %d", succeeded.Load(), conflicts.Load(), workers-1)
	}
	if stock := env.getProduct(t, p.ID).Stock; stock != 10 {
		t.Fatalf("stock after concurrent cancel: got %d, want 10", stock)
	}
}
