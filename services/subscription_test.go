package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"9itchi-payments-api/core"
	"9itchi-payments-api/models/api"
	"9itchi-payments-api/models/db"
	"9itchi-payments-api/repositories"
	"9itchi-payments-api/services/mocks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMySubscription(t *testing.T) {
	plans := &mocks.PlanRepository{
		GetByIDFn:   func(context.Context, string) (*db.Plan, error) { return &db.Plan{ID: planA, Name: "Pro"}, nil },
		GetByNameFn: func(context.Context, string) (*db.Plan, error) { return freePlan, nil },
	}
	t.Run("active subscription with plan", func(t *testing.T) {
		subs := &mocks.SubscriptionRepository{GetActiveByUserFn: func(_ context.Context, uid string) (*db.Subscription, error) {
			assert.Equal(t, userID, uid)
			return &db.Subscription{ID: "s", PlanID: planA, Status: "active", EndsAt: time.Now().Add(time.Hour)}, nil
		}}
		res, apiErr := newSubSvc(subs, plans, nil, nil, nil).MySubscription(context.Background(), userID)
		require.Nil(t, apiErr)
		require.NotNil(t, res.Subscription)
		assert.Equal(t, "s", res.Subscription.ID)
		assert.Equal(t, "Pro", res.Plan.Name)
		assert.False(t, res.IsFree)
	})
	t.Run("free fallback", func(t *testing.T) {
		subs := &mocks.SubscriptionRepository{GetActiveByUserFn: func(context.Context, string) (*db.Subscription, error) {
			return nil, repositories.ErrNotFound
		}}
		res, apiErr := newSubSvc(subs, plans, nil, nil, nil).MySubscription(context.Background(), userID)
		require.Nil(t, apiErr)
		assert.Nil(t, res.Subscription)
		assert.True(t, res.IsFree)
		assert.Equal(t, FreePlanName, res.Plan.Name)
	})
	t.Run("repo failure", func(t *testing.T) {
		subs := &mocks.SubscriptionRepository{GetActiveByUserFn: func(context.Context, string) (*db.Subscription, error) {
			return nil, errors.New("db down")
		}}
		_, apiErr := newSubSvc(subs, plans, nil, nil, nil).MySubscription(context.Background(), userID)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
	})
	t.Run("bad user id", func(t *testing.T) {
		_, apiErr := newSubSvc(nil, nil, nil, nil, nil).MySubscription(context.Background(), "x")
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	})
}

const payID = "99999999-9999-9999-9999-999999999999"

// newSubSvc wires fakes with a fixed clock; the publisher is reachable as svc.events.
func newSubSvc(subs *mocks.SubscriptionRepository, plans *mocks.PlanRepository, promos *mocks.PromoRepository,
	pays *mocks.PaymentRepository, prov *mocks.PaymentProvider) *subscriptionService {
	factory := core.ProviderFactory{}
	if prov != nil {
		factory[core.FlouciProviderName] = func() core.PaymentProvider { return prov }
	}
	return &subscriptionService{repo: subs, plans: plans, promos: promos, payments: pays, tx: mocks.Transactor{},
		providers: factory, events: &mocks.Publisher{}, now: func() time.Time { return fixedNow }}
}

func eventsOf(s *subscriptionService) []string { return s.events.(*mocks.Publisher).Events }

