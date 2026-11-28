package order

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Zaacodez/order-service/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository interface {
	Create(ctx context.Context, input CreateInput) (Order, error)
	GetByID(ctx context.Context, id int64) (Order, error)
	List(ctx context.Context, filter ListFilter) ([]Order, error)
	Cancel(ctx context.Context, id int64) (Order, error)
}

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

type lockedProduct struct {
	id    int64
	name  string
	price int64
	stock int
}

// Create reserves stock and inserts the order + items atomically in one transaction.
// Expects input.Items to be deduplicated and sorted by ProductID ascending to prevent deadlocks.
func (r *PostgresRepository) Create(ctx context.Context, input CreateInput) (Order, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Order{}, fmt.Errorf("begin create order tx: %w", err)
	}
	defer tx.Rollback(ctx)

	var userExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)`, input.UserID).Scan(&userExists); err != nil {
		return Order{}, fmt.Errorf("check user exists: %w", err)
	}
	if !userExists {
		return Order{}, fmt.Errorf("user %d: %w", input.UserID, domain.ErrNotFound)
	}

	productIDs := make([]int64, len(input.Items))
	for i, item := range input.Items {
		productIDs[i] = item.ProductID
	}

	// Lock all target product rows in ascending ID order to prevent deadlocks across concurrent multi-item orders.
	rows, err := tx.Query(ctx, `
		SELECT id, name, price, stock
		FROM products
		WHERE id = ANY($1)
		ORDER BY id ASC
		FOR UPDATE
	`, productIDs)
	if err != nil {
		return Order{}, fmt.Errorf("lock products: %w", err)
	}

	locked := make(map[int64]lockedProduct, len(productIDs))
	for rows.Next() {
		var p lockedProduct
		if err := rows.Scan(&p.id, &p.name, &p.price, &p.stock); err != nil {
			rows.Close()
			return Order{}, fmt.Errorf("scan locked product: %w", err)
		}
		locked[p.id] = p
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Order{}, fmt.Errorf("iterate locked products: %w", err)
	}

	var totalPrice int64
	for _, item := range input.Items {
		p, ok := locked[item.ProductID]
		if !ok {
			return Order{}, fmt.Errorf("product %d: %w", item.ProductID, domain.ErrNotFound)
		}
		if p.stock < item.Quantity {
			return Order{}, fmt.Errorf("product %d (%s) has %d in stock, requested %d: %w",
				p.id, p.name, p.stock, item.Quantity, domain.ErrInsufficientStock)
		}
		totalPrice += p.price * int64(item.Quantity)
	}

	for _, item := range input.Items {
		tag, err := tx.Exec(ctx, `
			UPDATE products
			SET stock = stock - $1, updated_at = NOW()
			WHERE id = $2 AND stock >= $1
		`, item.Quantity, item.ProductID)
		if err != nil {
			return Order{}, fmt.Errorf("reserve stock for product %d: %w", item.ProductID, err)
		}
		if tag.RowsAffected() != 1 {
			return Order{}, fmt.Errorf("product %d: %w", item.ProductID, domain.ErrInsufficientStock)
		}
	}

	o := Order{
		UserID:     input.UserID,
		Status:     StatusCreated,
		TotalPrice: totalPrice,
		Items:      make([]OrderItem, 0, len(input.Items)),
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO orders (user_id, status, total_price)
		VALUES ($1, $2, $3)
		RETURNING id, created_at
	`, o.UserID, o.Status, o.TotalPrice).Scan(&o.ID, &o.CreatedAt); err != nil {
		return Order{}, fmt.Errorf("insert order: %w", err)
	}

	for _, item := range input.Items {
		p := locked[item.ProductID]
		oi := OrderItem{
			ProductID:   p.id,
			ProductName: p.name,
			Quantity:    item.Quantity,
			UnitPrice:   p.price,
			Subtotal:    p.price * int64(item.Quantity),
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO order_items (order_id, product_id, quantity, unit_price)
			VALUES ($1, $2, $3, $4)
			RETURNING id
		`, o.ID, oi.ProductID, oi.Quantity, oi.UnitPrice).Scan(&oi.ID); err != nil {
			return Order{}, fmt.Errorf("insert order item for product %d: %w", oi.ProductID, err)
		}
		o.Items = append(o.Items, oi)
	}

	if err := tx.Commit(ctx); err != nil {
		return Order{}, fmt.Errorf("commit create order tx: %w", err)
	}
	return o, nil
}

func (r *PostgresRepository) GetByID(ctx context.Context, id int64) (Order, error) {
	var o Order
	err := r.pool.QueryRow(ctx, `
		SELECT id, user_id, status, total_price, created_at, cancelled_at
		FROM orders
		WHERE id = $1
	`, id).Scan(&o.ID, &o.UserID, &o.Status, &o.TotalPrice, &o.CreatedAt, &o.CancelledAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, fmt.Errorf("order %d: %w", id, domain.ErrNotFound)
		}
		return Order{}, fmt.Errorf("get order: %w", err)
	}

	itemsByOrder, err := r.fetchItemsByOrderIDs(ctx, []int64{o.ID})
	if err != nil {
		return Order{}, err
	}
	o.Items = itemsByOrder[o.ID]
	if o.Items == nil {
		o.Items = make([]OrderItem, 0)
	}
	return o, nil
}

func (r *PostgresRepository) List(ctx context.Context, filter ListFilter) ([]Order, error) {
	var where []string
	var args []any

	if filter.UserID != nil {
		args = append(args, *filter.UserID)
		where = append(where, fmt.Sprintf("user_id = $%d", len(args)))
	}
	if filter.Status != nil {
		args = append(args, *filter.Status)
		where = append(where, fmt.Sprintf("status = $%d", len(args)))
	}

	query := `SELECT id, user_id, status, total_price, created_at, cancelled_at FROM orders`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY id DESC"

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list orders: %w", err)
	}
	defer rows.Close()

	orders := make([]Order, 0)
	orderIDs := make([]int64, 0)
	for rows.Next() {
		var o Order
		if err := rows.Scan(&o.ID, &o.UserID, &o.Status, &o.TotalPrice, &o.CreatedAt, &o.CancelledAt); err != nil {
			return nil, fmt.Errorf("scan order: %w", err)
		}
		orders = append(orders, o)
		orderIDs = append(orderIDs, o.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate orders: %w", err)
	}

	if len(orderIDs) == 0 {
		return orders, nil
	}

	// Batch-load order items in one query to avoid N+1 round trips.
	itemsByOrder, err := r.fetchItemsByOrderIDs(ctx, orderIDs)
	if err != nil {
		return nil, err
	}
	for i := range orders {
		items := itemsByOrder[orders[i].ID]
		if items == nil {
			items = make([]OrderItem, 0)
		}
		orders[i].Items = items
	}
	return orders, nil
}

// Cancel transitions a CREATED order to CANCELLED and restores reserved stock exactly once.
func (r *PostgresRepository) Cancel(ctx context.Context, id int64) (Order, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Order{}, fmt.Errorf("begin cancel order tx: %w", err)
	}
	defer tx.Rollback(ctx)

	var o Order
	// Lock the order row so concurrent cancellations serialize and only the first can refund stock.
	err = tx.QueryRow(ctx, `
		SELECT id, user_id, status, total_price, created_at, cancelled_at
		FROM orders
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&o.ID, &o.UserID, &o.Status, &o.TotalPrice, &o.CreatedAt, &o.CancelledAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, fmt.Errorf("order %d: %w", id, domain.ErrNotFound)
		}
		return Order{}, fmt.Errorf("lock order for cancel: %w", err)
	}

	if o.Status == StatusCancelled {
		return Order{}, fmt.Errorf("order %d: %w", id, domain.ErrOrderAlreadyCancelled)
	}

	err = tx.QueryRow(ctx, `
		UPDATE orders
		SET status = $1, cancelled_at = NOW()
		WHERE id = $2 AND status = $3
		RETURNING cancelled_at
	`, StatusCancelled, id, StatusCreated).Scan(&o.CancelledAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, fmt.Errorf("order %d: %w", id, domain.ErrOrderAlreadyCancelled)
		}
		return Order{}, fmt.Errorf("mark order cancelled: %w", err)
	}
	o.Status = StatusCancelled

	rows, err := tx.Query(ctx, `
		SELECT oi.id, oi.product_id, p.name, oi.quantity, oi.unit_price
		FROM order_items oi
		JOIN products p ON p.id = oi.product_id
		WHERE oi.order_id = $1
		ORDER BY oi.product_id ASC
	`, id)
	if err != nil {
		return Order{}, fmt.Errorf("fetch order items for cancel: %w", err)
	}

	items := make([]OrderItem, 0)
	productIDs := make([]int64, 0)
	for rows.Next() {
		var item OrderItem
		if err := rows.Scan(&item.ID, &item.ProductID, &item.ProductName, &item.Quantity, &item.UnitPrice); err != nil {
			rows.Close()
			return Order{}, fmt.Errorf("scan order item for cancel: %w", err)
		}
		item.Subtotal = item.UnitPrice * int64(item.Quantity)
		items = append(items, item)
		productIDs = append(productIDs, item.ProductID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Order{}, fmt.Errorf("iterate order items for cancel: %w", err)
	}

	if len(productIDs) > 0 {
		// Lock product rows in ascending ID order (same order as Create) to avoid deadlocks.
		lockRows, err := tx.Query(ctx, `SELECT id FROM products WHERE id = ANY($1) ORDER BY id ASC FOR UPDATE`, productIDs)
		if err != nil {
			return Order{}, fmt.Errorf("lock products for cancel: %w", err)
		}
		for lockRows.Next() {
		}
		lockRows.Close()
		if err := lockRows.Err(); err != nil {
			return Order{}, fmt.Errorf("iterate locked products for cancel: %w", err)
		}

		for _, item := range items {
			if _, err := tx.Exec(ctx, `
				UPDATE products
				SET stock = stock + $1, updated_at = NOW()
				WHERE id = $2
			`, item.Quantity, item.ProductID); err != nil {
				return Order{}, fmt.Errorf("restore stock for product %d: %w", item.ProductID, err)
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Order{}, fmt.Errorf("commit cancel order tx: %w", err)
	}
	o.Items = items
	return o, nil
}

func (r *PostgresRepository) fetchItemsByOrderIDs(ctx context.Context, orderIDs []int64) (map[int64][]OrderItem, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT oi.order_id, oi.id, oi.product_id, p.name, oi.quantity, oi.unit_price
		FROM order_items oi
		JOIN products p ON p.id = oi.product_id
		WHERE oi.order_id = ANY($1)
		ORDER BY oi.order_id ASC, oi.product_id ASC
	`, orderIDs)
	if err != nil {
		return nil, fmt.Errorf("fetch order items: %w", err)
	}
	defer rows.Close()

	result := make(map[int64][]OrderItem, len(orderIDs))
	for rows.Next() {
		var orderID int64
		var item OrderItem
		if err := rows.Scan(&orderID, &item.ID, &item.ProductID, &item.ProductName, &item.Quantity, &item.UnitPrice); err != nil {
			return nil, fmt.Errorf("scan order item: %w", err)
		}
		item.Subtotal = item.UnitPrice * int64(item.Quantity)
		result[orderID] = append(result[orderID], item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate order items: %w", err)
	}
	return result, nil
}
