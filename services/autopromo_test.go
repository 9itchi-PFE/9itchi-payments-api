package services

import (
	"context"
	"testing"

	"9itchi-payments-api/models/api"
	"9itchi-payments-api/models/db"
	"9itchi-payments-api/services/mocks"
)

const adminUUID = "11111111-1111-1111-1111-111111111111"

func TestAutoPromoUpdateNormalisesAndNeedsCode(t *testing.T) {
	var saved *db.AutoPromo
	repo := &mocks.AutoPromoRepository{UpdateFn: func(_ context.Context, _ string, a *db.AutoPromo) (*db.AutoPromo, error) {
		saved = a
		return a, nil
	}}
	svc := NewAutoPromoService(repo)
	on := true
	if _, err := svc.UpdateAutoPromo(context.Background(), adminUUID, api.UpdateAutoPromoRequest{Enabled: &on, Code: " 9itchi16 "}); err != nil {
		t.Fatal(err)
	}
	if saved.Code != "9ITCHI16" || !saved.Enabled {
		t.Fatalf("saved %+v", saved)
	}
	if _, err := svc.UpdateAutoPromo(context.Background(), adminUUID, api.UpdateAutoPromoRequest{Enabled: &on, Code: " "}); err == nil {
		t.Fatal("empty code with switch on must fail")
	}
}

func TestMyAutoPromoHidesCodeWhenOff(t *testing.T) {
	repo := &mocks.AutoPromoRepository{GetFn: func(context.Context) (*db.AutoPromo, error) {
		return &db.AutoPromo{Enabled: false, Code: "X"}, nil
	}}
	got, err := NewAutoPromoService(repo).MyAutoPromo(context.Background())
	if err != nil || got.Code != "" {
		t.Fatalf("got %+v %v", got, err)
	}
	repo.GetFn = func(context.Context) (*db.AutoPromo, error) { return &db.AutoPromo{Enabled: true, Code: "X"}, nil }
	if got, _ := NewAutoPromoService(repo).MyAutoPromo(context.Background()); got.Code != "X" {
		t.Fatalf("got %+v", got)
	}
}
