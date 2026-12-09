package services

import (
	"context"
	"strings"

	"9itchi-payments-api/models"
	"9itchi-payments-api/models/api"
	"9itchi-payments-api/models/db"
	"9itchi-payments-api/repositories"
)

// AutoPromoService holds the business logic for the promo code applied automatically on the subscribe form.
type AutoPromoService interface {
	// GET /admin/auto-promo: the switch and the code
	GetAutoPromo(ctx context.Context) (*api.AutoPromoResponse, *models.ApiError)
	// PUT /admin/auto-promo: replace the switch and the code
	UpdateAutoPromo(ctx context.Context, userID string, req api.UpdateAutoPromoRequest) (*api.AutoPromoResponse, *models.ApiError)
	// GET /auto-promo: the code to apply, empty when off
	MyAutoPromo(ctx context.Context) (*api.MyAutoPromoResponse, *models.ApiError)
}

type autoPromoService struct {
	repo repositories.AutoPromoRepository
}

func NewAutoPromoService(repo repositories.AutoPromoRepository) AutoPromoService {
	return &autoPromoService{repo: repo}
}

func autoPromoResponse(a *db.AutoPromo) *api.AutoPromoResponse {
	return &api.AutoPromoResponse{Enabled: a.Enabled, Code: a.Code, UpdatedAt: a.UpdatedAt}
}

func (s *autoPromoService) GetAutoPromo(ctx context.Context) (*api.AutoPromoResponse, *models.ApiError) {
	a, err := s.repo.Get(ctx)
	if err != nil {
		return nil, repoError(err, "auto promo not found")
	}
	return autoPromoResponse(a), nil
}

func (s *autoPromoService) UpdateAutoPromo(ctx context.Context, userID string, req api.UpdateAutoPromoRequest) (*api.AutoPromoResponse, *models.ApiError) {
	if !isUUID(userID) {
		return nil, badRequest("invalid user id")
	}
	if req.Enabled == nil {
		return nil, badRequest("enabled is required")
	}
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	if *req.Enabled && code == "" {
		return nil, badRequest("a code is needed to switch the auto promo on")
	}
	out, err := s.repo.Update(ctx, userID, &db.AutoPromo{Enabled: *req.Enabled, Code: code})
	if err != nil {
		return nil, repoError(err, "auto promo not found")
	}
	return autoPromoResponse(out), nil
}

func (s *autoPromoService) MyAutoPromo(ctx context.Context) (*api.MyAutoPromoResponse, *models.ApiError) {
	a, err := s.repo.Get(ctx)
	if err != nil {
		return nil, repoError(err, "auto promo not found")
	}
	if !a.Enabled {
		return &api.MyAutoPromoResponse{}, nil
	}
	return &api.MyAutoPromoResponse{Code: a.Code}, nil
}