func TestCheckout(t *testing.T) {
	ctx := context.Background()
	save := &mocks.PromoRepository{GetByCodeFn: func(_ context.Context, code string) (*db.PromoCode, error) {
		assert.Equal(t, "SAVE", code, "code is normalized")
		return &db.PromoCode{ID: "p1", Code: "SAVE", Type: "percentage", Value: 20,
			ValidFrom: fixedNow.Add(-time.Hour), ValidUntil: fixedNow.Add(time.Hour)}, nil
	}}
	okProvider := func() *mocks.PaymentProvider {
		return &mocks.PaymentProvider{CreateCheckoutFn: func(_ context.Context, req core.CheckoutRequest) (core.CheckoutResult, error) {
			assert.Equal(t, payID, req.PaymentID)
			assert.EqualValues(t, 40000, req.AmountMillimes, "20% off 50 TND")
			return core.CheckoutResult{Ref: "ref-1", URL: "https://pay.example/ref-1"}, nil
		}}
	}
	createFn := func(_ context.Context, p *db.Payment) (*db.Payment, error) { c := *p; c.ID = payID; return &c, nil }

	t.Run("success with promo", func(t *testing.T) {
		var stored string
		pays := &mocks.PaymentRepository{CreateFn: func(ctx context.Context, p *db.Payment) (*db.Payment, error) {
			assert.EqualValues(t, 40000, p.AmountMillimes)
			assert.EqualValues(t, 10000, p.DiscountMillimes)
			require.NotNil(t, p.PromoCodeID)
			assert.Equal(t, "p1", *p.PromoCodeID)
			assert.Equal(t, core.FlouciProviderName, p.Provider)
			return createFn(ctx, p)
		}, SetProviderRefFn: func(_ context.Context, id, ref string) error { stored = id + ":" + ref; return nil }}
		svc := newSubSvc(&mocks.SubscriptionRepository{}, activePlan(50), save, pays, okProvider())
		res, apiErr := svc.Checkout(ctx, userID, api.CheckoutRequest{PlanID: planA, PromoCode: " save "})
		require.Nil(t, apiErr)
		assert.Equal(t, &api.CheckoutResponse{PaymentURL: "https://pay.example/ref-1", PaymentID: payID}, res)
		assert.Equal(t, payID+":ref-1", stored)
		assert.Empty(t, eventsOf(svc), "nothing is activated before the webhook")
	})
	t.Run("invalid input", func(t *testing.T) {
		plans := &mocks.PlanRepository{GetByIDFn: func(_ context.Context, id string) (*db.Plan, error) {
			switch id {
			case planA:
				return nil, repositories.ErrNotFound
			default:
				return &db.Plan{ID: id, Price: 5, Active: false}, nil
			}
		}}
		svc := newSubSvc(&mocks.SubscriptionRepository{}, plans, save, &mocks.PaymentRepository{}, okProvider())
		for name, tc := range map[string]struct {
			user, plan string
			want       int
		}{
			"bad user":      {"x", planA, http.StatusBadRequest},
			"bad plan id":   {userID, "nope", http.StatusBadRequest},
			"unknown plan":  {userID, planA, http.StatusNotFound},
			"inactive plan": {userID, planB, http.StatusNotFound},
		} {
			_, apiErr := svc.Checkout(ctx, tc.user, api.CheckoutRequest{PlanID: tc.plan})
			require.NotNil(t, apiErr, name)
			assert.Equal(t, tc.want, apiErr.Code, name)
		}
	})
	t.Run("invalid promo", func(t *testing.T) {
		expired := &mocks.PromoRepository{GetByCodeFn: func(context.Context, string) (*db.PromoCode, error) {
			return &db.PromoCode{ID: "p1", Type: "fixed", Value: 5, ValidFrom: fixedNow.Add(-2 * time.Hour), ValidUntil: fixedNow.Add(-time.Hour)}, nil
		}}
		unknown := &mocks.PromoRepository{GetByCodeFn: func(context.Context, string) (*db.PromoCode, error) { return nil, repositories.ErrNotFound }}
		for _, promos := range []*mocks.PromoRepository{expired, unknown} {
			prov := okProvider()
			_, apiErr := newSubSvc(&mocks.SubscriptionRepository{}, activePlan(50), promos, &mocks.PaymentRepository{}, prov).
				Checkout(ctx, userID, api.CheckoutRequest{PlanID: planA, PromoCode: "SAVE"})
			require.NotNil(t, apiErr)
			assert.Equal(t, http.StatusBadRequest, apiErr.Code)
			assert.Zero(t, prov.CreateCheckoutCall)
		}
	})
	t.Run("provider failure marks the payment failed", func(t *testing.T) {
		var failed, stage, reason string
		pays := &mocks.PaymentRepository{CreateFn: createFn, MarkFailedFn: func(_ context.Context, id string, f db.Failure) (bool, error) {
			failed, stage, reason = id, f.Stage, f.Reason
			return true, nil
		}}
		prov := &mocks.PaymentProvider{CreateCheckoutFn: func(context.Context, core.CheckoutRequest) (core.CheckoutResult, error) {
			return core.CheckoutResult{}, errors.New("flouci: status 500")
		}}
		svc := newSubSvc(&mocks.SubscriptionRepository{}, activePlan(50), save, pays, prov)
		_, apiErr := svc.Checkout(ctx, userID, api.CheckoutRequest{PlanID: planA})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadGateway, apiErr.Code)
		assert.Equal(t, "payment provider error", apiErr.Error.Error())
		assert.Equal(t, payID, failed)
		assert.Equal(t, "checkout_error", stage)
		assert.Equal(t, "provider_error", reason)
		assert.Equal(t, []string{core.EventPaymentFailed}, eventsOf(svc))
		p := svc.events.(*mocks.Publisher).Payloads[0].(map[string]any)
		assert.Equal(t, "checkout_error", p["stage"])
		assert.Equal(t, payID, p["payment_id"])
	})
	t.Run("gateway unreachable at checkout: reason provider_unavailable, no event when the row did not flip", func(t *testing.T) {
		var reason string
		flip := true
		pays := &mocks.PaymentRepository{CreateFn: createFn, MarkFailedFn: func(_ context.Context, _ string, f db.Failure) (bool, error) {
			reason = f.Reason
			return flip, nil
		}}
		prov := &mocks.PaymentProvider{CreateCheckoutFn: func(context.Context, core.CheckoutRequest) (core.CheckoutResult, error) {
			return core.CheckoutResult{}, fmt.Errorf("dial: %w", core.ErrProviderUnavailable)
		}}
		svc := newSubSvc(&mocks.SubscriptionRepository{}, activePlan(50), save, pays, prov)
		_, apiErr := svc.Checkout(ctx, userID, api.CheckoutRequest{PlanID: planA})
		require.NotNil(t, apiErr)
		assert.Equal(t, "provider_unavailable", reason)
		assert.Equal(t, []string{core.EventPaymentFailed}, eventsOf(svc))

		flip = false
		svc = newSubSvc(&mocks.SubscriptionRepository{}, activePlan(50), save, pays, prov)
		_, apiErr = svc.Checkout(ctx, userID, api.CheckoutRequest{PlanID: planA})
		require.NotNil(t, apiErr)
		assert.Empty(t, eventsOf(svc))
	})
	t.Run("mark failed error: still a provider error, no event", func(t *testing.T) {
		pays := &mocks.PaymentRepository{CreateFn: createFn, MarkFailedFn: func(context.Context, string, db.Failure) (bool, error) {
			return false, errors.New("db down")
		}}
		prov := &mocks.PaymentProvider{CreateCheckoutFn: func(context.Context, core.CheckoutRequest) (core.CheckoutResult, error) {
			return core.CheckoutResult{}, errors.New("flouci: status 500")
		}}
		svc := newSubSvc(&mocks.SubscriptionRepository{}, activePlan(50), save, pays, prov)
		_, apiErr := svc.Checkout(ctx, userID, api.CheckoutRequest{PlanID: planA})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadGateway, apiErr.Code)
		assert.Empty(t, eventsOf(svc))
	})
	t.Run("provider not configured", func(t *testing.T) {
		prov := okProvider()
		prov.AvailableFn = func() bool { return false }
		created := false
		pays := &mocks.PaymentRepository{CreateFn: func(ctx context.Context, p *db.Payment) (*db.Payment, error) { created = true; return createFn(ctx, p) }}
		_, apiErr := newSubSvc(&mocks.SubscriptionRepository{}, activePlan(50), save, pays, prov).
			Checkout(ctx, userID, api.CheckoutRequest{PlanID: planA})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusServiceUnavailable, apiErr.Code)
		assert.Equal(t, "payment provider unavailable", apiErr.Error.Error())
		assert.False(t, created)
	})
	t.Run("free plan needs no checkout", func(t *testing.T) {
		pays := &mocks.PaymentRepository{CreateFn: func(context.Context, *db.Payment) (*db.Payment, error) {
			t.Fatal("must not create a payment")
			return nil, nil
		}}
		_, apiErr := newSubSvc(&mocks.SubscriptionRepository{}, activePlan(0), save, pays, okProvider()).
			Checkout(ctx, userID, api.CheckoutRequest{PlanID: planA})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	})
	t.Run("100% promo activates without the provider", func(t *testing.T) {
		prov := okProvider()
		full := &mocks.PromoRepository{
			GetByCodeFn: func(context.Context, string) (*db.PromoCode, error) {
				return &db.PromoCode{ID: "p1", Code: "FREE", Type: "percentage", Value: 100,
					ValidFrom: fixedNow.Add(-time.Hour), ValidUntil: fixedNow.Add(time.Hour)}, nil
			},
			IncrementUsageFn: func(context.Context, string) (bool, error) { return true, nil },
		}
		var sub *db.Subscription
		subs := &mocks.SubscriptionRepository{
			GetActiveByUserFn: func(context.Context, string) (*db.Subscription, error) { return nil, repositories.ErrNotFound },
			CreateFn:          func(_ context.Context, s *db.Subscription) (*db.Subscription, error) { sub = s; return s, nil },
		}
		pays := &mocks.PaymentRepository{CreateFn: createFn, MarkCompletedFn: func(context.Context, string) (bool, error) { return true, nil }}
		svc := newSubSvc(subs, activePlan(50), full, pays, prov)
		res, apiErr := svc.Checkout(ctx, userID, api.CheckoutRequest{PlanID: planA, PromoCode: "FREE"})
		require.Nil(t, apiErr)
		assert.Equal(t, &api.CheckoutResponse{PaymentID: payID}, res)
		assert.Zero(t, prov.CreateCheckoutCall)
		require.NotNil(t, sub)
		assert.Equal(t, planA, sub.PlanID)
		assert.Equal(t, []string{core.EventPaymentCompleted, core.EventSubscriptionCreated}, eventsOf(svc))

		full.IncrementUsageFn = func(context.Context, string) (bool, error) { return false, nil }
		svc = newSubSvc(subs, activePlan(50), full, pays, prov)
		_, apiErr = svc.Checkout(ctx, userID, api.CheckoutRequest{PlanID: planA, PromoCode: "FREE"})
		require.NotNil(t, apiErr, "usage limit reached concurrently")
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
		assert.Empty(t, eventsOf(svc))
	})
}

