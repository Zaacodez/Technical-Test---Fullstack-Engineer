package product

import (
	"context"
	"errors"
	"testing"

	"github.com/Zaacodez/order-service/internal/domain"
)

type stubRepo struct {
	lastCreate CreateInput
	lastUpdate UpdateInput
}

func (s *stubRepo) Create(_ context.Context, input CreateInput) (Product, error) {
	s.lastCreate = input
	return Product{ID: 1, Name: input.Name, Description: input.Description, Price: input.Price, Stock: input.Stock}, nil
}

func (s *stubRepo) GetByID(_ context.Context, id int64) (Product, error) {
	return Product{ID: id, Name: "Item", Price: 1000, Stock: 5}, nil
}

func (s *stubRepo) Update(_ context.Context, id int64, input UpdateInput) (Product, error) {
	s.lastUpdate = input
	return Product{ID: id}, nil
}

func (s *stubRepo) List(_ context.Context) ([]Product, error) {
	return []Product{}, nil
}

func ptr[T any](v T) *T { return &v }

func TestServiceCreateValidation(t *testing.T) {
	repo := &stubRepo{}
	svc := NewService(repo)

	if _, err := svc.Create(context.Background(), CreateInput{Name: " ", Price: 100, Stock: 1}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for blank name, got %v", err)
	}
	if _, err := svc.Create(context.Background(), CreateInput{Name: "Pen", Price: -1, Stock: 1}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for negative price, got %v", err)
	}
	if _, err := svc.Create(context.Background(), CreateInput{Name: "Pen", Price: 100, Stock: -1}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for negative stock, got %v", err)
	}

	got, err := svc.Create(context.Background(), CreateInput{Name: "  Free Sample ", Price: 0, Stock: 0})
	if err != nil {
		t.Fatalf("expected zero price/stock to succeed, got %v", err)
	}
	if got.Name != "Free Sample" {
		t.Fatalf("expected trimmed name, got %q", got.Name)
	}
}

func TestServiceUpdateValidation(t *testing.T) {
	repo := &stubRepo{}
	svc := NewService(repo)

	cases := []struct {
		name  string
		id    int64
		input UpdateInput
	}{
		{name: "invalid id", id: 0, input: UpdateInput{Stock: ptr(5)}},
		{name: "empty payload", id: 1, input: UpdateInput{}},
		{name: "blank name", id: 1, input: UpdateInput{Name: ptr("   ")}},
		{name: "negative price", id: 1, input: UpdateInput{Price: ptr(int64(-10))}},
		{name: "negative stock", id: 1, input: UpdateInput{Stock: ptr(-1)}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Update(context.Background(), tc.id, tc.input); !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}

	if _, err := svc.Update(context.Background(), 1, UpdateInput{Stock: ptr(0)}); err != nil {
		t.Fatalf("expected explicit stock=0 update to succeed, got %v", err)
	}
	if repo.lastUpdate.Stock == nil || *repo.lastUpdate.Stock != 0 {
		t.Fatalf("expected stock pointer with value 0, got %v", repo.lastUpdate.Stock)
	}
}
