package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type Pinger interface {
	Ping(ctx context.Context) error
}

type RouteRegistrar interface {
	RegisterRoutes(r chi.Router)
}

type Dependencies struct {
	Pinger   Pinger
	Users    RouteRegistrar
	Products RouteRegistrar
	Orders   RouteRegistrar
}

func NewRouter(deps Dependencies) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(15 * time.Second))

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		if deps.Pinger != nil {
			if err := deps.Pinger.Ping(r.Context()); err != nil {
				WriteError(w, http.StatusServiceUnavailable, "database unavailable")
				return
			}
		}
		WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Route("/api/v1", func(r chi.Router) {
		if deps.Users != nil {
			r.Route("/users", deps.Users.RegisterRoutes)
		}
		if deps.Products != nil {
			r.Route("/products", deps.Products.RegisterRoutes)
		}
		if deps.Orders != nil {
			r.Route("/orders", deps.Orders.RegisterRoutes)
		}
	})

	return r
}
