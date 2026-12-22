//go:build integration

package repositories

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"9itchi-payments-api/models/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newPromo(code string, usageLimit int, planIDs []string) *db.PromoCode {
	if planIDs == nil {
		planIDs = []string{}
	}
	now := time.Now()
	return &db.PromoCode{Code: code, Type: "percentage", Value: 10, ValidFrom: now.Add(-time.Hour),
		ValidUntil: now.Add(time.Hour), UsageLimit: usageLimit, PlanIDs: planIDs}
}

func TestPlanRepository(t *testing.T) {
	store := newTestStore(t)
	repo := NewPlanRepository(store)
	ctx := context.Background()

	free, err := repo.GetByName(ctx, "Free")
	require.NoError(t, err)
	assert.Equal(t, 0.0, free.Price)
	assert.Equal(t, 36500, free.DurationDays)
	assert.Equal(t, map[string]int{"emails_per_month": 0, "resumes": 1, "cv_downloads": 0, "cv_edit": 0, "cv_unbranded": 0, "cv_word": 0, "ats_contact": 0, "ats_summary": 0,
		"ats_experience": 0, "ats_education": 0, "ats_skills": 0, "ats_layout": 0, "ats_file": 0, "free_applications": 0,
		"ai_drafts_per_month": 0, "ai_rewrites_per_month": 0, "ai_matches_per_month": 0,
		"recruiter_searches_per_day": 0, "ai_scores_per_day": 0,
		"app_resumes": 0, "app_books": 0, "app_applications": 0, "app_outreach": 0, "app_alerts": 0}, free.Quotas,
		"without a subscription: only reading offers, every quota at 0")

	assert.Equal(t, "Découverte", free.Details["fr"].Label)
	assert.Equal(t, "To start your PFE search", free.Details["en"].Tagline)
	assert.Equal(t, "اكتشاف", free.Details["ar"].Label)
	for _, l := range []string{"fr", "en", "ar"} {
		assert.Len(t, free.Details[l].Features, 2, l)
		assert.NotEmpty(t, free.Details[l].Tagline, l)
	}
	assert.Equal(t, "Alerts on new offers", free.Details["en"].Features[1])

	pro, err := repo.Create(ctx, &db.Plan{Name: "Pro", Price: 9.99, DurationDays: 30, Quotas: map[string]int{"resumes": 10}, Active: true})
	require.NoError(t, err)
	assert.Len(t, pro.ID, 36)
	assert.InDelta(t, 9.99, pro.Price, 0.001)

	_, err = repo.Create(ctx, &db.Plan{Name: "Pro", Price: 1, DurationDays: 1, Quotas: map[string]int{}, Active: true})
	assert.ErrorIs(t, err, ErrConflict)

	_, err = repo.Create(ctx, &db.Plan{Name: "Bad", Price: -1, DurationDays: 1, Quotas: map[string]int{}})
	assert.Error(t, err, "CHECK price >= 0")
	_, err = repo.Create(ctx, &db.Plan{Name: "Bad", Price: 1, DurationDays: 0, Quotas: map[string]int{}})
	assert.Error(t, err, "CHECK duration_days > 0")

	updated, err := repo.Update(ctx, pro.ID, &db.Plan{Name: "Pro", Price: 12, DurationDays: 60, Quotas: map[string]int{"resumes": 20}, Active: true})
	require.NoError(t, err)
	assert.Equal(t, 60, updated.DurationDays)
	assert.Equal(t, 20, updated.Quotas["resumes"])
	assert.False(t, updated.UpdatedAt.Before(pro.UpdatedAt))

	_, err = repo.Update(ctx, "00000000-0000-0000-0000-000000000000", &db.Plan{Name: "X", DurationDays: 1, Quotas: map[string]int{}})
	assert.ErrorIs(t, err, ErrNotFound)

	assert.Nil(t, updated.RegularPrice)
	regular := 50.0
	withRegular, err := repo.Update(ctx, pro.ID, &db.Plan{Name: "Pro", Price: 35, RegularPrice: &regular, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)
	require.NotNil(t, withRegular.RegularPrice)
	assert.InDelta(t, 50, *withRegular.RegularPrice, 0.001)
	low := 35.0
	_, err = repo.Update(ctx, pro.ID, &db.Plan{Name: "Pro", Price: 35, RegularPrice: &low, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	assert.Error(t, err, "CHECK regular_price > price")

	// Details survive a create/update/read round trip; none stored comes back as an empty (non-nil) map.
	assert.NotNil(t, pro.Details)
	assert.Empty(t, pro.Details)
	withDetails, err := repo.Update(ctx, pro.ID, &db.Plan{Name: "Pro", Price: 35, DurationDays: 30, Quotas: map[string]int{}, Active: true,
		Details: db.PlanDetails{"fr": {Label: "Pro", Tagline: "Tout", Features: []string{"a", "b"}}}})
	require.NoError(t, err)
	assert.Equal(t, db.PlanDetails{"fr": {Label: "Pro", Tagline: "Tout", Features: []string{"a", "b"}}}, withDetails.Details)
	read, err := repo.GetByID(ctx, pro.ID)
	require.NoError(t, err)
	assert.Equal(t, withDetails.Details, read.Details)

	off, err := repo.Deactivate(ctx, pro.ID)
	require.NoError(t, err)
	assert.False(t, off.Active)

	active, err := repo.List(ctx, true)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, "Free", active[0].Name)

	all, err := repo.List(ctx, false)
	require.NoError(t, err)
	assert.Len(t, all, 2)

	_, err = repo.GetByID(ctx, "00000000-0000-0000-0000-000000000000")
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestPromoRepositoryCRUD(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	repo := NewPromoRepository(store)
	ctx := context.Background()

	free, err := plans.GetByName(ctx, "Free")
	require.NoError(t, err)

	p, err := repo.Create(ctx, newPromo("WELCOME", 0, []string{free.ID}))
	require.NoError(t, err)
	assert.Equal(t, []string{free.ID}, p.PlanIDs)
	assert.Equal(t, 0, p.UsedCount)

	all, err := repo.Create(ctx, newPromo("ALLPLANS", 5, nil))
	require.NoError(t, err)
	assert.Empty(t, all.PlanIDs)

	_, err = repo.Create(ctx, newPromo("WELCOME", 0, nil))
	assert.ErrorIs(t, err, ErrConflict)

	lower := newPromo("lower", 0, nil)
	_, err = repo.Create(ctx, lower)
	assert.Error(t, err, "CHECK code stored upper-case")

	over := newPromo("OVER", 0, nil)
	over.Value = 101
	_, err = repo.Create(ctx, over)
	assert.Error(t, err, "CHECK percentage <= 100")

	fixedBig := newPromo("FIXEDBIG", 0, nil)
	fixedBig.Type, fixedBig.Value = "fixed", 500
	_, err = repo.Create(ctx, fixedBig)
	assert.NoError(t, err, "fixed amount may exceed 100")

	badDates := newPromo("DATES", 0, nil)
	badDates.ValidFrom, badDates.ValidUntil = badDates.ValidUntil, badDates.ValidFrom
	_, err = repo.Create(ctx, badDates)
	assert.Error(t, err, "CHECK valid_from < valid_until")

	badType := newPromo("TYPE", 0, nil)
	badType.Type = "weird"
	_, err = repo.Create(ctx, badType)
	assert.Error(t, err, "CHECK type")

	got, err := repo.GetByCode(ctx, "WELCOME")
	require.NoError(t, err)
	assert.Equal(t, p.ID, got.ID)
	_, err = repo.GetByCode(ctx, "NOPE")
	assert.ErrorIs(t, err, ErrNotFound)

	upd := newPromo("WELCOME2", 3, nil)
	upd.Value = 25
	out, err := repo.Update(ctx, p.ID, upd)
	require.NoError(t, err)
	assert.Equal(t, "WELCOME2", out.Code)
	assert.Equal(t, 3, out.UsageLimit)
	assert.Empty(t, out.PlanIDs)

	list, err := repo.List(ctx)
	require.NoError(t, err)
	assert.Len(t, list, 3)

	require.NoError(t, repo.Delete(ctx, p.ID))
	assert.ErrorIs(t, repo.Delete(ctx, p.ID), ErrNotFound)
	_, err = repo.GetByID(ctx, p.ID)
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestPromoIncrementUsage(t *testing.T) {
	store := newTestStore(t)
	repo := NewPromoRepository(store)
	ctx := context.Background()

	limited, err := repo.Create(ctx, newPromo("LIMITED", 2, nil))
	require.NoError(t, err)
	unlimited, err := repo.Create(ctx, newPromo("UNLIMITED", 0, nil))
	require.NoError(t, err)

	for i := 0; i < 2; i++ {
		applied, err := repo.IncrementUsage(ctx, limited.ID)
		require.NoError(t, err)
		assert.True(t, applied, "use %d", i+1)
	}
	applied, err := repo.IncrementUsage(ctx, limited.ID)
	require.NoError(t, err)
	assert.False(t, applied, "limit reached")
	got, err := repo.GetByID(ctx, limited.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, got.UsedCount)

	for i := 0; i < 5; i++ {
		applied, err := repo.IncrementUsage(ctx, unlimited.ID)
		require.NoError(t, err)
		assert.True(t, applied)
	}
	got, err = repo.GetByID(ctx, unlimited.ID)
	require.NoError(t, err)
	assert.Equal(t, 5, got.UsedCount)

	applied, err = repo.IncrementUsage(ctx, "00000000-0000-0000-0000-000000000000")
	require.NoError(t, err)
	assert.False(t, applied, "unknown id")
}

func TestPromoIncrementUsageConcurrent(t *testing.T) {
	store := newTestStore(t)
	repo := NewPromoRepository(store)
	ctx := context.Background()

	p, err := repo.Create(ctx, newPromo("RACE", 3, nil))
	require.NoError(t, err)

	var wg sync.WaitGroup
	var ok atomic.Int64
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			applied, err := repo.IncrementUsage(ctx, p.ID)
			if err == nil && applied {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 3, ok.Load(), "exactly usage_limit increments succeed")
	got, err := repo.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, 3, got.UsedCount)
}

func TestSubscriptionRepositoryActive(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	subs := NewSubscriptionRepository(store)
	ctx := context.Background()
	const user = "44444444-4444-4444-4444-444444444444"
	const other = "55555555-5555-5555-5555-555555555555"

	_, err := subs.GetActiveByUser(ctx, user)
	assert.ErrorIs(t, err, ErrNotFound)

	pro, err := plans.Create(ctx, &db.Plan{Name: "Pro", Price: 10, DurationDays: 30, Quotas: map[string]int{"resumes": 10}, Active: true})
	require.NoError(t, err)

	insert := func(uid, status string, ends time.Duration) error {
		_, err := store.Conn(ctx).Exec(ctx,
			`INSERT INTO subscriptions (user_id, plan_id, status, amount, starts_at, ends_at)
			 VALUES ($1, $2, $3, 10, now() - interval '40 days', now() + $4 * interval '1 second')`,
			uid, pro.ID, status, int(ends.Seconds()))
		return err
	}

	require.NoError(t, insert(user, "expired", -time.Hour))
	require.NoError(t, insert(user, "cancelled", time.Hour))
	require.NoError(t, insert(user, "pending", time.Hour))
	_, err = subs.GetActiveByUser(ctx, user)
	assert.ErrorIs(t, err, ErrNotFound, "only active counts")

	require.NoError(t, insert(user, "active", time.Hour))
	assert.Error(t, insert(user, "active", time.Hour), "unique index: one active subscription per user")
	require.NoError(t, insert(other, "active", time.Hour), "another user is unaffected")
	assert.Error(t, insert(other, "bogus", time.Hour), "CHECK status")

	got, err := subs.GetActiveByUser(ctx, user)
	require.NoError(t, err)
	assert.Equal(t, user, got.UserID)
	assert.Equal(t, pro.ID, got.PlanID)
	assert.Nil(t, got.PromoCodeID)
	assert.Equal(t, "active", got.Status)
}

func TestSubscriptionListActive(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	subs := NewSubscriptionRepository(store)
	ctx := context.Background()

	monthly, err := plans.Create(ctx, &db.Plan{Name: "Mensuel", Price: 35, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)
	yearly, err := plans.Create(ctx, &db.Plan{Name: "Annuel", Price: 300, DurationDays: 365, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)

	rows, err := subs.ListActive(ctx)
	require.NoError(t, err)
	assert.Empty(t, rows)

	const (
		active    = "00000000-0000-0000-0000-000000000001"
		expired   = "00000000-0000-0000-0000-000000000002"
		stopped   = "00000000-0000-0000-0000-000000000003"
		gifted    = "00000000-0000-0000-0000-000000000004"
		twoPlans  = "00000000-0000-0000-0000-000000000005"
		lapsedRow = "00000000-0000-0000-0000-000000000006"
		oldStatus = "00000000-0000-0000-0000-000000000007"
	)
	add := func(uid, planID, status string, ends time.Duration, stoppedAt bool) {
		_, err := store.Conn(ctx).Exec(ctx,
			`INSERT INTO subscriptions (user_id, plan_id, status, amount, starts_at, ends_at, stopped_at)
			 VALUES ($1, $2, $3, 10, now() - interval '40 days', now() + make_interval(secs => $4), CASE WHEN $5 THEN now() END)`,
			uid, planID, status, ends.Seconds(), stoppedAt)
		require.NoError(t, err)
	}
	add(active, monthly.ID, "active", 10*24*time.Hour, false)
	add(expired, monthly.ID, "expired", -time.Hour, false)
	add(stopped, monthly.ID, "active", 2*24*time.Hour, true) // renewal stopped, period not over
	add(lapsedRow, monthly.ID, "active", -time.Hour, false)  // still marked active, but over
	add(oldStatus, monthly.ID, "cancelled", 24*time.Hour, false)
	add(twoPlans, monthly.ID, "expired", 5*24*time.Hour, false)
	add(twoPlans, yearly.ID, "active", 300*24*time.Hour, false)

	// A gift extends or creates an active subscription (see GiveDays): it counts like any other.
	_, err = subs.Create(ctx, &db.Subscription{UserID: gifted, PlanID: yearly.ID, Amount: 0, StartsAt: time.Now(), EndsAt: time.Now().Add(30 * 24 * time.Hour)})
	require.NoError(t, err)

	rows, err = subs.ListActive(ctx)
	require.NoError(t, err)
	got := map[string]db.ActiveSubscriber{}
	for _, r := range rows {
		got[r.UserID] = r
	}
	require.Len(t, rows, 4, "one row per user, expired, lapsed and cancelled rows left out")
	assert.Equal(t, "Mensuel", got[active].PlanName)
	assert.Equal(t, monthly.ID, got[active].PlanID)
	assert.WithinDuration(t, time.Now().Add(10*24*time.Hour), got[active].EndsAt, time.Minute)
	assert.Contains(t, got, stopped, "a stopped renewal is still running until it ends")
	assert.Equal(t, "Annuel", got[gifted].PlanName)
	assert.Equal(t, "Annuel", got[twoPlans].PlanName)
	assert.NotContains(t, got, expired)
	assert.NotContains(t, got, lapsedRow)
	assert.NotContains(t, got, oldStatus)
	assert.True(t, rows[0].UserID < rows[1].UserID, "ordered by user id")
}

func TestSubscriptionListActiveLatestEndWins(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	subs := NewSubscriptionRepository(store)
	ctx := context.Background()
	const user = "00000000-0000-0000-0000-0000000000aa"

	monthly, err := plans.Create(ctx, &db.Plan{Name: "Mensuel", Price: 35, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)
	yearly, err := plans.Create(ctx, &db.Plan{Name: "Annuel", Price: 300, DurationDays: 365, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)
	// The unique index keeps one active row per user; drop it to check the query alone never returns two.
	_, err = store.Conn(ctx).Exec(ctx, `DROP INDEX uq_subscriptions_user_active`)
	require.NoError(t, err)
	for _, s := range []struct {
		plan string
		days int
	}{{yearly.ID, 360}, {monthly.ID, 25}} {
		_, err = store.Conn(ctx).Exec(ctx,
			`INSERT INTO subscriptions (user_id, plan_id, status, amount, starts_at, ends_at)
			 VALUES ($1, $2, 'active', 10, now() - interval '5 days', now() + make_interval(days => $3))`, user, s.plan, s.days)
		require.NoError(t, err)
	}

	rows, err := subs.ListActive(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "Annuel", rows[0].PlanName)
}

func TestSubscriptionActiveIgnoresLapsed(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	subs := NewSubscriptionRepository(store)
	ctx := context.Background()
	const user = "66666666-6666-6666-6666-666666666666"

	free, err := plans.GetByName(ctx, "Free")
	require.NoError(t, err)
	_, err = store.Conn(ctx).Exec(ctx,
		`INSERT INTO subscriptions (user_id, plan_id, status, amount, starts_at, ends_at)
		 VALUES ($1, $2, 'active', 0, now() - interval '2 days', now() - interval '1 day')`, user, free.ID)
	require.NoError(t, err)
	_, err = subs.GetActiveByUser(ctx, user)
	assert.ErrorIs(t, err, ErrNotFound, "status active but ends_at in the past")
}

func TestSubscriptionLifecycle(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	subs := NewSubscriptionRepository(store)
	ctx := context.Background()
	const user = "77777777-7777-7777-7777-777777777777"

	pro, err := plans.Create(ctx, &db.Plan{Name: "Pro", Price: 10, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)
	now := time.Now()
	newSub := func() *db.Subscription {
		return &db.Subscription{UserID: user, PlanID: pro.ID, Amount: 10, StartsAt: now, EndsAt: now.Add(30 * 24 * time.Hour)}
	}

	_, err = subs.SetRenewal(ctx, user, false)
	assert.ErrorIs(t, err, ErrNotFound, "nothing to stop")
	_, err = subs.LastEnded(ctx, user)
	assert.ErrorIs(t, err, ErrNotFound)

	created, err := subs.Create(ctx, newSub())
	require.NoError(t, err)
	assert.Equal(t, "active", created.Status)
	_, err = subs.Create(ctx, newSub())
	assert.ErrorIs(t, err, ErrConflict, "one active subscription per user")

	newEnd := created.EndsAt.Add(30 * 24 * time.Hour)
	require.NoError(t, subs.Extend(ctx, created.ID, newEnd))
	got, err := subs.GetActiveByUser(ctx, user)
	require.NoError(t, err)
	assert.WithinDuration(t, newEnd, got.EndsAt, time.Second)
	assert.ErrorIs(t, subs.Extend(ctx, "00000000-0000-0000-0000-000000000000", newEnd), ErrNotFound)

	require.NoError(t, subs.ExpireActive(ctx, user))
	_, err = subs.GetActiveByUser(ctx, user)
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = subs.Create(ctx, newSub())
	require.NoError(t, err, "expiring frees the unique slot")

	// Stopping keeps the subscription active until it ends; stopping twice keeps the first date.
	stopped, err := subs.SetRenewal(ctx, user, false)
	require.NoError(t, err)
	require.NotNil(t, stopped.StoppedAt)
	again, err := subs.SetRenewal(ctx, user, false)
	require.NoError(t, err)
	assert.Equal(t, stopped.StoppedAt.UnixMicro(), again.StoppedAt.UnixMicro())
	got, err = subs.GetActiveByUser(ctx, user)
	require.NoError(t, err, "still active")
	assert.NotNil(t, got.StoppedAt)

	resumed, err := subs.SetRenewal(ctx, user, true)
	require.NoError(t, err)
	assert.Nil(t, resumed.StoppedAt)

	// Paying again resumes a stopped renewal.
	_, err = subs.SetRenewal(ctx, user, false)
	require.NoError(t, err)
	require.NoError(t, subs.Extend(ctx, got.ID, got.EndsAt.Add(24*time.Hour)))
	got, err = subs.GetActiveByUser(ctx, user)
	require.NoError(t, err)
	assert.Nil(t, got.StoppedAt)

	// Once the period is over the subscription is the last ended one, and nothing is left to stop.
	_, err = store.Conn(ctx).Exec(ctx, `UPDATE subscriptions SET starts_at = now() - interval '40 days', ends_at = now() - interval '1 day' WHERE id = $1`, got.ID)
	require.NoError(t, err)
	last, err := subs.LastEnded(ctx, user)
	require.NoError(t, err)
	assert.Equal(t, got.ID, last.ID)
	_, err = subs.SetRenewal(ctx, user, false)
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestPaymentRepository(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	repo := NewPaymentRepository(store)
	ctx := context.Background()
	const user = "88888888-8888-8888-8888-888888888888"

	free, err := plans.GetByName(ctx, "Free")
	require.NoError(t, err)
	newPayment := func() *db.Payment {
		return &db.Payment{UserID: user, PlanID: free.ID, Provider: "flouci", AmountMillimes: 40000, DiscountMillimes: 10000}
	}

	p, err := repo.Create(ctx, newPayment())
	require.NoError(t, err)
	assert.Nil(t, p.RegularMillimes)
	regular := int64(50000)
	withRegular := newPayment()
	withRegular.RegularMillimes = &regular
	kept, err := repo.Create(ctx, withRegular)
	require.NoError(t, err)
	require.NotNil(t, kept.RegularMillimes)
	assert.EqualValues(t, 50000, *kept.RegularMillimes)
	assert.Equal(t, "pending", p.Status)
	assert.Nil(t, p.ProviderRef)
	assert.EqualValues(t, 40000, p.AmountMillimes)

	bad := newPayment()
	bad.AmountMillimes = -1
	_, err = repo.Create(ctx, bad)
	assert.Error(t, err, "CHECK amount_millimes >= 0")

	_, err = repo.GetByProviderRef(ctx, "flouci", "ref-1")
	assert.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, repo.SetProviderRef(ctx, p.ID, "ref-1"))
	got, err := repo.GetByProviderRef(ctx, "flouci", "ref-1")
	require.NoError(t, err)
	assert.Equal(t, p.ID, got.ID)
	_, err = repo.GetByProviderRef(ctx, "other", "ref-1")
	assert.ErrorIs(t, err, ErrNotFound, "reference is scoped to its provider")

	other, err := repo.Create(ctx, newPayment())
	require.NoError(t, err)
	assert.ErrorIs(t, repo.SetProviderRef(ctx, other.ID, "ref-1"), ErrConflict, "unique provider reference")

	applied, err := repo.MarkCompleted(ctx, p.ID)
	require.NoError(t, err)
	assert.True(t, applied)
	applied, err = repo.MarkCompleted(ctx, p.ID)
	require.NoError(t, err)
	assert.False(t, applied, "replay is a no-op")
	got, err = repo.GetByProviderRef(ctx, "flouci", "ref-1")
	require.NoError(t, err)
	assert.Equal(t, "completed", got.Status)
	assert.NotNil(t, got.CompletedAt)

	decline := db.Failure{Stage: "return_failed", Reason: "declined", Method: "card", Code: "140", Detail: "Rejected Authorization - Invalid CCV2 [140: processing.error.140]"}
	flipped, err := repo.MarkFailed(ctx, other.ID, decline)
	require.NoError(t, err)
	assert.True(t, flipped)
	flipped, err = repo.MarkFailed(ctx, other.ID, decline)
	require.NoError(t, err)
	assert.False(t, flipped, "already failed: not flipped twice")
	flipped, err = repo.MarkFailed(ctx, p.ID, decline)
	require.NoError(t, err)
	assert.False(t, flipped, "completed payments are never failed")
	var f db.Failure
	scan := func(id string) (m, c, d *string) {
		require.NoError(t, store.Conn(ctx).QueryRow(ctx,
			`SELECT failure_stage, failure_reason, failure_method, failure_code, failure_detail FROM payments WHERE id = $1`, id).
			Scan(&f.Stage, &f.Reason, &m, &c, &d))
		return
	}
	m, c, d := scan(other.ID)
	assert.Equal(t, "return_failed", f.Stage)
	assert.Equal(t, "declined", f.Reason)
	require.NotNil(t, m)
	assert.Equal(t, "card", *m)
	assert.Equal(t, "140", *c)
	assert.Equal(t, decline.Detail, *d)
	got, err = repo.GetByProviderRef(ctx, "flouci", "ref-1")
	require.NoError(t, err)
	assert.Equal(t, "completed", got.Status)

	// A failed payment still completes when the gateway says paid later.
	applied, err = repo.MarkCompleted(ctx, other.ID)
	require.NoError(t, err)
	assert.True(t, applied)

	// Empty method, code and detail are stored as null.
	bare, err := repo.Create(ctx, newPayment())
	require.NoError(t, err)
	flipped, err = repo.MarkFailed(ctx, bare.ID, db.Failure{Stage: "pending_timeout", Reason: "abandoned"})
	require.NoError(t, err)
	assert.True(t, flipped)
	m, c, d = scan(bare.ID)
	assert.Equal(t, "abandoned", f.Reason)
	assert.Nil(t, m)
	assert.Nil(t, c)
	assert.Nil(t, d)

	// Stale pending: only pending ones older than the window, oldest first, bounded.
	oldA, err := repo.Create(ctx, newPayment())
	require.NoError(t, err)
	oldB, err := repo.Create(ctx, newPayment())
	require.NoError(t, err)
	_, err = repo.Create(ctx, newPayment())
	require.NoError(t, err)
	_, err = store.Conn(ctx).Exec(ctx, `UPDATE payments SET created_at = now() - interval '2 hours' WHERE id = $1`, oldA.ID)
	require.NoError(t, err)
	_, err = store.Conn(ctx).Exec(ctx, `UPDATE payments SET created_at = now() - interval '90 minutes' WHERE id = $1`, oldB.ID)
	require.NoError(t, err)
	stale, err := repo.ListStalePending(ctx, time.Hour, 200)
	require.NoError(t, err)
	require.Len(t, stale, 2, "fresh, failed and completed ones are left out")
	assert.Equal(t, oldA.ID, stale[0].ID)
	assert.Equal(t, oldB.ID, stale[1].ID)
	assert.Equal(t, "pending", stale[0].Status)
	stale, err = repo.ListStalePending(ctx, time.Hour, 1)
	require.NoError(t, err)
	require.Len(t, stale, 1)
	assert.Equal(t, oldA.ID, stale[0].ID)
}

func TestPaymentReceipts(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	repo := NewPaymentRepository(store)
	ctx := context.Background()
	const user, other = "88888888-8888-8888-8888-888888888888", "99999999-8888-8888-8888-888888888888"

	free, err := plans.GetByName(ctx, "Free")
	require.NoError(t, err)
	pay := func(u string) *db.Payment {
		p, err := repo.Create(ctx, &db.Payment{UserID: u, PlanID: free.ID, Provider: "flouci", AmountMillimes: 35000})
		require.NoError(t, err)
		return p
	}
	first, second, pending, theirs := pay(user), pay(user), pay(user), pay(other)
	assert.Nil(t, first.ReceiptNo, "no receipt number before the payment completes")

	for _, p := range []*db.Payment{first, second, theirs} {
		applied, err := repo.MarkCompleted(ctx, p.ID)
		require.NoError(t, err)
		require.True(t, applied)
	}
	start := time.Now().UTC().Truncate(time.Second)
	require.NoError(t, repo.SetPeriod(ctx, first.ID, start, start.AddDate(0, 0, 30)))
	_, err = store.Conn(ctx).Exec(ctx, `UPDATE payments SET period_end = period_start WHERE id = $1`, first.ID)
	assert.Error(t, err, "a period ends after it starts")

	got, err := repo.Get(ctx, user, first.ID)
	require.NoError(t, err)
	require.NotNil(t, got.ReceiptNo)
	require.NotNil(t, got.PeriodEnd)
	assert.Equal(t, start.AddDate(0, 0, 30), got.PeriodEnd.UTC())
	_, err = repo.Get(ctx, other, first.ID)
	assert.ErrorIs(t, err, ErrNotFound, "another user's payment")

	list, err := repo.ListCompletedByUser(ctx, user, 10)
	require.NoError(t, err)
	require.Len(t, list, 2, "completed payments of this user only")
	for _, p := range list {
		assert.NotEqual(t, pending.ID, p.ID)
		require.NotNil(t, p.ReceiptNo)
	}
	assert.NotEqual(t, *list[0].ReceiptNo, *list[1].ReceiptNo, "receipt numbers are unique")

	list, err = repo.ListCompletedByUser(ctx, user, 1)
	require.NoError(t, err)
	assert.Len(t, list, 1)
}

func TestIssuerRepository(t *testing.T) {
	store := newTestStore(t)
	repo := NewIssuerRepository(store)
	ctx := context.Background()

	empty, err := repo.Get(ctx)
	require.NoError(t, err)
	assert.Empty(t, empty.LegalName)
	assert.Empty(t, empty.TaxID)
	assert.Nil(t, empty.UpdatedBy)

	const admin = "0b8f9a52-6d0e-4e0a-9d43-2f7c1e0d5a11"
	out, err := repo.Update(ctx, admin, &db.ReceiptIssuer{LegalName: "Example SARL", TaxID: "0000000/A/A/M/000"})
	require.NoError(t, err)
	assert.Equal(t, "Example SARL", out.LegalName)
	assert.Empty(t, out.Address)
	require.NotNil(t, out.UpdatedBy)
	assert.Equal(t, admin, *out.UpdatedBy)

	again, err := repo.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, "0000000/A/A/M/000", again.TaxID)

	var rows int
	require.NoError(t, store.Conn(ctx).QueryRow(ctx, `SELECT count(*) FROM receipt_issuer`).Scan(&rows))
	assert.Equal(t, 1, rows, "the table holds one row")
	_, err = store.Conn(ctx).Exec(ctx, `INSERT INTO receipt_issuer (id) VALUES (false)`)
	assert.Error(t, err, "a second row is refused")
}

func TestRenewalReminders(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	repo := NewSubscriptionRepository(store)
	ctx := context.Background()
	week := 7 * 24 * time.Hour

	paid, err := plans.Create(ctx, &db.Plan{Name: "Mensuel", Price: 35, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)
	free, err := plans.GetByName(ctx, "Free")
	require.NoError(t, err)

	// add inserts a subscription ending in `in` (negative: already ended) and returns its id.
	n := 0
	add := func(planID string, in time.Duration, status string, stopped bool) string {
		n++
		user := fmt.Sprintf("00000000-0000-0000-0000-%012d", n)
		var id string
		require.NoError(t, store.Conn(ctx).QueryRow(ctx, `
			INSERT INTO subscriptions (user_id, plan_id, status, amount, starts_at, ends_at, stopped_at)
			VALUES ($1, $2, $3, 35, now() - interval '30 days', now() + make_interval(secs => $4), CASE WHEN $5 THEN now() END) RETURNING id`,
			user, planID, status, in.Seconds(), stopped).Scan(&id))
		return id
	}
	ids := func(rs []db.RenewalReminder) []string {
		out := make([]string, 0, len(rs))
		for _, r := range rs {
			out = append(out, r.SubscriptionID)
		}
		return out
	}

	soon := add(paid.ID, 3*24*time.Hour, "active", false)
	add(paid.ID, 20*24*time.Hour, "active", false) // too early
	add(paid.ID, 3*24*time.Hour, "active", true)   // the student stopped it: nothing to renew
	add(free.ID, 3*24*time.Hour, "active", false)  // a free plan has nothing to pay
	lapsed := add(paid.ID, -2*24*time.Hour, "active", false)
	add(paid.ID, -20*24*time.Hour, "active", false) // lapsed too long ago
	add(paid.ID, -2*24*time.Hour, "active", true)   // stopped, then ended: as the student wanted
	add(paid.ID, -2*24*time.Hour, "cancelled", false)

	due, err := repo.ClaimReminders(ctx, db.ReminderDue, week, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{soon}, ids(due))
	assert.Equal(t, "Mensuel", due[0].PlanName)
	assert.InDelta(t, 35, due[0].PlanPrice, 0.001)

	again, err := repo.ClaimReminders(ctx, db.ReminderDue, week, 10)
	require.NoError(t, err)
	assert.Empty(t, again, "one reminder per period")

	// A reminder that could not be raised is given back and claimed again.
	require.NoError(t, repo.ReleaseReminder(ctx, soon, db.ReminderDue))
	retry, err := repo.ClaimReminders(ctx, db.ReminderDue, week, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{soon}, ids(retry))

	// Renewing moves the end of the period: when that new period nears its end, it gets its own reminder.
	require.NoError(t, repo.Extend(ctx, soon, time.Now().Add(33*24*time.Hour)))
	none, err := repo.ClaimReminders(ctx, db.ReminderDue, week, 10)
	require.NoError(t, err)
	assert.Empty(t, none)
	require.NoError(t, repo.Extend(ctx, soon, time.Now().Add(2*24*time.Hour)))
	next, err := repo.ClaimReminders(ctx, db.ReminderDue, week, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{soon}, ids(next))

	gone, err := repo.ClaimReminders(ctx, db.ReminderLapsed, week, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{lapsed}, ids(gone))
	gone, err = repo.ClaimReminders(ctx, db.ReminderLapsed, week, 10)
	require.NoError(t, err)
	assert.Empty(t, gone)

	// Someone who paid again after a lapse has a running subscription: the old one is not chased.
	var user string
	back := add(paid.ID, -1*24*time.Hour, "expired", false)
	require.NoError(t, store.Conn(ctx).QueryRow(ctx, `SELECT user_id FROM subscriptions WHERE id = $1`, back).Scan(&user))
	_, err = store.Conn(ctx).Exec(ctx, `INSERT INTO subscriptions (user_id, plan_id, status, amount, starts_at, ends_at) VALUES ($1, $2, 'active', 35, now(), now() + interval '30 days')`, user, paid.ID)
	require.NoError(t, err)
	gone, err = repo.ClaimReminders(ctx, db.ReminderLapsed, week, 10)
	require.NoError(t, err)
	assert.Empty(t, gone)

	_, err = repo.ClaimReminders(ctx, "later", week, 10)
	assert.Error(t, err)
	assert.Error(t, repo.ReleaseReminder(ctx, soon, "later"))

	// The limit bounds one call; the rest is taken at the next.
	a, b := add(paid.ID, 24*time.Hour, "active", false), add(paid.ID, 36*time.Hour, "active", false)
	one, err := repo.ClaimReminders(ctx, db.ReminderDue, week, 1)
	require.NoError(t, err)
	assert.Equal(t, []string{a}, ids(one), "the period that ends first")
	two, err := repo.ClaimReminders(ctx, db.ReminderDue, week, 1)
	require.NoError(t, err)
	assert.Equal(t, []string{b}, ids(two))
}

func TestPlanLaunchEnd(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	subs := NewSubscriptionRepository(store)
	ctx := context.Background()
	regular := 50.0
	last := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)

	p, err := plans.Create(ctx, &db.Plan{Name: "Lancement", Price: 35, RegularPrice: &regular, LaunchEndsOn: &last, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)
	require.NotNil(t, p.LaunchEndsOn)
	assert.Equal(t, "2027-01-31", p.LaunchEndsOn.Format(time.DateOnly))

	got, err := plans.GetByID(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, "2027-01-31", got.LaunchEndsOn.Format(time.DateOnly))

	// Updating without a day removes the end.
	got, err = plans.Update(ctx, p.ID, &db.Plan{Name: "Lancement", Price: 35, RegularPrice: &regular, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)
	assert.Nil(t, got.LaunchEndsOn)

	// An end without a regular price to go back to is refused by the table too.
	_, err = plans.Update(ctx, p.ID, &db.Plan{Name: "Lancement", Price: 35, LaunchEndsOn: &last, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	assert.Error(t, err)

	// A reminder names what the renewal will cost: the regular price when the period ends after the launch.
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Truncate(24 * time.Hour)
	inTenDays := time.Now().UTC().AddDate(0, 0, 10).Truncate(24 * time.Hour)
	over, err := plans.Create(ctx, &db.Plan{Name: "Fini", Price: 35, RegularPrice: &regular, LaunchEndsOn: &yesterday, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)
	still, err := plans.Create(ctx, &db.Plan{Name: "En cours", Price: 35, RegularPrice: &regular, LaunchEndsOn: &inTenDays, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)
	for i, planID := range []string{over.ID, still.ID} {
		_, err := store.Conn(ctx).Exec(ctx, `INSERT INTO subscriptions (user_id, plan_id, status, amount, starts_at, ends_at)
			VALUES ($1, $2, 'active', 35, now() - interval '27 days', now() + interval '3 days')`, fmt.Sprintf("00000000-0000-0000-0000-%012d", 900+i), planID)
		require.NoError(t, err)
	}
	due, err := subs.ClaimReminders(ctx, db.ReminderDue, 7*24*time.Hour, 10)
	require.NoError(t, err)
	prices := map[string]float64{}
	for _, r := range due {
		prices[r.PlanID] = r.PlanPrice
	}
	assert.Equal(t, map[string]float64{over.ID: 50, still.ID: 35}, prices)
}

func TestGifts(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	subs := NewSubscriptionRepository(store)
	gifts := NewGiftRepository(store)
	ctx := context.Background()
	const user = "88888888-8888-8888-8888-888888888888"
	const other = "99999999-9999-9999-9999-999999999999"
	const admin = "00000000-0000-4000-8000-000000000001"

	pro, err := plans.Create(ctx, &db.Plan{Name: "Pro", Price: 10, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)
	now := time.Now().Truncate(time.Microsecond)

	// A subscription given by the team is stopped from the start.
	given, err := subs.Create(ctx, &db.Subscription{UserID: other, PlanID: pro.ID, StartsAt: now, EndsAt: now.AddDate(0, 0, 30), StoppedAt: &now})
	require.NoError(t, err)
	require.NotNil(t, given.StoppedAt)
	assert.WithinDuration(t, now, *given.StoppedAt, time.Millisecond)

	// Days added to a running subscription leave its renewal as it was.
	sub, err := subs.Create(ctx, &db.Subscription{UserID: user, PlanID: pro.ID, Amount: 10, StartsAt: now, EndsAt: now.AddDate(0, 0, 10)})
	require.NoError(t, err)
	_, err = subs.SetRenewal(ctx, user, false)
	require.NoError(t, err)
	moved, err := subs.AddDays(ctx, sub.ID, 30)
	require.NoError(t, err)
	assert.WithinDuration(t, sub.EndsAt.AddDate(0, 0, 30), moved.EndsAt, time.Hour+time.Second, "30 days later (an hour apart at most on a clock change)")
	assert.NotNil(t, moved.StoppedAt, "still stopped")
	_, err = subs.AddDays(ctx, "00000000-0000-0000-0000-000000000000", 30)
	assert.ErrorIs(t, err, ErrNotFound)

	none, err := gifts.ListByUser(ctx, user, 10)
	require.NoError(t, err)
	assert.Empty(t, none)

	first, err := gifts.Create(ctx, &db.Gift{UserID: user, SubscriptionID: sub.ID, PlanID: pro.ID, Days: 30, GivenBy: admin,
		PeriodStart: sub.EndsAt, PeriodEnd: moved.EndsAt})
	require.NoError(t, err)
	assert.NotEmpty(t, first.ID)
	assert.Equal(t, admin, first.GivenBy)
	second, err := gifts.Create(ctx, &db.Gift{UserID: user, SubscriptionID: sub.ID, PlanID: pro.ID, Days: 30, GivenBy: admin,
		PeriodStart: moved.EndsAt, PeriodEnd: moved.EndsAt.AddDate(0, 0, 30)})
	require.NoError(t, err)
	_, err = gifts.Create(ctx, &db.Gift{UserID: other, SubscriptionID: given.ID, PlanID: pro.ID, Days: 30, GivenBy: admin,
		PeriodStart: now, PeriodEnd: now.AddDate(0, 0, 30)})
	require.NoError(t, err)

	list, err := gifts.ListByUser(ctx, user, 10)
	require.NoError(t, err)
	require.Len(t, list, 2, "only this student's")
	assert.ElementsMatch(t, []string{first.ID, second.ID}, []string{list[0].ID, list[1].ID})
	one, err := gifts.ListByUser(ctx, user, 1)
	require.NoError(t, err)
	assert.Len(t, one, 1)

	_, err = gifts.Create(ctx, &db.Gift{UserID: user, SubscriptionID: sub.ID, PlanID: pro.ID, Days: 0, GivenBy: admin,
		PeriodStart: now, PeriodEnd: now.AddDate(0, 0, 30)})
	assert.Error(t, err, "a gift gives at least a day")

	// The lock is held until the transaction ends: a second gift to the same student waits for the first.
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- store.WithTx(ctx, func(ctx context.Context) error {
			if err := gifts.LockUser(ctx, user); err != nil {
				return err
			}
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	waited := make(chan error, 1)
	go func() {
		waited <- store.WithTx(ctx, func(ctx context.Context) error { return gifts.LockUser(ctx, user) })
	}()
	require.NoError(t, store.WithTx(ctx, func(ctx context.Context) error { return gifts.LockUser(ctx, other) }), "another student is not held up")
	select {
	case err := <-waited:
		t.Fatalf("the second gift did not wait for the first (err: %v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	require.NoError(t, <-done)
	require.NoError(t, <-waited)
}

func TestSaleRepository(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	repo := NewSaleRepository(store)
	d := func(m time.Month, day int) time.Time { return time.Date(2027, m, day, 0, 0, 0, 0, time.UTC) }
	const plan = "44444444-4444-4444-8444-444444444444"

	all, err := repo.Create(ctx, &db.Sale{Name: "Rentrée", Percent: 30, StartsOn: d(2, 1), EndsOn: d(2, 15)})
	require.NoError(t, err)
	assert.Empty(t, all.PlanIDs)
	assert.True(t, all.StartsOn.Equal(d(2, 1)))
	one, err := repo.Create(ctx, &db.Sale{Name: "Flash", Percent: 50, StartsOn: d(2, 10), EndsOn: d(2, 10), PlanIDs: []string{plan}})
	require.NoError(t, err)
	assert.Equal(t, []string{plan}, one.PlanIDs)

	// Both days are part of the sale.
	for day, want := range map[time.Time][]string{
		d(1, 31): nil, d(2, 1): {"Rentrée"}, d(2, 10): {"Flash", "Rentrée"}, d(2, 15): {"Rentrée"}, d(2, 16): nil,
	} {
		running, err := repo.RunningOn(ctx, day)
		require.NoError(t, err)
		var names []string
		for _, s := range running {
			names = append(names, s.Name)
		}
		assert.Equal(t, want, names, day.Format(time.DateOnly))
	}

	got, err := repo.GetByID(ctx, one.ID)
	require.NoError(t, err)
	assert.Equal(t, 50, got.Percent)
	up, err := repo.Update(ctx, one.ID, &db.Sale{Name: "Flash", Percent: 40, StartsOn: d(2, 10), EndsOn: d(2, 11), PlanIDs: []string{}})
	require.NoError(t, err)
	assert.Equal(t, 40, up.Percent)
	assert.Empty(t, up.PlanIDs)
	list, err := repo.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "Rentrée", list[0].Name, "the latest to end first")

	// What the table refuses.
	_, err = repo.Create(ctx, &db.Sale{Name: "x", Percent: 95, StartsOn: d(2, 1), EndsOn: d(2, 2)})
	assert.Error(t, err)
	_, err = repo.Create(ctx, &db.Sale{Name: "x", Percent: 10, StartsOn: d(2, 3), EndsOn: d(2, 2)})
	assert.Error(t, err)
	_, err = repo.Create(ctx, &db.Sale{Name: "", Percent: 10, StartsOn: d(2, 1), EndsOn: d(2, 2)})
	assert.Error(t, err)

	// A payment keeps the name of the sale it was opened in.
	free, err := NewPlanRepository(store).GetByName(ctx, "Free")
	require.NoError(t, err)
	pays := NewPaymentRepository(store)
	const user = "88888888-8888-8888-8888-8888888888aa"
	pay, err := pays.Create(ctx, &db.Payment{UserID: user, PlanID: free.ID, Provider: "flouci", AmountMillimes: 35000, SaleName: "Rentrée"})
	require.NoError(t, err)
	assert.Equal(t, "Rentrée", pay.SaleName)
	plain, err := pays.Create(ctx, &db.Payment{UserID: user, PlanID: free.ID, Provider: "flouci", AmountMillimes: 50000})
	require.NoError(t, err)
	assert.Empty(t, plain.SaleName)
	assert.Zero(t, plain.StudentPercent)
	student, err := pays.Create(ctx, &db.Payment{UserID: user, PlanID: free.ID, Provider: "flouci", AmountMillimes: 45000, DiscountMillimes: 5000, StudentPercent: 10})
	require.NoError(t, err)
	assert.Equal(t, 10, student.StudentPercent, "a payment keeps its student percentage")

	require.NoError(t, repo.Delete(ctx, one.ID))
	assert.ErrorIs(t, repo.Delete(ctx, one.ID), ErrNotFound)
	_, err = repo.GetByID(ctx, one.ID)
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = repo.Update(ctx, one.ID, &db.Sale{Name: "x", Percent: 10, StartsOn: d(2, 1), EndsOn: d(2, 2)})
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestLaunchPriceKeptInRemindersAndRecords(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	repo := NewSubscriptionRepository(store)
	pays := NewPaymentRepository(store)
	ctx := context.Background()

	regular := 50.0
	ended := time.Now().AddDate(0, 0, -3)
	day := time.Date(ended.Year(), ended.Month(), ended.Day(), 0, 0, 0, 0, time.UTC)
	plan, err := plans.Create(ctx, &db.Plan{Name: "Lancement", Price: 35, RegularPrice: &regular, LaunchEndsOn: &day, DurationDays: 30, Quotas: map[string]int{}, Active: true})
	require.NoError(t, err)

	n := 0
	add := func(in time.Duration, launch *int64) string {
		n++
		s, err := repo.Create(ctx, &db.Subscription{UserID: fmt.Sprintf("00000000-0000-0000-0001-%012d", n), PlanID: plan.ID, Amount: 35,
			StartsAt: time.Now().AddDate(0, 0, -30), EndsAt: time.Now().Add(in), LaunchMillimes: launch})
		require.NoError(t, err)
		return s.ID
	}
	kept := int64(35000)
	keeps := add(3*24*time.Hour, &kept)
	plain := add(3*24*time.Hour, nil)
	lapsedKeeps := add(-2*24*time.Hour, &kept)
	lapsedLate := add(-10*24*time.Hour, &kept)

	sub, err := repo.GetActiveByUser(ctx, "00000000-0000-0000-0001-000000000001")
	require.NoError(t, err)
	require.NotNil(t, sub.LaunchMillimes)
	assert.EqualValues(t, 35000, *sub.LaunchMillimes)

	prices := func(stage string) map[string]float64 {
		rs, err := repo.ClaimReminders(ctx, stage, 14*24*time.Hour, 10)
		require.NoError(t, err)
		out := map[string]float64{}
		for _, r := range rs {
			out[r.SubscriptionID] = r.PlanPrice
		}
		return out
	}
	due := prices(db.ReminderDue)
	assert.InDelta(t, 35, due[keeps], 0.001, "the launch price is kept at renewal")
	assert.InDelta(t, 50, due[plain], 0.001, "the launch is over for everyone else")
	gone := prices(db.ReminderLapsed)
	assert.InDelta(t, 35, gone[lapsedKeeps], 0.001, "2 days after the end, still kept")
	assert.InDelta(t, 50, gone[lapsedLate], 0.001, "10 days after, today's price")

	p, err := pays.Create(ctx, &db.Payment{UserID: "00000000-0000-0000-0001-000000000001", PlanID: plan.ID, Provider: "flouci", AmountMillimes: 35000, LaunchMillimes: &kept})
	require.NoError(t, err)
	require.NotNil(t, p.LaunchMillimes)
	assert.EqualValues(t, 35000, *p.LaunchMillimes)
}

func TestStudentDiscountRepository(t *testing.T) {
	store := newTestStore(t)
	repo := NewStudentDiscountRepository(store)
	ctx := context.Background()

	off, err := repo.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, off.Percent, "seeded switched off")
	assert.Empty(t, off.Domains)

	const admin = "0b8f9a52-6d0e-4e0a-9d43-2f7c1e0d5a11"
	out, err := repo.Update(ctx, admin, &db.StudentDiscount{Percent: 20, Domains: []string{"enis.tn", "etudiant-isi.utm.tn"}})
	require.NoError(t, err)
	assert.Equal(t, 20, out.Percent)
	assert.Equal(t, []string{"enis.tn", "etudiant-isi.utm.tn"}, out.Domains)
	require.NotNil(t, out.UpdatedBy)

	cleared, err := repo.Update(ctx, admin, &db.StudentDiscount{Percent: 0})
	require.NoError(t, err)
	assert.Empty(t, cleared.Domains)

	_, err = repo.Update(ctx, admin, &db.StudentDiscount{Percent: 101})
	assert.Error(t, err, "the check keeps the percent within 0..100")
}

func TestFreeGrantRepository(t *testing.T) {
	store := newTestStore(t)
	repo := NewFreeGrantRepository(store)
	ctx := context.Background()
	const admin = "0b8f9a52-6d0e-4e0a-9d43-2f7c1e0d5a11"

	out, err := repo.Upsert(ctx, admin, []string{"a@b.tn", "c@d.tn"}, map[string]int{"free_applications": 5}, "pilot")
	require.NoError(t, err)
	require.Len(t, out, 2)
	assert.Equal(t, 5, out[0].Quotas["free_applications"])
	require.NotNil(t, out[0].GivenBy)

	again, err := repo.Upsert(ctx, "", []string{"a@b.tn"}, map[string]int{"resumes": 1}, "")
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"resumes": 1}, again[0].Quotas, "a second grant replaces the first")
	assert.Nil(t, again[0].GivenBy)

	one, err := repo.Update(ctx, admin, "c@d.tn", map[string]int{"cv_edit": 1}, "x")
	require.NoError(t, err)
	assert.Equal(t, "x", one.Note)
	_, err = repo.Update(ctx, admin, "none@d.tn", map[string]int{"cv_edit": 1}, "")
	assert.ErrorIs(t, err, ErrNotFound)

	got, err := repo.Get(ctx, "a@b.tn")
	require.NoError(t, err)
	assert.Equal(t, 1, got.Quotas["resumes"])

	list, err := repo.List(ctx)
	require.NoError(t, err)
	assert.Len(t, list, 2)

	require.NoError(t, repo.Delete(ctx, "a@b.tn"))
	assert.ErrorIs(t, repo.Delete(ctx, "a@b.tn"), ErrNotFound)
	_, err = repo.Get(ctx, "a@b.tn")
	assert.ErrorIs(t, err, ErrNotFound)

	_, err = repo.Upsert(ctx, admin, []string{"Upper@b.tn"}, map[string]int{}, "")
	assert.Error(t, err, "emails are stored lower-cased")
}

func TestPaymentFailures(t *testing.T) {
	store := newTestStore(t)
	plans := NewPlanRepository(store)
	repo := NewPaymentRepository(store)
	ctx := context.Background()
	const user = "99999999-9999-9999-9999-999999999999"
	free, err := plans.GetByName(ctx, "Free")
	require.NoError(t, err)
	mk := func(age time.Duration, f *db.Failure) *db.Payment {
		p, err := repo.Create(ctx, &db.Payment{UserID: user, PlanID: free.ID, Provider: "flouci", AmountMillimes: 35000})
		require.NoError(t, err)
		if f != nil {
			ok, err := repo.MarkFailed(ctx, p.ID, *f)
			require.NoError(t, err)
			require.True(t, ok)
		}
		_, err = store.Conn(ctx).Exec(ctx, `UPDATE payments SET created_at = $2 WHERE id = $1`, p.ID, time.Now().Add(-age))
		require.NoError(t, err)
		return p
	}
	declined := mk(3*time.Hour, &db.Failure{Stage: "return_failed", Reason: "declined", Method: "card", Code: "140", Detail: "Rejected [140: x]"})
	_, err = store.Conn(ctx).Exec(ctx, `UPDATE payments SET provider_ref = 'fl-ref' WHERE id = $1`, declined.ID)
	require.NoError(t, err)
	checkout := mk(2*time.Hour, &db.Failure{Stage: "checkout_error", Reason: "provider_error"})
	left := mk(time.Hour, &db.Failure{Stage: "pending_timeout", Reason: "abandoned"})
	old := mk(10*24*time.Hour, &db.Failure{Stage: "return_failed", Reason: "declined"})
	legacy := mk(4*time.Hour, nil) // failed before the failure columns existed
	_, err = store.Conn(ctx).Exec(ctx, `UPDATE payments SET status = 'failed' WHERE id = $1`, legacy.ID)
	require.NoError(t, err)
	mk(5*time.Hour, nil) // still pending: never listed
	done := mk(6*time.Hour, nil)
	_, err = repo.MarkCompleted(ctx, done.ID)
	require.NoError(t, err)

	from, to := time.Now().Add(-48*time.Hour), time.Now().Add(time.Hour)
	ids := func(rows []db.PaymentFailureRow) []string {
		out := []string{}
		for _, r := range rows {
			out = append(out, r.ID)
		}
		return out
	}

	rows, total, err := repo.ListFailures(ctx, from, to, db.FailureKindFailed, 100)
	require.NoError(t, err)
	assert.Equal(t, 3, total)
	assert.Equal(t, []string{checkout.ID, declined.ID, legacy.ID}, ids(rows), "newest first; abandoned, old, pending and completed left out; a null reason counts as failed")
	assert.Equal(t, db.PaymentFailureRow{ID: checkout.ID, UserID: user, PlanName: "Free", AmountMillimes: 35000, Status: "failed",
		Provider: "flouci", Stage: "checkout_error", Reason: "provider_error", CreatedAt: rows[0].CreatedAt}, rows[0], "null method, code, detail and provider_ref read as empty")
	assert.Equal(t, "fl-ref", rows[1].ProviderRef)
	assert.Equal(t, "card", rows[1].Method)
	assert.Equal(t, "140", rows[1].Code)
	assert.Equal(t, "Rejected [140: x]", rows[1].Detail)
	assert.Empty(t, rows[2].Stage, "legacy row: null stage reads as empty")

	rows, total, err = repo.ListFailures(ctx, from, to, db.FailureKindAbandoned, 100)
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, []string{left.ID}, ids(rows))

	rows, total, err = repo.ListFailures(ctx, from, to, db.FailureKindAll, 100)
	require.NoError(t, err)
	assert.Equal(t, 4, total)
	assert.Len(t, rows, 4)

	rows, total, err = repo.ListFailures(ctx, from, to, db.FailureKindAll, 2)
	require.NoError(t, err)
	assert.Equal(t, 4, total, "total is the count before the limit")
	assert.Equal(t, []string{left.ID, checkout.ID}, ids(rows))

	rows, total, err = repo.ListFailures(ctx, time.Now().Add(-30*24*time.Hour), to, db.FailureKindAll, 100)
	require.NoError(t, err)
	assert.Equal(t, 5, total, "a wider period takes the older one")
	assert.Contains(t, ids(rows), old.ID)

	rows, total, err = repo.ListFailures(ctx, time.Now().Add(-90*24*time.Hour), time.Now().Add(-60*24*time.Hour), db.FailureKindAll, 100)
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, rows)
}