func TestWebhook(t *testing.T) {
	ctx := context.Background()
	promoID := "p1"
	pending := &db.Payment{ID: payID, UserID: userID, PlanID: planA, PromoCodeID: &promoID, Provider: core.FlouciProviderName,
		Status: "pending", AmountMillimes: 40000}
	signed := func(paid bool) *mocks.PaymentProvider {
		return &mocks.PaymentProvider{
			VerifyWebhookFn: func(req core.WebhookRequest) (string, error) {
				sig := req.Signature
				if sig != "good" {
					return "", core.ErrInvalidSignature
				}
				return "ref-1", nil
			},
			VerifyPaymentFn: func(_ context.Context, ref string) (bool, error) { assert.Equal(t, "ref-1", ref); return paid, nil },
		}
	}
	lookup := func(p *db.Payment) func(context.Context, string, string) (*db.Payment, error) {
		return func(_ context.Context, provider, ref string) (*db.Payment, error) {
			assert.Equal(t, core.FlouciProviderName, provider)
			assert.Equal(t, "ref-1", ref)
			c := *p
			return &c, nil
		}
	}
	noSub := func(created *[]*db.Subscription) *mocks.SubscriptionRepository {
		return &mocks.SubscriptionRepository{
			GetActiveByUserFn: func(context.Context, string) (*db.Subscription, error) { return nil, repositories.ErrNotFound },
			CreateFn: func(_ context.Context, s *db.Subscription) (*db.Subscription, error) {
				*created = append(*created, s)
				return s, nil
			},
		}
	}

	t.Run("unknown provider", func(t *testing.T) {
		_, apiErr := newSubSvc(nil, nil, nil, nil, signed(true)).Webhook(ctx, "stripe", core.WebhookRequest{Method: http.MethodPost, Body: []byte("{}"), Signature: "good"})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusNotFound, apiErr.Code)
	})
	t.Run("bad signature", func(t *testing.T) {
		pays := &mocks.PaymentRepository{MarkCompletedFn: func(context.Context, string) (bool, error) {
			t.Fatal("must not touch payments")
			return false, nil
		}}
		_, apiErr := newSubSvc(nil, nil, nil, pays, signed(true)).Webhook(ctx, "flouci", core.WebhookRequest{Method: http.MethodPost, Body: []byte("{}"), Signature: "forged"})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusUnauthorized, apiErr.Code)
		assert.Equal(t, "invalid signature", apiErr.Error.Error())
	})
	t.Run("payment unknown to us", func(t *testing.T) {
		pays := &mocks.PaymentRepository{GetByProviderRefFn: func(context.Context, string, string) (*db.Payment, error) { return nil, repositories.ErrNotFound }}
		_, apiErr := newSubSvc(nil, nil, nil, pays, signed(true)).Webhook(ctx, "flouci", core.WebhookRequest{Method: http.MethodPost, Body: []byte("{}"), Signature: "good"})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusNotFound, apiErr.Code)
	})
	t.Run("provider says still pending", func(t *testing.T) {
		pays := &mocks.PaymentRepository{GetByProviderRefFn: lookup(pending), MarkCompletedFn: func(context.Context, string) (bool, error) {
			t.Fatal("must not complete an unverified payment")
			return false, nil
		}}
		svc := newSubSvc(nil, nil, nil, pays, signed(false))
		ack, apiErr := svc.Webhook(ctx, "flouci", core.WebhookRequest{Method: http.MethodGet, RawQuery: "payment_id=ref-1&success=False", Signature: "good"})
		require.Nil(t, apiErr, "still pending: acknowledged so the gateway stops retrying; the sweep settles it")
		assert.Equal(t, "ok", ack.Message)
		assert.Empty(t, eventsOf(svc))
	})
	t.Run("provider says failed or expired: recorded, acknowledged", func(t *testing.T) {
		for _, c := range []struct {
			info core.PaymentInfo
			want db.Failure
		}{
			{core.PaymentInfo{State: core.StateFailed, Method: "card", Code: "140", Detail: "Rejected"}, db.Failure{Stage: "webhook", Reason: "declined", Method: "card", Code: "140", Detail: "Rejected"}},
			{core.PaymentInfo{State: core.StateExpired}, db.Failure{Stage: "webhook", Reason: "abandoned"}},
		} {
			var got db.Failure
			pays := &mocks.PaymentRepository{GetByProviderRefFn: lookup(pending), MarkCompletedFn: func(context.Context, string) (bool, error) {
				t.Fatal("must not complete a refused payment")
				return false, nil
			}, MarkFailedFn: func(_ context.Context, _ string, f db.Failure) (bool, error) { got = f; return true, nil }}
			prov := signed(false)
			prov.InspectFn = func(context.Context, string) (core.PaymentInfo, error) { return c.info, nil }
			svc := newSubSvc(nil, nil, nil, pays, prov)
			ack, apiErr := svc.Webhook(ctx, "flouci", core.WebhookRequest{Method: http.MethodPost, Body: []byte("{}"), Signature: "good"})
			require.Nil(t, apiErr)
			assert.Equal(t, "ok", ack.Message)
			assert.Equal(t, c.want, got)
			assert.Equal(t, []string{core.EventPaymentFailed}, eventsOf(svc))
		}
	})
	t.Run("verification call fails", func(t *testing.T) {
		prov := signed(true)
		prov.VerifyPaymentFn = func(context.Context, string) (bool, error) { return false, errors.New("boom") }
		pays := &mocks.PaymentRepository{GetByProviderRefFn: lookup(pending)}
		_, apiErr := newSubSvc(nil, nil, nil, pays, prov).Webhook(ctx, "flouci", core.WebhookRequest{Method: http.MethodPost, Body: []byte("{}"), Signature: "good"})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadGateway, apiErr.Code)
	})
	t.Run("success creates the subscription and records the promo", func(t *testing.T) {
		var created []*db.Subscription
		var promoUsed []string
		pays := &mocks.PaymentRepository{GetByProviderRefFn: lookup(pending),
			MarkCompletedFn: func(context.Context, string) (bool, error) { return true, nil }}
		promos := &mocks.PromoRepository{IncrementUsageFn: func(_ context.Context, id string) (bool, error) { promoUsed = append(promoUsed, id); return true, nil }}
		plans := &mocks.PlanRepository{GetByIDFn: func(context.Context, string) (*db.Plan, error) { return &db.Plan{ID: planA, DurationDays: 30}, nil }}
		svc := newSubSvc(noSub(&created), plans, promos, pays, signed(true))
		res, apiErr := svc.Webhook(ctx, "flouci", core.WebhookRequest{Method: http.MethodPost, Body: []byte("{}"), Signature: "good"})
		require.Nil(t, apiErr)
		assert.Equal(t, "ok", res.Message)
		require.Len(t, created, 1)
		assert.Equal(t, userID, created[0].UserID)
		assert.Equal(t, fixedNow.AddDate(0, 0, 30), created[0].EndsAt)
		assert.Equal(t, 40.0, created[0].Amount)
		assert.Equal(t, []string{"p1"}, promoUsed)
		assert.Equal(t, []string{core.EventPaymentCompleted, core.EventSubscriptionCreated}, eventsOf(svc))
	})
	t.Run("same plan extends the current subscription", func(t *testing.T) {
		end := fixedNow.Add(24 * time.Hour)
		var extended time.Time
		subs := &mocks.SubscriptionRepository{
			GetActiveByUserFn: func(context.Context, string) (*db.Subscription, error) {
				return &db.Subscription{ID: "s1", PlanID: planA, EndsAt: end}, nil
			},
			ExtendFn: func(_ context.Context, id string, at time.Time) error {
				assert.Equal(t, "s1", id)
				extended = at
				return nil
			},
			CreateFn: func(context.Context, *db.Subscription) (*db.Subscription, error) {
				t.Fatal("must not create a second active subscription")
				return nil, nil
			},
		}
		pays := &mocks.PaymentRepository{GetByProviderRefFn: lookup(pending),
			MarkCompletedFn: func(context.Context, string) (bool, error) { return true, nil }}
		plans := &mocks.PlanRepository{GetByIDFn: func(context.Context, string) (*db.Plan, error) { return &db.Plan{ID: planA, DurationDays: 30}, nil }}
		svc := newSubSvc(subs, plans, &mocks.PromoRepository{}, pays, signed(true))
		_, apiErr := svc.Webhook(ctx, "flouci", core.WebhookRequest{Method: http.MethodPost, Body: []byte("{}"), Signature: "good"})
		require.Nil(t, apiErr)
		assert.Equal(t, end.AddDate(0, 0, 30), extended)
		assert.Equal(t, []string{core.EventPaymentCompleted}, eventsOf(svc))
	})
	t.Run("another plan starts now and keeps the days left of the current one", func(t *testing.T) {
		left := 12 * 24 * time.Hour
		var created []*db.Subscription
		expired := false
		subs := &mocks.SubscriptionRepository{
			GetActiveByUserFn: func(context.Context, string) (*db.Subscription, error) {
				return &db.Subscription{ID: "s1", PlanID: planB, EndsAt: fixedNow.Add(left)}, nil
			},
			ExpireActiveFn: func(context.Context, string) error { expired = true; return nil },
			ExtendFn: func(context.Context, string, time.Time) error {
				t.Fatal("another plan is not an extension of the current one")
				return nil
			},
			CreateFn: func(_ context.Context, s *db.Subscription) (*db.Subscription, error) {
				created = append(created, s)
				return s, nil
			},
		}
		pays := &mocks.PaymentRepository{GetByProviderRefFn: lookup(pending),
			MarkCompletedFn: func(context.Context, string) (bool, error) { return true, nil }}
		plans := &mocks.PlanRepository{GetByIDFn: func(context.Context, string) (*db.Plan, error) { return &db.Plan{ID: planA, DurationDays: 365}, nil }}
		svc := newSubSvc(subs, plans, &mocks.PromoRepository{}, pays, signed(true))
		_, apiErr := svc.Webhook(ctx, "flouci", core.WebhookRequest{Method: http.MethodPost, Body: []byte("{}"), Signature: "good"})
		require.Nil(t, apiErr)
		assert.True(t, expired)
		require.Len(t, created, 1)
		assert.Equal(t, planA, created[0].PlanID)
		assert.Equal(t, fixedNow, created[0].StartsAt)
		assert.Equal(t, fixedNow.AddDate(0, 0, 365).Add(left), created[0].EndsAt)
	})
	t.Run("replay is a no-op", func(t *testing.T) {
		done := *pending
		done.Status = "completed"
		raced := &mocks.PaymentRepository{GetByProviderRefFn: lookup(pending), MarkCompletedFn: func(context.Context, string) (bool, error) { return false, nil }}
		replayed := &mocks.PaymentRepository{GetByProviderRefFn: lookup(&done)}
		for name, pays := range map[string]*mocks.PaymentRepository{"already completed": replayed, "lost the race": raced} {
			var created []*db.Subscription
			svc := newSubSvc(noSub(&created), &mocks.PlanRepository{}, &mocks.PromoRepository{}, pays, signed(true))
			res, apiErr := svc.Webhook(ctx, "flouci", core.WebhookRequest{Method: http.MethodPost, Body: []byte("{}"), Signature: "good"})
			require.Nil(t, apiErr, name)
			assert.Equal(t, "ok", res.Message, name)
			assert.Empty(t, created, name)
			assert.Empty(t, eventsOf(svc), name)
		}
	})
}

