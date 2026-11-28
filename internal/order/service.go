package order

import (
	"context"
	"math"
	"sort"
	"strings"

	"github.com/Zaacodez/order-service/internal/domain"
)

type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Create(ctx context.Context, input CreateInput) (Order, error) {
	if input.UserID <= 0 {
		return Order{}, domain.NewValidationError("user_id must be a positive integer")
	}
	if len(input.Items) == 0 {
		return Order{}, domain.NewValidationError("order must contain at least one item")
	}

	// Merge duplicate product_ids and sort ascending for deterministic lock order.
	merged := make(map[int64]int, len(input.Items))
	for _, item := range input.Items {
		if item.ProductID <= 0 {
			return Order{}, domain.NewValidationError("each item product_id must be a positive integer")
		}
		if item.Quantity <= 0 {
			return Order{}, domain.NewValidationError("each item quantity must be greater than zero")
		}
		if merged[item.ProductID] > math.MaxInt-item.Quantity {
			return Order{}, domain.NewValidationError("item quantity overflow")
		}
		merged[item.ProductID] += item.Quantity
	}

	normalized := make([]CreateItemInput, 0, len(merged))
	for productID, qty := range merged {
		normalized = append(normalized, CreateItemInput{
			ProductID: productID,
			Quantity:  qty,
		})
	}
	sort.Slice(normalized, func(i, j int) bool {
		return normalized[i].ProductID < normalized[j].ProductID
	})

	return s.repo.Create(ctx, CreateInput{
		UserID: input.UserID,
		Items:  normalized,
	})
}

func (s *Service) GetByID(ctx context.Context, id int64) (Order, error) {
	if id <= 0 {
		return Order{}, domain.NewValidationError("order id must be positive")
	}
	return s.repo.GetByID(ctx, id)
}

func (s *Service) List(ctx context.Context, filter ListFilter) ([]Order, error) {
	if filter.UserID != nil && *filter.UserID <= 0 {
		return nil, domain.NewValidationError("user_id filter must be positive")
	}
	if filter.Status != nil {
		status := strings.ToUpper(strings.TrimSpace(*filter.Status))
		if status != StatusCreated && status != StatusCancelled {
			return nil, domain.NewValidationError("status filter must be CREATED or CANCELLED")
		}
		filter.Status = &status
	}
	return s.repo.List(ctx, filter)
}

func (s *Service) Cancel(ctx context.Context, id int64) (Order, error) {
	if id <= 0 {
		return Order{}, domain.NewValidationError("order id must be positive")
	}
	return s.repo.Cancel(ctx, id)
}
