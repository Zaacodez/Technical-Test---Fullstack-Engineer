package order

import "time"

const (
	StatusCreated   = "CREATED"
	StatusCancelled = "CANCELLED"
)

type OrderItem struct {
	ID          int64  `json:"id"`
	ProductID   int64  `json:"product_id"`
	ProductName string `json:"product_name,omitempty"`
	Quantity    int    `json:"quantity"`
	UnitPrice   int64  `json:"unit_price"`
	Subtotal    int64  `json:"subtotal"`
}

type Order struct {
	ID          int64       `json:"id"`
	UserID      int64       `json:"user_id"`
	Status      string      `json:"status"`
	TotalPrice  int64       `json:"total_price"`
	Items       []OrderItem `json:"items"`
	CreatedAt   time.Time   `json:"created_at"`
	CancelledAt *time.Time  `json:"cancelled_at,omitempty"`
}

type CreateItemInput struct {
	ProductID int64 `json:"product_id"`
	Quantity  int   `json:"quantity"`
}

type CreateInput struct {
	UserID int64             `json:"user_id"`
	Items  []CreateItemInput `json:"items"`
}

type ListFilter struct {
	UserID *int64
	Status *string
}