func TestStopAndResumeSubscription(t *testing.T) {
	ctx := context.Background()
	ends := fixedNow.AddDate(0, 0, 20)
	active := func(context.Context, string) (*db.Subscription, error) {
		return &db.Subscription{ID: "s1", PlanID: planA, EndsAt: ends}, nil
	}
	t.Run("stopping keeps the subscription until it ends", func(t *testing.T) {
		var asked *bool
		subs := &mocks.SubscriptionRepository{GetActiveByUserFn: active, SetRenewalFn: func(_ context.Context, uid string, renews bool) (*db.Subscription, error) {
			assert.Equal(t, userID, uid)
			asked = &renews
			return &db.Subscription{ID: "s1", PlanID: planA, Status: "active", EndsAt: ends, StoppedAt: &fixedNow}, nil
		}}
		res, apiErr := newSubSvc(subs, activePlan(50), nil, nil, nil).CancelSubscription(ctx, userID)
		require.Nil(t, apiErr)
		require.NotNil(t, asked)
		assert.False(t, *asked)
		assert.False(t, res.Subscription.Renews)
		assert.Equal(t, ends, res.Subscription.EndsAt)
		assert.Equal(t, "active", res.Subscription.Status)
		assert.False(t, res.IsFree)
	})
	t.Run("resuming", func(t *testing.T) {
		subs := &mocks.SubscriptionRepository{GetActiveByUserFn: active, SetRenewalFn: func(_ context.Context, _ string, renews bool) (*db.Subscription, error) {
			assert.True(t, renews)
			return &db.Subscription{ID: "s1", PlanID: planA, Status: "active", EndsAt: ends}, nil
		}}
		res, apiErr := newSubSvc(subs, activePlan(50), nil, nil, nil).ResumeSubscription(ctx, userID)
		require.Nil(t, apiErr)
		assert.True(t, res.Subscription.Renews)
	})
	t.Run("no active subscription", func(t *testing.T) {
		subs := &mocks.SubscriptionRepository{GetActiveByUserFn: func(context.Context, string) (*db.Subscription, error) { return nil, repositories.ErrNotFound }}
		_, apiErr := newSubSvc(subs, activePlan(50), nil, nil, nil).CancelSubscription(ctx, userID)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusNotFound, apiErr.Code)
		_, apiErr = newSubSvc(subs, activePlan(50), nil, nil, nil).ResumeSubscription(ctx, userID)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusNotFound, apiErr.Code)
	})
	t.Run("the free plan has nothing to stop", func(t *testing.T) {
		subs := &mocks.SubscriptionRepository{GetActiveByUserFn: active, SetRenewalFn: func(context.Context, string, bool) (*db.Subscription, error) {
			t.Fatal("must not touch the subscription")
			return nil, nil
		}}
		_, apiErr := newSubSvc(subs, activePlan(0), nil, nil, nil).CancelSubscription(ctx, userID)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusNotFound, apiErr.Code)
	})
	t.Run("bad user id", func(t *testing.T) {
		_, apiErr := newSubSvc(nil, nil, nil, nil, nil).CancelSubscription(ctx, "x")
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	})
}

func TestMySubscriptionLapsed(t *testing.T) {
	ctx := context.Background()
	plans := &mocks.PlanRepository{GetByNameFn: func(context.Context, string) (*db.Plan, error) { return freePlan, nil }}
	none := func(context.Context, string) (*db.Subscription, error) { return nil, repositories.ErrNotFound }
	ended := fixedNow.AddDate(0, 0, -2)
	last := func(sub *db.Subscription, err error) *mocks.SubscriptionRepository {
		return &mocks.SubscriptionRepository{GetActiveByUserFn: none, LastEndedFn: func(context.Context, string) (*db.Subscription, error) { return sub, err }}
	}

	res, apiErr := newSubSvc(last(&db.Subscription{ID: "old", PlanID: planA, EndsAt: ended}, nil), plans, nil, nil, nil).MySubscription(ctx, userID)
	require.Nil(t, apiErr)
	assert.True(t, res.IsFree)
	require.NotNil(t, res.Lapsed, "ended without being stopped: the renewal is due")
	assert.Equal(t, "old", res.Lapsed.ID)
	assert.True(t, res.Lapsed.Renews)

	res, apiErr = newSubSvc(last(&db.Subscription{ID: "old", PlanID: planA, EndsAt: ended, StoppedAt: &ended}, nil), plans, nil, nil, nil).MySubscription(ctx, userID)
	require.Nil(t, apiErr)
	assert.Nil(t, res.Lapsed, "the student stopped it: nothing is asked")

	res, apiErr = newSubSvc(last(nil, repositories.ErrNotFound), plans, nil, nil, nil).MySubscription(ctx, userID)
	require.Nil(t, apiErr)
	assert.Nil(t, res.Lapsed, "never subscribed")

	_, apiErr = newSubSvc(last(nil, errors.New("db down")), plans, nil, nil, nil).MySubscription(ctx, userID)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}

func TestListPayments(t *testing.T) {
	ctx := context.Background()
	promoID, ref := "p1", "ref-1"
	no := int64(123)
	regular := int64(50000)
	done := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	end := done.AddDate(0, 0, 30)
	pays := &mocks.PaymentRepository{ListCompletedFn: func(_ context.Context, uid string, limit int) ([]db.Payment, error) {
		assert.Equal(t, userID, uid)
		assert.Equal(t, maxReceipts, limit)
		return []db.Payment{
			{ID: payID, UserID: userID, PlanID: planA, PromoCodeID: &promoID, Provider: "flouci", ProviderRef: &ref, Status: "completed",
				AmountMillimes: 30000, DiscountMillimes: 5000, RegularMillimes: &regular, CompletedAt: &done, ReceiptNo: &no, PeriodStart: &done, PeriodEnd: &end},
			{ID: "older", UserID: userID, PlanID: planA, Provider: "flouci", Status: "completed", AmountMillimes: 35000},
		}, nil
	}}
	planCalls := 0
	plans := &mocks.PlanRepository{GetByIDFn: func(context.Context, string) (*db.Plan, error) {
		planCalls++
		return &db.Plan{ID: planA, Name: "Mensuel", DurationDays: 30}, nil
	}}
	promos := &mocks.PromoRepository{GetByIDFn: func(context.Context, string) (*db.PromoCode, error) { return &db.PromoCode{Code: "ENIS2027"}, nil }}

	res, apiErr := newSubSvc(nil, plans, promos, pays, nil).ListPayments(ctx, userID)
	require.Nil(t, apiErr)
	require.Len(t, res.Items, 2)
	got := res.Items[0]
	assert.Equal(t, "2026-000123", got.ReceiptNo)
	assert.Equal(t, "Mensuel", got.PlanName)
	assert.Equal(t, 30, got.DurationDays)
	assert.Equal(t, "ENIS2027", got.PromoCode)
	assert.Equal(t, "ref-1", got.ProviderRef)
	require.NotNil(t, got.RegularMillimes)
	assert.EqualValues(t, 50000, *got.RegularMillimes)
	assert.Nil(t, res.Items[1].RegularMillimes, "a payment opened without a regular price has none")
	assert.EqualValues(t, 30000, got.AmountMillimes)
	assert.Equal(t, &end, got.PeriodEnd)
	assert.Empty(t, res.Items[1].ReceiptNo, "no number, no receipt number")
	assert.Empty(t, res.Items[1].PromoCode)
	assert.Equal(t, 1, planCalls, "one plan lookup for both payments")

	// A plan deleted since leaves the name empty instead of failing the list.
	gone := &mocks.PlanRepository{GetByIDFn: func(context.Context, string) (*db.Plan, error) { return nil, repositories.ErrNotFound }}
	res, apiErr = newSubSvc(nil, gone, promos, pays, nil).ListPayments(ctx, userID)
	require.Nil(t, apiErr)
	assert.Empty(t, res.Items[0].PlanName)

	_, apiErr = newSubSvc(nil, plans, promos, pays, nil).ListPayments(ctx, "x")
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)

	down := &mocks.PaymentRepository{ListCompletedFn: func(context.Context, string, int) ([]db.Payment, error) { return nil, errors.New("db down") }}
	_, apiErr = newSubSvc(nil, plans, promos, down, nil).ListPayments(ctx, userID)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}

