package order

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/Zaacodez/order-service/internal/domain"
)

type stubRepo struct {
	lastCreate CreateInput
	lastFilter ListFilter
}

func (s *stubRepo) Create(_ context.Context, input CreateInput) (Order, error) {
	s.lastCreate = input
	return Order{ID: 1, UserID: input.UserID, Status: StatusCreated}, nil
}

func (s *stubRepo) GetByID(_ context.Context, id int64) (Order, error) {
	return Order{ID: id}, nil
}

func (s *stubRepo) List(_ context.Context, filter ListFilter) ([]Order, error) {
	s.lastFilter = filter
	return []Order{}, nil
}

func (s *stubRepo) Cancel(_ context.Context, id int64) (Order, error) {
	return Order{ID: id, Status: StatusCancelled}, nil
}

func TestServiceCreateMergesAndSortsItems(t *testing.T) {
	repo := &stubRepo{}
	svc := NewService(repo)

	_, err := svc.Create(context.Background(), CreateInput{
		UserID: 7,
		Items: []CreateItemInput{
			{ProductID: 3, Quantity: 2},
			{ProductID: 1, Quantity: 4},
			{ProductID: 3, Quantity: 5},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(repo.lastCreate.Items) != 2 {
		t.Fatalf("expected 2 merged items, got %d", len(repo.lastCreate.Items))
	}
	if repo.lastCreate.Items[0] != (CreateItemInput{ProductID: 1, Quantity: 4}) {
		t.Fatalf("expected first item (1, 4), got %+v", repo.lastCreate.Items[0])
	}
	if repo.lastCreate.Items[1] != (CreateItemInput{ProductID: 3, Quantity: 7}) {
		t.Fatalf("expected second item (3, 7), got %+v", repo.lastCreate.Items[1])
	}
}

func TestServiceCreateValidation(t *testing.T) {
	svc := NewService(&stubRepo{})

	cases := []struct {
		name  string
		input CreateInput
	}{
		{name: "invalid user_id", input: CreateInput{UserID: 0, Items: []CreateItemInput{{ProductID: 1, Quantity: 1}}}},
		{name: "empty items", input: CreateInput{UserID: 1, Items: nil}},
		{name: "invalid product_id", input: CreateInput{UserID: 1, Items: []CreateItemInput{{ProductID: 0, Quantity: 1}}}},
		{name: "zero quantity", input: CreateInput{UserID: 1, Items: []CreateItemInput{{ProductID: 1, Quantity: 0}}}},
		{name: "negative quantity", input: CreateInput{UserID: 1, Items: []CreateItemInput{{ProductID: 1, Quantity: -2}}}},
		{name: "quantity overflow", input: CreateInput{UserID: 1, Items: []CreateItemInput{{ProductID: 1, Quantity: math.MaxInt}, {ProductID: 1, Quantity: 1}}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Create(context.Background(), tc.input); !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestServiceListAndIDValidation(t *testing.T) {
	repo := &stubRepo{}
	svc := NewService(repo)

	badStatus := "SHIPPED"
	if _, err := svc.List(context.Background(), ListFilter{Status: &badStatus}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid status, got %v", err)
	}

	badUID := int64(0)
	if _, err := svc.List(context.Background(), ListFilter{UserID: &badUID}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for user_id=0, got %v", err)
	}

	lowerStatus := "created"
	if _, err := svc.List(context.Background(), ListFilter{Status: &lowerStatus}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.lastFilter.Status == nil || *repo.lastFilter.Status != StatusCreated {
		t.Fatalf("expected normalized status CREATED, got %v", repo.lastFilter.Status)
	}

	if _, err := svc.GetByID(context.Background(), 0); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for GetByID(0), got %v", err)
	}
	if _, err := svc.Cancel(context.Background(), -1); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for Cancel(-1), got %v", err)
	}
}
