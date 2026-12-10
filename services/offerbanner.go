package services

import (
	"context"
	"errors"
	"math"
	"slices"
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

func settingResponse(b *db.OfferBanner) *api.OfferBannerSettingResponse {
	id := ""
	if b.SourceID != nil {
		id = *b.SourceID
	}
	return &api.OfferBannerSettingResponse{Enabled: b.Enabled, Source: b.Source, SourceID: id, EndsAt: b.EndsAt, UpdatedAt: b.UpdatedAt}
}

func (s *offerBannerService) GetOfferBanner(ctx context.Context) (*api.OfferBannerSettingResponse, *models.ApiError) {
	b, err := s.repo.Get(ctx)
	if err != nil {
		return nil, repoError(err, "offer banner not found")
	}
	return settingResponse(b), nil
}

func (s *offerBannerService) UpdateOfferBanner(ctx context.Context, userID string, req api.UpdateOfferBannerRequest) (*api.OfferBannerSettingResponse, *models.ApiError) {
	if !isUUID(userID) {
		return nil, badRequest("invalid user id")
	}
	if req.Enabled == nil {
		return nil, badRequest("enabled is required")
	}
	source := req.Source
	if source == "" {
		source = bannerAuto
	}
	next := &db.OfferBanner{Enabled: *req.Enabled, Source: source}
	if source == bannerAuto {
		// An automatic banner follows the offers' own ends: no pick, no custom time.
		if req.SourceID != "" || req.EndsAt != nil {
			return nil, badRequest("an automatic banner takes no offer and no end time")
		}
	} else {
		if !isUUID(req.SourceID) {
			return nil, badRequest("pick the " + source + " the banner is about")
		}
		if _, err := s.pick(ctx, source, req.SourceID); err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return nil, badRequest(source + " not found")
			}
			return nil, repoError(err, source+" not found")
		}
		next.SourceID = &req.SourceID
		if req.EndsAt != nil {
			if !req.EndsAt.After(s.now()) {
				return nil, badRequest("the end time must be in the future")
			}
			next.EndsAt = req.EndsAt
		}
	}
	b, err := s.repo.Update(ctx, userID, next)
	if err != nil {
		return nil, repoError(err, "offer banner not found")
	}
	return settingResponse(b), nil
}

const bannerAuto = "auto"

// pick is the offer the admin chose, with its own end (zero when a plan has no launch end).
func (s *offerBannerService) pick(ctx context.Context, source, id string) (*api.Offer, error) {
	switch source {
	case "promo":
		p, err := s.promo.GetByID(ctx, id)
		if err != nil || p == nil {
			return nil, notFoundIfNil(err)
		}
		return &api.Offer{Kind: "promo", Key: "promo:" + p.ID, Code: p.Code, Percent: s.promoPercent(ctx, p), Amount: promoAmount(p), EndsAt: p.ValidUntil}, nil
	case "sale":
		sale, err := s.sales.GetByID(ctx, id)
		if err != nil || sale == nil {
			return nil, notFoundIfNil(err)
		}
		return &api.Offer{Kind: "sale", Key: "sale:" + sale.ID, Name: sale.Name, Percent: sale.Percent, EndsAt: endOfDay(sale.EndsOn)}, nil
	default:
		p, err := s.plans.GetByID(ctx, id)
		if err != nil || p == nil {
			return nil, notFoundIfNil(err)
		}
		o := &api.Offer{Kind: "launch", Key: "plan:" + p.ID, Name: p.Name}
		if p.RegularPrice != nil && *p.RegularPrice > 0 && p.Price < *p.RegularPrice {
			o.Percent = int(math.Round((1 - p.Price/(*p.RegularPrice)) * 100))
		}
		if p.LaunchEndsOn != nil {
			o.EndsAt = endOfDay(*p.LaunchEndsOn)
		}
		return o, nil
	}
}

func notFoundIfNil(err error) error {
	if err != nil {
		return err
	}
	return repositories.ErrNotFound
}

// manual is the banner of a picked offer: no 7-day window, the custom end time when the admin set one.
func (s *offerBannerService) manual(ctx context.Context, b *db.OfferBanner, now time.Time) (*api.OfferBannerResponse, *models.ApiError) {
	if b.SourceID == nil {
		return &api.OfferBannerResponse{}, nil
	}
	o, err := s.pick(ctx, b.Source, *b.SourceID)
	if errors.Is(err, repositories.ErrNotFound) {
		return &api.OfferBannerResponse{}, nil // the picked offer was deleted
	}
	if err != nil {
		return nil, repoError(err, b.Source+" not found")
	}
	if b.EndsAt != nil {
		o.EndsAt = *b.EndsAt
		// A new end time is a new countdown: whoever closed the banner sees it again.
		o.Key += ":" + b.EndsAt.UTC().Format(time.RFC3339)
	}
	if o.EndsAt.IsZero() || !o.EndsAt.After(now) {
		return &api.OfferBannerResponse{}, nil
	}
	return &api.OfferBannerResponse{Offer: o}, nil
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
	if setting.Source != bannerAuto {
		return s.manual(ctx, setting, now)
	}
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
	return &api.Offer{Kind: "promo", Key: "promo:" + p.ID + ":" + p.ValidUntil.UTC().Format(time.RFC3339), Code: p.Code, Percent: s.promoPercent(ctx, p), Amount: promoAmount(p), EndsAt: p.ValidUntil}, nil
}

// promoPercent is the share of the price a code takes off. A fixed amount is shown against the dearest paid plan
// the code applies to, so the banner can say both "-16 TND" and "-15%".
func (s *offerBannerService) promoPercent(ctx context.Context, p *db.PromoCode) int {
	if p.Type == promoPercentage {
		return int(math.Round(p.Value))
	}
	plans, err := s.plans.List(ctx, true)
	if err != nil {
		return 0
	}
	top := 0.0
	for _, pl := range plans {
		if pl.Price > top && (len(p.PlanIDs) == 0 || slices.Contains(p.PlanIDs, pl.ID)) {
			top = pl.Price
		}
	}
	if top <= 0 {
		return 0
	}
	return int(math.Round(math.Min(p.Value, top) / top * 100))
}

// promoAmount is the amount in TND of a fixed code (0 for a percentage).
func promoAmount(p *db.PromoCode) float64 {
	if p.Type == promoPercentage {
		return 0
	}
	return p.Value
}
