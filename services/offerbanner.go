package services

import (
	"context"
	"errors"
	"math"
	"time"

	"9itchi-payments-api/models"
	"9itchi-payments-api/models/api"
	"9itchi-payments-api/models/db"
	"9itchi-payments-api/repositories"
)

// bannerWindow is how long before its end an offer gets a banner: further away it is noise.
const bannerWindow = 7 * 24 * time.Hour

// OfferBannerService decides which ending offer the countdown banner shows.
type OfferBannerService interface {
	// GET /offer-banner: the offer that ends first within the window (nil: no banner)
	MyOfferBanner(ctx context.Context) (*api.OfferBannerResponse, *models.ApiError)
	// GET /admin/offer-banner
	GetOfferBanner(ctx context.Context) (*api.OfferBannerSettingResponse, *models.ApiError)
	// PUT /admin/offer-banner
	UpdateOfferBanner(ctx context.Context, userID string, req api.UpdateOfferBannerRequest) (*api.OfferBannerSettingResponse, *models.ApiError)
}

type offerBannerService struct {
	repo  repositories.OfferBannerRepository
	auto  repositories.AutoPromoRepository
	promo repositories.PromoRepository
	sales repositories.SaleRepository
	plans repositories.PlanRepository
	now   func() time.Time
}

func NewOfferBannerService(repo repositories.OfferBannerRepository, auto repositories.AutoPromoRepository, promo repositories.PromoRepository, sales repositories.SaleRepository, plans repositories.PlanRepository, now func() time.Time) OfferBannerService {
	return &offerBannerService{repo: repo, auto: auto, promo: promo, sales: sales, plans: plans, now: now}
}

// endOfDay is the moment the given stored day (midnight UTC, last day included) is over in Tunis.
func endOfDay(day time.Time) time.Time {
	y, m, d := day.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, tunis)
}

func (s *offerBannerService) GetOfferBanner(ctx context.Context) (*api.OfferBannerSettingResponse, *models.ApiError) {
	b, err := s.repo.Get(ctx)
	if err != nil {
		return nil, repoError(err, "offer banner not found")
	}
	return &api.OfferBannerSettingResponse{Enabled: b.Enabled, UpdatedAt: b.UpdatedAt}, nil
}

func (s *offerBannerService) UpdateOfferBanner(ctx context.Context, userID string, req api.UpdateOfferBannerRequest) (*api.OfferBannerSettingResponse, *models.ApiError) {
	if !isUUID(userID) {
		return nil, badRequest("invalid user id")
	}
	if req.Enabled == nil {
		return nil, badRequest("enabled is required")
	}
	b, err := s.repo.Update(ctx, userID, *req.Enabled)
	if err != nil {
		return nil, repoError(err, "offer banner not found")
	}
	return &api.OfferBannerSettingResponse{Enabled: b.Enabled, UpdatedAt: b.UpdatedAt}, nil
}

func (s *offerBannerService) MyOfferBanner(ctx context.Context) (*api.OfferBannerResponse, *models.ApiError) {
	setting, err := s.repo.Get(ctx)
	if err != nil {
		return nil, repoError(err, "offer banner not found")
	}
	if !setting.Enabled {
		return &api.OfferBannerResponse{}, nil
	}
	now := s.now()
	var found []api.Offer

	// A sale running today. A promo code cannot be used during a sale, so then no code is announced.
	running, err := s.sales.RunningOn(ctx, today(now))
	if err != nil {
		return nil, repoError(err, "sales not found")
	}
	for _, sale := range running {
		found = append(found, api.Offer{Kind: "sale", Key: "sale:" + sale.ID, Name: sale.Name, Percent: sale.Percent, EndsAt: endOfDay(sale.EndsOn)})
	}
	if len(running) == 0 {
		if o, apiErr := s.autoPromoOffer(ctx, now); apiErr != nil {
			return nil, apiErr
		} else if o != nil {
			found = append(found, *o)
		}
	}

	// A launch price still running.
	plans, err := s.plans.List(ctx, true)
	if err != nil {
		return nil, repoError(err, "plans not found")
	}
	for i := range plans {
		p := &plans[i]
		if p.LaunchEndsOn == nil || p.RegularPrice == nil || *p.RegularPrice <= 0 || launchOver(p, now) {
			continue
		}
		pct := int(math.Round((1 - p.Price/(*p.RegularPrice)) * 100))
		found = append(found, api.Offer{Kind: "launch", Key: "launch:" + p.ID + ":" + p.LaunchEndsOn.Format(time.DateOnly), Name: p.Name, Percent: pct, EndsAt: endOfDay(*p.LaunchEndsOn)})
	}

	var best *api.Offer
	for i := range found {
		o := &found[i]
		if !o.EndsAt.After(now) || o.EndsAt.Sub(now) > bannerWindow {
			continue
		}
		if best == nil || o.EndsAt.Before(best.EndsAt) {
			best = o
		}
	}
	return &api.OfferBannerResponse{Offer: best}, nil
}

// autoPromoOffer is the code the subscribe form applies by itself, when it is still good.
func (s *offerBannerService) autoPromoOffer(ctx context.Context, now time.Time) (*api.Offer, *models.ApiError) {
	a, err := s.auto.Get(ctx)
	if err != nil {
		return nil, repoError(err, "auto promo not found")
	}
	if !a.Enabled || a.Code == "" {
		return nil, nil
	}
	p, err := s.promo.GetByCode(ctx, a.Code)
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && p == nil) {
		return nil, nil
	}
	if err != nil {
		return nil, repoError(err, "promo code not found")
	}
	if now.Before(p.ValidFrom) || !now.Before(p.ValidUntil) || (p.UsageLimit > 0 && p.UsedCount >= p.UsageLimit) {
		return nil, nil
	}
	return &api.Offer{Kind: "promo", Key: "promo:" + p.ID + ":" + p.ValidUntil.UTC().Format(time.RFC3339), Code: p.Code, Percent: promoPercent(p), EndsAt: p.ValidUntil}, nil
}

func promoPercent(p *db.PromoCode) int {
	if p.Type != promoPercentage {
		return 0
	}
	return int(math.Round(p.Value))
}