func TestVerifyPayment(t *testing.T) {
	ctx := context.Background()
	ref := "ref-1"
	plans := &mocks.PlanRepository{GetByIDFn: func(context.Context, string) (*db.Plan, error) {
		return &db.Plan{ID: planA, Name: "Mensuel", DurationDays: 30}, nil
	}}
	// store is one payment row; MarkCompleted flips it like the table does.
	store := func(status string) (*mocks.PaymentRepository, *db.Payment) {
		row := &db.Payment{ID: payID, UserID: userID, PlanID: planA, Provider: core.FlouciProviderName, ProviderRef: &ref, Status: status, AmountMillimes: 35000}
		return &mocks.PaymentRepository{
			GetFn: func(_ context.Context, uid, id string) (*db.Payment, error) {
				if uid != userID || id != payID {
					return nil, repositories.ErrNotFound
				}
				c := *row
				return &c, nil
			},
			MarkCompletedFn: func(context.Context, string) (bool, error) {
				if row.Status != "pending" && row.Status != "failed" {
					return false, nil
				}
				now, no := fixedNow, int64(7)
				row.Status, row.CompletedAt, row.ReceiptNo = "completed", &now, &no
				return true, nil
			},
			MarkFailedFn: func(context.Context, string, db.Failure) (bool, error) {
				if row.Status != "pending" {
					return false, nil
				}
				row.Status = "failed"
				return true, nil
			},
			SetPeriodFn: func(_ context.Context, _ string, start, end time.Time) error {
				row.PeriodStart, row.PeriodEnd = &start, &end
				return nil
			},
		}, row
	}
	noSub := &mocks.SubscriptionRepository{
		GetActiveByUserFn: func(context.Context, string) (*db.Subscription, error) { return nil, repositories.ErrNotFound },
		CreateFn:          func(_ context.Context, s *db.Subscription) (*db.Subscription, error) { return s, nil },
	}
	gateway := func(paid bool, err error) *mocks.PaymentProvider {
		return &mocks.PaymentProvider{VerifyPaymentFn: func(_ context.Context, r string) (bool, error) {
			assert.Equal(t, "ref-1", r)
			return paid, err
		}}
	}

	t.Run("paid: completed without waiting for the webhook", func(t *testing.T) {
		pays, row := store("pending")
		svc := newSubSvc(noSub, plans, nil, pays, gateway(true, nil))
		res, apiErr := svc.VerifyPayment(ctx, userID, payID)
		require.Nil(t, apiErr)
		assert.Equal(t, "completed", res.Status)
		assert.Equal(t, "2026-000007", res.ReceiptNo)
		assert.Equal(t, fixedNow, *row.PeriodStart)
		assert.Equal(t, fixedNow.AddDate(0, 0, 30), *row.PeriodEnd)
		assert.Equal(t, []string{core.EventPaymentCompleted, core.EventSubscriptionCreated}, eventsOf(svc))

		// Asking again changes nothing and publishes nothing more.
		res, apiErr = svc.VerifyPayment(ctx, userID, payID)
		require.Nil(t, apiErr)
		assert.Equal(t, "completed", res.Status)
		assert.Len(t, eventsOf(svc), 2)
	})
	t.Run("extending the same plan: the period starts where the current one ends", func(t *testing.T) {
		pays, row := store("pending")
		curEnd := fixedNow.AddDate(0, 0, 10)
		var extended time.Time
		subs := &mocks.SubscriptionRepository{
			GetActiveByUserFn: func(context.Context, string) (*db.Subscription, error) {
				return &db.Subscription{ID: "s", PlanID: planA, EndsAt: curEnd}, nil
			},
			ExtendFn: func(_ context.Context, _ string, end time.Time) error { extended = end; return nil },
		}
		_, apiErr := newSubSvc(subs, plans, nil, pays, gateway(true, nil)).VerifyPayment(ctx, userID, payID)
		require.Nil(t, apiErr)
		assert.Equal(t, curEnd.AddDate(0, 0, 30), extended)
		assert.Equal(t, curEnd, *row.PeriodStart)
		assert.Equal(t, extended, *row.PeriodEnd)
	})
	t.Run("not paid yet or gateway down: still pending", func(t *testing.T) {
		for _, g := range []*mocks.PaymentProvider{gateway(false, nil), gateway(false, core.ErrProviderUnavailable)} {
			pays, row := store("pending")
			res, apiErr := newSubSvc(noSub, plans, nil, pays, g).VerifyPayment(ctx, userID, payID)
			require.Nil(t, apiErr)
			assert.Equal(t, "pending", res.Status)
			assert.Equal(t, "pending", row.Status)
			assert.Empty(t, res.ReceiptNo)
		}
	})
	t.Run("failed payment the gateway does not report paid stays failed, no event", func(t *testing.T) {
		pays, _ := store("failed")
		svc := newSubSvc(noSub, plans, nil, pays, gateway(false, nil))
		res, apiErr := svc.VerifyPayment(ctx, userID, payID)
		require.Nil(t, apiErr)
		assert.Equal(t, "failed", res.Status)
		assert.Empty(t, eventsOf(svc))
	})
	t.Run("late paid answer completes a failed payment", func(t *testing.T) {
		pays, row := store("failed")
		svc := newSubSvc(noSub, plans, nil, pays, gateway(true, nil))
		res, apiErr := svc.VerifyPayment(ctx, userID, payID)
		require.Nil(t, apiErr)
		assert.Equal(t, "completed", res.Status)
		assert.Equal(t, "completed", row.Status)
		assert.Equal(t, []string{core.EventPaymentCompleted, core.EventSubscriptionCreated}, eventsOf(svc))
	})
	inspect := func(info core.PaymentInfo, err error) *mocks.PaymentProvider {
		return &mocks.PaymentProvider{InspectFn: func(_ context.Context, r string) (core.PaymentInfo, error) {
			assert.Equal(t, "ref-1", r)
			return info, err
		}}
	}
	t.Run("gateway says failed: failed once with the decline, whatever the browser says", func(t *testing.T) {
		pays, row := store("pending")
		var got db.Failure
		mark := pays.MarkFailedFn
		pays.MarkFailedFn = func(c context.Context, id string, f db.Failure) (bool, error) { got = f; return mark(c, id, f) }
		svc := newSubSvc(noSub, plans, nil, pays, inspect(core.PaymentInfo{State: core.StateFailed, Method: "card", Code: "140", Detail: "Rejected Authorization - Invalid CCV2 [140: processing.error.140]"}, nil))
		res, apiErr := svc.VerifyPayment(ctx, userID, payID)
		require.Nil(t, apiErr)
		assert.Equal(t, "failed", res.Status)
		assert.Equal(t, "failed", row.Status)
		assert.Equal(t, db.Failure{Stage: "return_failed", Reason: "declined", Method: "card", Code: "140", Detail: "Rejected Authorization - Invalid CCV2 [140: processing.error.140]"}, got)
		assert.Equal(t, []string{core.EventPaymentFailed}, eventsOf(svc))
		p := svc.events.(*mocks.Publisher).Payloads[0].(map[string]any)
		assert.Equal(t, "flouci", p["provider"])
		assert.Equal(t, int64(35000), p["amount_millimes"])
		assert.Equal(t, "card", p["method"])
		assert.Equal(t, "140", p["code"])
		assert.NotContains(t, p, "detail", "the decline text is never published")

		// Asking again publishes nothing more.
		_, apiErr = svc.VerifyPayment(ctx, userID, payID)
		require.Nil(t, apiErr)
		assert.Len(t, eventsOf(svc), 1)
	})
	t.Run("gateway says expired: abandoned", func(t *testing.T) {
		pays, row := store("pending")
		var got db.Failure
		mark := pays.MarkFailedFn
		pays.MarkFailedFn = func(c context.Context, id string, f db.Failure) (bool, error) { got = f; return mark(c, id, f) }
		svc := newSubSvc(noSub, plans, nil, pays, inspect(core.PaymentInfo{State: core.StateExpired}, nil))
		res, apiErr := svc.VerifyPayment(ctx, userID, payID)
		require.Nil(t, apiErr)
		assert.Equal(t, "failed", res.Status)
		assert.Equal(t, "failed", row.Status)
		assert.Equal(t, db.Failure{Stage: "pending_timeout", Reason: "abandoned"}, got)
		assert.Equal(t, []string{core.EventPaymentFailed}, eventsOf(svc))
	})
	t.Run("gateway says pending or is down: stays pending", func(t *testing.T) {
		for _, g := range []*mocks.PaymentProvider{inspect(core.PaymentInfo{State: core.StatePending}, nil), inspect(core.PaymentInfo{}, core.ErrProviderUnavailable)} {
			pays, row := store("pending")
			svc := newSubSvc(noSub, plans, nil, pays, g)
			res, apiErr := svc.VerifyPayment(ctx, userID, payID)
			require.Nil(t, apiErr)
			assert.Equal(t, "pending", res.Status)
			assert.Equal(t, "pending", row.Status)
			assert.Empty(t, eventsOf(svc))
		}
	})
	t.Run("mark failed error: payment stays as it was, no event", func(t *testing.T) {
		pays, _ := store("pending")
		pays.MarkFailedFn = func(context.Context, string, db.Failure) (bool, error) { return false, errors.New("db down") }
		svc := newSubSvc(noSub, plans, nil, pays, inspect(core.PaymentInfo{State: core.StateFailed}, nil))
		res, apiErr := svc.VerifyPayment(ctx, userID, payID)
		require.Nil(t, apiErr)
		assert.Equal(t, "pending", res.Status)
		assert.Empty(t, eventsOf(svc))
	})
	t.Run("late paid answer on a payment marked failed completes it", func(t *testing.T) {
		pays, row := store("failed")
		svc := newSubSvc(noSub, plans, nil, pays, inspect(core.PaymentInfo{State: core.StatePaid}, nil))
		res, apiErr := svc.VerifyPayment(ctx, userID, payID)
		require.Nil(t, apiErr)
		assert.Equal(t, "completed", res.Status)
		assert.Equal(t, "completed", row.Status)
	})
	t.Run("someone else's payment, bad ids", func(t *testing.T) {
		pays, _ := store("pending")
		svc := newSubSvc(noSub, plans, nil, pays, gateway(true, nil))
		_, apiErr := svc.VerifyPayment(ctx, "11111111-2222-3333-4444-555555555555", payID)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusNotFound, apiErr.Code)
		_, apiErr = svc.VerifyPayment(ctx, userID, "nope")
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
		_, apiErr = svc.VerifyPayment(ctx, "x", payID)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	})
}

