package user

import (
	"context"
	"errors"
	"testing"

	"github.com/Zaacodez/order-service/internal/domain"
)

type stubRepo struct {
	createdInput CreateInput
	getByIDArg   int64
}

func (s *stubRepo) Create(_ context.Context, input CreateInput) (User, error) {
	s.createdInput = input
	return User{ID: 1, Name: input.Name, Email: input.Email}, nil
}

func (s *stubRepo) GetByID(_ context.Context, id int64) (User, error) {
	s.getByIDArg = id
	return User{ID: id, Name: "Alice", Email: "alice@example.com"}, nil
}

func (s *stubRepo) List(_ context.Context) ([]User, error) {
	return []User{{ID: 1, Name: "Alice", Email: "alice@example.com"}}, nil
}

func TestServiceCreateNormalizesInput(t *testing.T) {
	repo := &stubRepo{}
	svc := NewService(repo)

	got, err := svc.Create(context.Background(), CreateInput{
		Name:  "  Alice Doe  ",
		Email: "  Alice.Doe@Example.COM ",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.createdInput.Name != "Alice Doe" {
		t.Fatalf("expected trimmed name, got %q", repo.createdInput.Name)
	}
	if repo.createdInput.Email != "alice.doe@example.com" {
		t.Fatalf("expected lowercased email, got %q", repo.createdInput.Email)
	}
	if got.ID != 1 {
		t.Fatalf("expected ID 1, got %d", got.ID)
	}
}

func TestServiceCreateValidation(t *testing.T) {
	svc := NewService(&stubRepo{})

	cases := []struct {
		name  string
		input CreateInput
	}{
		{name: "blank name", input: CreateInput{Name: "   ", Email: "a@b.com"}},
		{name: "empty email", input: CreateInput{Name: "Alice", Email: ""}},
		{name: "malformed email", input: CreateInput{Name: "Alice", Email: "not-an-email"}},
		{name: "display name email", input: CreateInput{Name: "Alice", Email: "Alice <alice@example.com>"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Create(context.Background(), tc.input)
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestServiceGetByIDValidation(t *testing.T) {
	svc := NewService(&stubRepo{})
	if _, err := svc.GetByID(context.Background(), 0); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for id=0, got %v", err)
	}
}
