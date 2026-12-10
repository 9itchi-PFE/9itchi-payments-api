package services

import (
	"context"
	"testing"
	"time"

	"9itchi-payments-api/models/api"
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

const pickedID = "22222222-2222-2222-2222-222222222222"

func pickedBanner(repo *mocks.OfferBannerRepository, promo *db.PromoCode) OfferBannerService {
	return NewOfferBannerService(
		repo,
		&mocks.AutoPromoRepository{},
		&mocks.PromoRepository{GetByIDFn: func(context.Context, string) (*db.PromoCode, error) { return promo, nil }},
		&mocks.SaleRepository{},
		&mocks.PlanRepository{},
		func() time.Time { return bannerNow },
	)
}

func TestBannerPickedPromoIgnoresTheWindowAndUsesTheCustomEnd(t *testing.T) {
	id := pickedID
	far := bannerNow.Add(30 * 24 * time.Hour)
	repo := &mocks.OfferBannerRepository{Enabled: true, Source: "promo", SourceID: &id}
	got, _ := pickedBanner(repo, goodPromo(far)).MyOfferBanner(context.Background())
	if got.Offer == nil || got.Offer.Code != "9ITCHI16" || !got.Offer.EndsAt.Equal(far) {
		t.Fatalf("far end: %+v", got.Offer)
	}
	custom := bannerNow.Add(3 * time.Hour)
	repo.EndsAt = &custom
	got, _ = pickedBanner(repo, goodPromo(far)).MyOfferBanner(context.Background())
	if got.Offer == nil || !got.Offer.EndsAt.Equal(custom) {
		t.Fatalf("custom end: %+v", got.Offer)
	}
}

func TestBannerPickedOfferDeletedOrOver(t *testing.T) {
	id := pickedID
	repo := &mocks.OfferBannerRepository{Enabled: true, Source: "promo", SourceID: &id}
	if got, _ := pickedBanner(repo, nil).MyOfferBanner(context.Background()); got.Offer != nil {
		t.Fatalf("deleted: %+v", got.Offer)
	}
	if got, _ := pickedBanner(repo, goodPromo(bannerNow.Add(-time.Hour))).MyOfferBanner(context.Background()); got.Offer != nil {
		t.Fatalf("over: %+v", got.Offer)
	}
}

func TestUpdateBannerValidates(t *testing.T) {
	on := true
	past := bannerNow.Add(-time.Hour)
	repo := &mocks.OfferBannerRepository{}
	svc := pickedBanner(repo, goodPromo(bannerNow.Add(time.Hour)))
	cases := []struct {
		name string
		req  api.UpdateOfferBannerRequest
		ok   bool
	}{
		{"auto", api.UpdateOfferBannerRequest{Enabled: &on}, true},
		{"auto with pick", api.UpdateOfferBannerRequest{Enabled: &on, Source: "auto", SourceID: pickedID}, false},
		{"pick without id", api.UpdateOfferBannerRequest{Enabled: &on, Source: "promo"}, false},
		{"pick", api.UpdateOfferBannerRequest{Enabled: &on, Source: "promo", SourceID: pickedID}, true},
		{"end in the past", api.UpdateOfferBannerRequest{Enabled: &on, Source: "promo", SourceID: pickedID, EndsAt: &past}, false},
	}
	for _, c := range cases {
		_, err := svc.UpdateOfferBanner(context.Background(), adminUUID, c.req)
		if (err == nil) != c.ok {
			t.Errorf("%s: err %v", c.name, err)
		}
	}
}

func TestBannerFixedPromoShowsAmountAndPercent(t *testing.T) {
	p := goodPromo(bannerNow.Add(2 * time.Hour))
	p.Type, p.Value = promoFixed, 16
	plans := []db.Plan{{ID: "a", Price: 56}, {ID: "b", Price: 110}, {ID: "c", Price: 0}}
	got, _ := newBanner(true, nil, p, plans).MyOfferBanner(context.Background())
	if got.Offer == nil || got.Offer.Amount != 16 || got.Offer.Percent != 15 {
		t.Fatalf("got %+v", got.Offer)
	}
}
