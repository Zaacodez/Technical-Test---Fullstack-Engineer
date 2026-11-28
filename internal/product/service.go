package product

import (
	"context"
	"strings"

	"github.com/Zaacodez/order-service/internal/domain"
)

type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Create(ctx context.Context, input CreateInput) (Product, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)

	if input.Name == "" {
		return Product{}, domain.NewValidationError("name is required")
	}
	if input.Price < 0 {
		return Product{}, domain.NewValidationError("price must be non-negative")
	}
	if input.Stock < 0 {
		return Product{}, domain.NewValidationError("stock must be non-negative")
	}

	return s.repo.Create(ctx, input)
}

func (s *Service) GetByID(ctx context.Context, id int64) (Product, error) {
	if id <= 0 {
		return Product{}, domain.NewValidationError("product id must be positive")
	}
	return s.repo.GetByID(ctx, id)
}

func (s *Service) Update(ctx context.Context, id int64, input UpdateInput) (Product, error) {
	if id <= 0 {
		return Product{}, domain.NewValidationError("product id must be positive")
	}
	if input.Name == nil && input.Description == nil && input.Price == nil && input.Stock == nil {
		return Product{}, domain.NewValidationError("at least one field must be provided")
	}
	if input.Name != nil {
		trimmed := strings.TrimSpace(*input.Name)
		if trimmed == "" {
			return Product{}, domain.NewValidationError("name cannot be empty")
		}
		input.Name = &trimmed
	}
	if input.Description != nil {
		trimmed := strings.TrimSpace(*input.Description)
		input.Description = &trimmed
	}
	if input.Price != nil && *input.Price < 0 {
		return Product{}, domain.NewValidationError("price must be non-negative")
	}
	if input.Stock != nil && *input.Stock < 0 {
		return Product{}, domain.NewValidationError("stock must be non-negative")
	}

	return s.repo.Update(ctx, id, input)
}

func (s *Service) List(ctx context.Context) ([]Product, error) {
	return s.repo.List(ctx)
}