func TestCheckoutKeepsRegularPrice(t *testing.T) {
	regular := 50.0
	plans := &mocks.PlanRepository{GetByIDFn: func(context.Context, string) (*db.Plan, error) {
		return &db.Plan{ID: planA, Name: "Mensuel", Price: 35, RegularPrice: &regular, DurationDays: 30, Active: true}, nil
	}}
	var saved *db.Payment
	pays := &mocks.PaymentRepository{CreateFn: func(_ context.Context, p *db.Payment) (*db.Payment, error) {
		saved = p
		c := *p
		c.ID = payID
		return &c, nil
	}}
	prov := &mocks.PaymentProvider{CreateCheckoutFn: func(_ context.Context, req core.CheckoutRequest) (core.CheckoutResult, error) {
		assert.EqualValues(t, 35000, req.AmountMillimes, "the price charged is the plan's price, never the regular one")
		return core.CheckoutResult{Ref: "ref-1", URL: "https://pay.example/ref-1"}, nil
	}}
	_, apiErr := newSubSvc(&mocks.SubscriptionRepository{}, plans, &mocks.PromoRepository{}, pays, prov).Checkout(context.Background(), userID, api.CheckoutRequest{PlanID: planA})
	require.Nil(t, apiErr)
	require.NotNil(t, saved.RegularMillimes)
	assert.EqualValues(t, 50000, *saved.RegularMillimes)
}

// During a sale the checkout charges the price of the sale, and the payment keeps the usual price and the name
// of the sale for the receipt.
func TestCheckoutInASale(t *testing.T) {
	raw := &mocks.PlanRepository{GetByIDFn: func(context.Context, string) (*db.Plan, error) {
		return &db.Plan{ID: planA, Name: "Mensuel", Price: 50, DurationDays: 30, Active: true}, nil
	}}
	now := time.Date(2027, 2, 10, 9, 0, 0, 0, time.UTC)
	sales := &mocks.SaleRepository{Sales: []db.Sale{{ID: "s1", Name: "Rentrée", Percent: 30,
		StartsOn: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), EndsOn: time.Date(2027, 2, 15, 0, 0, 0, 0, time.UTC)}}}
	var saved *db.Payment
	pays := &mocks.PaymentRepository{CreateFn: func(_ context.Context, p *db.Payment) (*db.Payment, error) {
		saved = p
		c := *p
		c.ID = payID
		return &c, nil
	}}
	var charged int64
	prov := &mocks.PaymentProvider{CreateCheckoutFn: func(_ context.Context, req core.CheckoutRequest) (core.CheckoutResult, error) {
		charged = req.AmountMillimes
		return core.CheckoutResult{Ref: "ref-1", URL: "https://pay.example/ref-1"}, nil
	}}
	svc := newSubSvc(&mocks.SubscriptionRepository{}, raw, &mocks.PromoRepository{}, pays, prov)
	svc.plans = PricedPlans(raw, sales, func() time.Time { return now })
	_, apiErr := svc.Checkout(context.Background(), userID, api.CheckoutRequest{PlanID: planA})
	require.Nil(t, apiErr)
	assert.EqualValues(t, 35000, charged)
	assert.EqualValues(t, 35000, saved.AmountMillimes)
	require.NotNil(t, saved.RegularMillimes)
	assert.EqualValues(t, 50000, *saved.RegularMillimes)
	assert.Equal(t, "Rentrée", saved.SaleName)

	// A code typed during the sale is refused: nothing is opened.
	before := charged
	_, apiErr = svc.Checkout(context.Background(), userID, api.CheckoutRequest{PlanID: planA, PromoCode: "ENIS2027"})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	assert.EqualError(t, apiErr.Error, reasonDuringSale)
	assert.Equal(t, before, charged)

	// The day after the sale: the usual price, and nothing about a sale on the payment.
	now = time.Date(2027, 2, 16, 9, 0, 0, 0, time.UTC)
	_, apiErr = svc.Checkout(context.Background(), userID, api.CheckoutRequest{PlanID: planA})
	require.Nil(t, apiErr)
	assert.EqualValues(t, 50000, charged)
	assert.Nil(t, saved.RegularMillimes)
	assert.Empty(t, saved.SaleName)
}

// The event carries what the receipt says, so the email about it needs no second lookup.
func TestPaymentCompletedEventCarriesTheReceipt(t *testing.T) {
	no := int64(123)
	done := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	end := done.AddDate(0, 0, 30)
	pending := &db.Payment{ID: payID, UserID: userID, PlanID: planA, Provider: "flouci", Status: "pending", AmountMillimes: 30000}
	plans := &mocks.PlanRepository{GetByIDFn: func(context.Context, string) (*db.Plan, error) {
		return &db.Plan{ID: planA, Name: "Mensuel", DurationDays: 30}, nil
	}}

	t.Run("with the completed payment", func(t *testing.T) {
		pays := &mocks.PaymentRepository{GetFn: func(_ context.Context, uid, id string) (*db.Payment, error) {
			assert.Equal(t, userID, uid)
			assert.Equal(t, payID, id)
			c := *pending
			c.Status, c.CompletedAt, c.ReceiptNo, c.PeriodStart, c.PeriodEnd = "completed", &done, &no, &done, &end
			return &c, nil
		}}
		svc := newSubSvc(nil, plans, &mocks.PromoRepository{}, pays, nil)
		svc.publish(context.Background(), pending, true)

		assert.Equal(t, []string{core.EventPaymentCompleted, core.EventSubscriptionCreated}, eventsOf(svc))
		payload := svc.events.(*mocks.Publisher).Payloads[0].(map[string]any)
		assert.Equal(t, userID, payload["user_id"])
		assert.EqualValues(t, 30000, payload["amount_millimes"])
		assert.Equal(t, "2026-000123", payload["receipt_no"])
		assert.Equal(t, "Mensuel", payload["plan_name"])
		assert.Equal(t, 30, payload["duration_days"])
		assert.Equal(t, "2026-11-23T10:00:00Z", payload["period_start"])
		assert.Equal(t, "2026-12-23T10:00:00Z", payload["period_end"])
	})
	t.Run("the event still goes when the payment cannot be read again", func(t *testing.T) {
		pays := &mocks.PaymentRepository{GetFn: func(context.Context, string, string) (*db.Payment, error) {
			return nil, errors.New("database down")
		}}
		svc := newSubSvc(nil, plans, &mocks.PromoRepository{}, pays, nil)
		svc.publish(context.Background(), pending, false)

		assert.Equal(t, []string{core.EventPaymentCompleted}, eventsOf(svc))
		payload := svc.events.(*mocks.Publisher).Payloads[0].(map[string]any)
		assert.Equal(t, payID, payload["payment_id"])
		assert.NotContains(t, payload, "receipt_no")
	})
}

