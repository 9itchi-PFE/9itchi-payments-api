package services

import (
	"context"
	"testing"
	"time"

	"9itchi-payments-api/models/db"
	"9itchi-payments-api/services/mocks"
)

// 2026-12-10 12:00 in Tunis.
var bannerNow = time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC)

func newBanner(enabled bool, sales []db.Sale, promo *db.PromoCode, plans []db.Plan) OfferBannerService {
	return NewOfferBannerService(
		&mocks.OfferBannerRepository{Enabled: enabled},
		&mocks.AutoPromoRepository{GetFn: func(context.Context) (*db.AutoPromo, error) {
			return &db.AutoPromo{Enabled: true, Code: "9ITCHI16"}, nil
		}},
		&mocks.PromoRepository{GetByCodeFn: func(context.Context, string) (*db.PromoCode, error) { return promo, nil }},
		&mocks.SaleRepository{Sales: sales},
		&mocks.PlanRepository{ListFn: func(context.Context, bool) ([]db.Plan, error) { return plans, nil }},
		func() time.Time { return bannerNow },
	)
}

func goodPromo(until time.Time) *db.PromoCode {
	return &db.PromoCode{ID: "p1", Code: "9ITCHI16", Type: promoPercentage, Value: 16, ValidFrom: bannerNow.Add(-time.Hour), ValidUntil: until}
}

func TestBannerOff(t *testing.T) {
	got, err := newBanner(false, nil, goodPromo(bannerNow.Add(time.Hour)), nil).MyOfferBanner(context.Background())
	if err != nil || got.Offer != nil {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestBannerPromoEndingSoon(t *testing.T) {
	until := bannerNow.Add(2 * time.Hour)
	got, _ := newBanner(true, nil, goodPromo(until), nil).MyOfferBanner(context.Background())
	if got.Offer == nil || got.Offer.Kind != "promo" || got.Offer.Code != "9ITCHI16" || got.Offer.Percent != 16 || !got.Offer.EndsAt.Equal(until) {
		t.Fatalf("got %+v", got.Offer)
	}
}

func TestBannerSkipsFarAndExpiredPromo(t *testing.T) {
	for _, until := range []time.Time{bannerNow.Add(30 * 24 * time.Hour), bannerNow.Add(-time.Minute)} {
		got, _ := newBanner(true, nil, goodPromo(until), nil).MyOfferBanner(context.Background())
		if got.Offer != nil {
			t.Fatalf("until %v: got %+v", until, got.Offer)
		}
	}
}

func TestBannerSaleHidesPromoAndEndsAtMidnightTunis(t *testing.T) {
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	sale := db.Sale{ID: "s1", Name: "Winter", Percent: 25, StartsOn: day.AddDate(0, 0, -3), EndsOn: day}
	got, _ := newBanner(true, []db.Sale{sale}, goodPromo(bannerNow.Add(time.Hour)), nil).MyOfferBanner(context.Background())
	want := time.Date(2026, 12, 13, 0, 0, 0, 0, tunis)
	if got.Offer == nil || got.Offer.Kind != "sale" || !got.Offer.EndsAt.Equal(want) {
		t.Fatalf("got %+v", got.Offer)
	}
}

func TestBannerLaunchPrice(t *testing.T) {
	regular := 40.0
	end := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	plan := db.Plan{ID: "pl1", Name: "Month", Price: 30, RegularPrice: &regular, LaunchEndsOn: &end}
	got, _ := newBanner(true, nil, nil, []db.Plan{plan}).MyOfferBanner(context.Background())
	if got.Offer == nil || got.Offer.Kind != "launch" || got.Offer.Percent != 25 {
		t.Fatalf("got %+v", got.Offer)
	}
}

func TestBannerPicksTheOneEndingFirst(t *testing.T) {
	regular := 40.0
	end := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	plan := db.Plan{ID: "pl1", Price: 30, RegularPrice: &regular, LaunchEndsOn: &end}
	got, _ := newBanner(true, nil, goodPromo(bannerNow.Add(time.Hour)), []db.Plan{plan}).MyOfferBanner(context.Background())
	if got.Offer == nil || got.Offer.Kind != "promo" {
		t.Fatalf("got %+v", got.Offer)
	}
}
