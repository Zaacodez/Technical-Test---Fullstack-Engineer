package order

import (
	"net/http"
	"strconv"

	"github.com/Zaacodez/order-service/internal/httpapi"
	"github.com/go-chi/chi/v5"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/", h.create)
	r.Get("/", h.list)
	r.Get("/{id}", h.getByID)
	r.Post("/{id}/cancel", h.cancel)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var req CreateInput
	if err := httpapi.DecodeJSON(w, r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}

	created, err := h.svc.Create(r.Context(), req)
	if err != nil {
		httpapi.WriteDomainError(w, err)
		return
	}

	httpapi.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) getByID(w http.ResponseWriter, r *http.Request) {
	id, err := httpapi.ParseIDParam(r, "id")
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	o, err := h.svc.GetByID(r.Context(), id)
	if err != nil {
		httpapi.WriteDomainError(w, err)
		return
	}

	httpapi.WriteJSON(w, http.StatusOK, o)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	var filter ListFilter

	if rawUserID := r.URL.Query().Get("user_id"); rawUserID != "" {
		uid, err := strconv.ParseInt(rawUserID, 10, 64)
		if err != nil || uid <= 0 {
			httpapi.WriteError(w, http.StatusBadRequest, "invalid user_id query parameter")
			return
		}
		filter.UserID = &uid
	}
	if rawStatus := r.URL.Query().Get("status"); rawStatus != "" {
		filter.Status = &rawStatus
	}

	orders, err := h.svc.List(r.Context(), filter)
	if err != nil {
		httpapi.WriteDomainError(w, err)
		return
	}

	httpapi.WriteJSON(w, http.StatusOK, orders)
}

func (h *Handler) cancel(w http.ResponseWriter, r *http.Request) {
	id, err := httpapi.ParseIDParam(r, "id")
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	cancelled, err := h.svc.Cancel(r.Context(), id)
	if err != nil {
		httpapi.WriteDomainError(w, err)
		return
	}

	httpapi.WriteJSON(w, http.StatusOK, cancelled)
}