func TestSendRenewalReminders(t *testing.T) {
	ends := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	claim := func(_ context.Context, stage string, window time.Duration, limit int) ([]db.RenewalReminder, error) {
		assert.Equal(t, 7*24*time.Hour, window, "the same 7 days as the banner of the app")
		assert.Equal(t, reminderBatch, limit)
		switch stage {
		case db.ReminderDue:
			return []db.RenewalReminder{
				{SubscriptionID: "s1", UserID: userID, PlanID: planA, PlanName: "Mensuel", PlanPrice: 35, EndsAt: ends},
				{SubscriptionID: "s2", UserID: "u2", PlanID: planA, PlanName: "Mensuel", PlanPrice: 35, EndsAt: ends},
			}, nil
		case db.ReminderLapsed:
			return []db.RenewalReminder{{SubscriptionID: "s3", UserID: "u3", PlanID: planA, PlanName: "Mensuel", PlanPrice: 35, EndsAt: ends.AddDate(0, -1, 0)}}, nil
		}
		t.Fatalf("unexpected stage %q", stage)
		return nil, nil
	}

	t.Run("one event per subscription, saying what the reminder needs", func(t *testing.T) {
		svc := newSubSvc(&mocks.SubscriptionRepository{ClaimRemindersFn: claim}, nil, nil, nil, nil)
		res, apiErr := svc.SendRenewalReminders(context.Background())
		require.Nil(t, apiErr)
		assert.Equal(t, &api.RenewalRemindersResponse{Due: 2, Lapsed: 1}, res)

		pub := svc.events.(*mocks.Publisher)
		assert.Equal(t, []string{core.EventSubscriptionRenewalDue, core.EventSubscriptionRenewalDue, core.EventSubscriptionRenewalDue}, pub.Events)
		first := pub.Payloads[0].(map[string]any)
		assert.Equal(t, map[string]any{
			"user_id": userID, "subscription_id": "s1", "plan_id": planA, "plan_name": "Mensuel",
			"price_millimes": int64(35000), "ends_at": "2026-12-24T09:00:00Z", "stage": "due",
		}, first)
		assert.Equal(t, "lapsed", pub.Payloads[2].(map[string]any)["stage"])
	})

	t.Run("a reminder that could not be raised is given back", func(t *testing.T) {
		var released []string
		repo := &mocks.SubscriptionRepository{ClaimRemindersFn: claim, ReleaseReminderFn: func(_ context.Context, id, stage string) error {
			released = append(released, id+":"+stage)
			return nil
		}}
		svc := newSubSvc(repo, nil, nil, nil, nil)
		svc.events.(*mocks.Publisher).Fail = func(_ string, payload any) error {
			if payload.(map[string]any)["subscription_id"] == "s2" {
				return errors.New("rabbitmq: broker unreachable")
			}
			return nil
		}
		res, apiErr := svc.SendRenewalReminders(context.Background())
		require.Nil(t, apiErr)
		assert.Equal(t, &api.RenewalRemindersResponse{Due: 1, Lapsed: 1, Failed: 1}, res)
		assert.Equal(t, []string{"s2:due"}, released)
	})

	t.Run("nothing to remind", func(t *testing.T) {
		svc := newSubSvc(&mocks.SubscriptionRepository{}, nil, nil, nil, nil)
		res, apiErr := svc.SendRenewalReminders(context.Background())
		require.Nil(t, apiErr)
		assert.Equal(t, &api.RenewalRemindersResponse{}, res)
		assert.Empty(t, eventsOf(svc))
	})

	t.Run("database down", func(t *testing.T) {
		repo := &mocks.SubscriptionRepository{ClaimRemindersFn: func(context.Context, string, time.Duration, int) ([]db.RenewalReminder, error) {
			return nil, errors.New("database down")
		}}
		_, apiErr := newSubSvc(repo, nil, nil, nil, nil).SendRenewalReminders(context.Background())
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
	})
}

func TestExpirePendingPayments(t *testing.T) {
	ctx := context.Background()
	ref := func(s string) *string { return &s }
	stale := func(id, r string, age time.Duration) db.Payment {
		return db.Payment{ID: id, UserID: userID, PlanID: planA, Provider: core.FlouciProviderName, ProviderRef: ref(r), Status: "pending",
			AmountMillimes: 35000, CreatedAt: fixedNow.Add(-age)}
	}
	plans := &mocks.PlanRepository{GetByIDFn: func(context.Context, string) (*db.Plan, error) {
		return &db.Plan{ID: planA, Name: "Mensuel", DurationDays: 30}, nil
	}}
	noSub := &mocks.SubscriptionRepository{
		GetActiveByUserFn: func(context.Context, string) (*db.Subscription, error) { return nil, repositories.ErrNotFound },
		CreateFn:          func(_ context.Context, s *db.Subscription) (*db.Subscription, error) { return s, nil },
	}
	t.Run("each payment is settled by what the gateway says", func(t *testing.T) {
		var gotOlder time.Duration
		var gotLimit int
		marked := map[string]db.Failure{}
		var completed []string
		pays := &mocks.PaymentRepository{
			ListStalePendingFn: func(_ context.Context, older time.Duration, limit int) ([]db.Payment, error) {
				gotOlder, gotLimit = older, limit
				return []db.Payment{
					stale("paid", "r-paid", 2*time.Hour), stale("declined", "r-declined", 2*time.Hour), stale("expired", "r-expired", 2*time.Hour),
					stale("waiting", "r-waiting", 2*time.Hour), stale("old", "r-old", 25*time.Hour), stale("down", "r-down", 2*time.Hour),
					{ID: "noref", UserID: userID, PlanID: planA, Provider: core.FlouciProviderName, Status: "pending", CreatedAt: fixedNow.Add(-2 * time.Hour)},
				}, nil
			},
			MarkCompletedFn: func(_ context.Context, id string) (bool, error) { completed = append(completed, id); return true, nil },
			MarkFailedFn:    func(_ context.Context, id string, f db.Failure) (bool, error) { marked[id] = f; return true, nil },
			GetFn:           func(context.Context, string, string) (*db.Payment, error) { return nil, repositories.ErrNotFound },
		}
		prov := &mocks.PaymentProvider{InspectFn: func(_ context.Context, r string) (core.PaymentInfo, error) {
			switch r {
			case "r-paid":
				return core.PaymentInfo{State: core.StatePaid}, nil
			case "r-declined":
				return core.PaymentInfo{State: core.StateFailed, Method: "card", Code: "140", Detail: "Rejected [140: x]"}, nil
			case "r-expired":
				return core.PaymentInfo{State: core.StateExpired}, nil
			case "r-down":
				return core.PaymentInfo{}, errors.New("gateway down")
			}
			return core.PaymentInfo{State: core.StatePending}, nil
		}}
		svc := newSubSvc(noSub, plans, nil, pays, prov)
		res, apiErr := svc.ExpirePendingPayments(ctx)
		require.Nil(t, apiErr)
		assert.Equal(t, &api.ExpirePendingResponse{Failed: 1, Abandoned: 3, Completed: 1}, res)
		assert.Equal(t, time.Hour, gotOlder)
		assert.Equal(t, 200, gotLimit)
		assert.Equal(t, []string{"paid"}, completed)
		assert.Equal(t, db.Failure{Stage: "pending_timeout", Reason: "declined", Method: "card", Code: "140", Detail: "Rejected [140: x]"}, marked["declined"])
		assert.Equal(t, db.Failure{Stage: "pending_timeout", Reason: "abandoned"}, marked["expired"])
		assert.Equal(t, db.Failure{Stage: "pending_timeout", Reason: "abandoned"}, marked["old"], "pending for over a day")
		assert.Equal(t, db.Failure{Stage: "pending_timeout", Reason: "abandoned"}, marked["noref"], "no gateway reference")
		assert.NotContains(t, marked, "waiting")
		assert.NotContains(t, marked, "down", "gateway error: tried again next sweep")
		names := eventsOf(svc)
		assert.Equal(t, 1, countOf(names, core.EventPaymentCompleted))
		assert.Equal(t, 4, countOf(names, core.EventPaymentFailed))
	})
	t.Run("a row another call already flipped is not counted or published", func(t *testing.T) {
		pays := &mocks.PaymentRepository{
			ListStalePendingFn: func(context.Context, time.Duration, int) ([]db.Payment, error) {
				return []db.Payment{stale("p1", "r1", 2*time.Hour)}, nil
			},
			MarkFailedFn: func(context.Context, string, db.Failure) (bool, error) { return false, nil },
		}
		prov := &mocks.PaymentProvider{InspectFn: func(context.Context, string) (core.PaymentInfo, error) {
			return core.PaymentInfo{State: core.StateFailed}, nil
		}}
		svc := newSubSvc(noSub, plans, nil, pays, prov)
		res, apiErr := svc.ExpirePendingPayments(ctx)
		require.Nil(t, apiErr)
		assert.Equal(t, &api.ExpirePendingResponse{}, res)
		assert.Empty(t, eventsOf(svc))
	})
	t.Run("nothing stale", func(t *testing.T) {
		svc := newSubSvc(noSub, plans, nil, &mocks.PaymentRepository{}, nil)
		res, apiErr := svc.ExpirePendingPayments(ctx)
		require.Nil(t, apiErr)
		assert.Equal(t, &api.ExpirePendingResponse{}, res)
		assert.Empty(t, eventsOf(svc))
	})
	t.Run("repository error", func(t *testing.T) {
		pays := &mocks.PaymentRepository{ListStalePendingFn: func(context.Context, time.Duration, int) ([]db.Payment, error) {
			return nil, errors.New("db down")
		}}
		svc := newSubSvc(noSub, plans, nil, pays, nil)
		_, apiErr := svc.ExpirePendingPayments(ctx)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
		assert.Empty(t, eventsOf(svc))
	})
}

func countOf(names []string, want string) int {
	n := 0
	for _, s := range names {
		if s == want {
			n++
		}
	}
	return n
}

func TestListActive(t *testing.T) {
	ctx := context.Background()
	t.Run("maps rows, granted stays false", func(t *testing.T) {
		repo := &mocks.SubscriptionRepository{ListActiveFn: func(context.Context) ([]db.ActiveSubscriber, error) {
			return []db.ActiveSubscriber{{UserID: "u1", PlanID: "p1", PlanName: "Mensuel", EndsAt: fixedNow}, {UserID: "u2", PlanID: "p2", PlanName: "Annuel", EndsAt: fixedNow}}, nil
		}}
		res, apiErr := newSubSvc(repo, &mocks.PlanRepository{}, nil, &mocks.PaymentRepository{}, nil).ListActive(ctx)
		require.Nil(t, apiErr)
		assert.Equal(t, 2, res.Total)
		assert.Equal(t, []api.ActiveSubscriberItem{
			{UserID: "u1", PlanID: "p1", PlanName: "Mensuel", EndsAt: fixedNow},
			{UserID: "u2", PlanID: "p2", PlanName: "Annuel", EndsAt: fixedNow},
		}, res.Items)
	})
	t.Run("nobody: empty list, not null", func(t *testing.T) {
		res, apiErr := newSubSvc(&mocks.SubscriptionRepository{}, &mocks.PlanRepository{}, nil, &mocks.PaymentRepository{}, nil).ListActive(ctx)
		require.Nil(t, apiErr)
		assert.NotNil(t, res.Items)
		assert.Zero(t, res.Total)
	})
	t.Run("repository error", func(t *testing.T) {
		repo := &mocks.SubscriptionRepository{ListActiveFn: func(context.Context) ([]db.ActiveSubscriber, error) { return nil, errors.New("db down") }}
		_, apiErr := newSubSvc(repo, &mocks.PlanRepository{}, nil, &mocks.PaymentRepository{}, nil).ListActive(ctx)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
	})
}

func TestListFailures(t *testing.T) {
	ctx := context.Background()
	today := fixedNow.UTC().Truncate(24 * time.Hour)
	var gotFrom, gotTo time.Time
	var gotKind string
	var gotLimit int
	pays := &mocks.PaymentRepository{ListFailuresFn: func(_ context.Context, from, to time.Time, kind string, limit int) ([]db.PaymentFailureRow, int, error) {
		gotFrom, gotTo, gotKind, gotLimit = from, to, kind, limit
		return []db.PaymentFailureRow{{ID: "p1", UserID: userID, PlanName: "Mensuel", AmountMillimes: 35000, Status: "failed",
			Provider: "flouci", ProviderRef: "fl-1", Stage: "return_failed", Reason: "declined", Method: "card", Code: "140", Detail: "Rejected", CreatedAt: fixedNow}}, 12, nil
	}}
	svc := newSubSvc(&mocks.SubscriptionRepository{}, &mocks.PlanRepository{}, nil, pays, nil)

	t.Run("defaults: last 30 days, failed, 100", func(t *testing.T) {
		res, apiErr := svc.ListFailures(ctx, api.PaymentFailuresQuery{})
		require.Nil(t, apiErr)
		assert.Equal(t, today.AddDate(0, 0, -29), gotFrom)
		assert.Equal(t, today.AddDate(0, 0, 1), gotTo, "the end day is included")
		assert.Equal(t, "failed", gotKind)
		assert.Equal(t, 100, gotLimit)
		assert.Equal(t, 12, res.Total)
		require.Len(t, res.Items, 1)
		assert.Equal(t, api.PaymentFailureItem{ID: "p1", UserID: userID, PlanName: "Mensuel", AmountMillimes: 35000, Status: "failed",
			Provider: "flouci", ProviderRef: "fl-1", Stage: "return_failed", Reason: "declined", Method: "card", Code: "140", Detail: "Rejected", CreatedAt: fixedNow}, res.Items[0])
	})
	t.Run("explicit period, kind and limit (capped at 500)", func(t *testing.T) {
		_, apiErr := svc.ListFailures(ctx, api.PaymentFailuresQuery{From: "2026-01-01", To: "2026-01-31", Kind: "abandoned", Limit: "9999"})
		require.Nil(t, apiErr)
		assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), gotFrom)
		assert.Equal(t, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), gotTo)
		assert.Equal(t, "abandoned", gotKind)
		assert.Equal(t, 500, gotLimit)
		_, apiErr = svc.ListFailures(ctx, api.PaymentFailuresQuery{Kind: "all"})
		require.Nil(t, apiErr)
		assert.Equal(t, "all", gotKind)
	})
	t.Run("only to: 30 days ending there; 366 days is the longest", func(t *testing.T) {
		_, apiErr := svc.ListFailures(ctx, api.PaymentFailuresQuery{To: "2026-03-31"})
		require.Nil(t, apiErr)
		assert.Equal(t, time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC), gotFrom)
		_, apiErr = svc.ListFailures(ctx, api.PaymentFailuresQuery{From: "2025-01-01", To: "2026-01-01"})
		require.Nil(t, apiErr, "366 days")
		_, apiErr = svc.ListFailures(ctx, api.PaymentFailuresQuery{From: "2024-12-31", To: "2026-01-01"})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	})
	t.Run("bad input is a 400 and never reaches the repository", func(t *testing.T) {
		for _, q := range []api.PaymentFailuresQuery{
			{From: "01/01/2026"}, {To: "nope"}, {From: "2026-02-01", To: "2026-01-01"}, {Kind: "other"}, {Limit: "0"}, {Limit: "-3"}, {Limit: "x"},
		} {
			calls := 0
			p := &mocks.PaymentRepository{ListFailuresFn: func(context.Context, time.Time, time.Time, string, int) ([]db.PaymentFailureRow, int, error) {
				calls++
				return nil, 0, nil
			}}
			_, apiErr := newSubSvc(&mocks.SubscriptionRepository{}, &mocks.PlanRepository{}, nil, p, nil).ListFailures(ctx, q)
			require.NotNil(t, apiErr, "%+v", q)
			assert.Equal(t, http.StatusBadRequest, apiErr.Code)
			assert.Zero(t, calls)
		}
	})
	t.Run("no rows: empty list, not null", func(t *testing.T) {
		res, apiErr := newSubSvc(&mocks.SubscriptionRepository{}, &mocks.PlanRepository{}, nil, &mocks.PaymentRepository{}, nil).ListFailures(ctx, api.PaymentFailuresQuery{})
		require.Nil(t, apiErr)
		assert.NotNil(t, res.Items)
		assert.Zero(t, res.Total)
	})
	t.Run("repository error", func(t *testing.T) {
		p := &mocks.PaymentRepository{ListFailuresFn: func(context.Context, time.Time, time.Time, string, int) ([]db.PaymentFailureRow, int, error) {
			return nil, 0, errors.New("db down")
		}}
		_, apiErr := newSubSvc(&mocks.SubscriptionRepository{}, &mocks.PlanRepository{}, nil, p, nil).ListFailures(ctx, api.PaymentFailuresQuery{})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
	})
}
