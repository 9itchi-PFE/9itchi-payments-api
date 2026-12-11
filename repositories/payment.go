package repositories

import (
	"context"
	"time"

	"9itchi-payments-api/models/db"

	"github.com/jackc/pgx/v5"
)

const paymentColumns = `id, user_id, plan_id, promo_code_id, provider, provider_ref, status, amount_millimes, discount_millimes, regular_millimes, sale_name, launch_millimes, student_percent, completed_at, receipt_no, period_start, period_end, created_at, updated_at`

// PaymentRepository is the only layer that touches PostgreSQL for payment data.
type PaymentRepository interface {
	// Create inserts a payment (status pending unless set) and returns it.
	Create(ctx context.Context, p *db.Payment) (*db.Payment, error)
	// SetProviderRef stores the gateway reference of a pending payment (ErrConflict if already used).
	SetProviderRef(ctx context.Context, id, ref string) error
	GetByProviderRef(ctx context.Context, provider, ref string) (*db.Payment, error)
	// MarkCompleted flips a pending or failed payment (a late paid answer from the gateway) to completed;
	// applied=false when it was not (replay, completed, unknown).
	MarkCompleted(ctx context.Context, id string) (applied bool, err error)
	// MarkFailed flips a pending payment to failed and stores where and why; flipped=false when it was not pending.
	MarkFailed(ctx context.Context, id, stage, reason string) (flipped bool, err error)
	// ExpirePending flips to failed (stage, reason) the pending payments created more than olderThan ago, at most
	// limit, oldest first, and returns the ones it flipped.
	ExpirePending(ctx context.Context, olderThan time.Duration, limit int, stage, reason string) ([]db.Payment, error)
	// SetPeriod stores the days a payment paid for.
	SetPeriod(ctx context.Context, id string, start, end time.Time) error
	// Get returns one payment of userID (ErrNotFound otherwise).
	Get(ctx context.Context, userID, id string) (*db.Payment, error)
	// ListCompletedByUser returns the user's completed payments, newest first.
	ListCompletedByUser(ctx context.Context, userID string, limit int) ([]db.Payment, error)
}

type paymentRepository struct {
	store *Store
}

func NewPaymentRepository(store *Store) PaymentRepository {
	return &paymentRepository{store: store}
}

func (r *paymentRepository) Create(ctx context.Context, p *db.Payment) (*db.Payment, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx,
		`INSERT INTO payments (user_id, plan_id, promo_code_id, provider, status, amount_millimes, discount_millimes, regular_millimes, sale_name, launch_millimes, student_percent)
		 VALUES ($1, $2, $3, $4, COALESCE(NULLIF($5, ''), 'pending'), $6, $7, $8, $9, $10, $11) RETURNING `+paymentColumns,
		p.UserID, p.PlanID, p.PromoCodeID, p.Provider, p.Status, p.AmountMillimes, p.DiscountMillimes, p.RegularMillimes, p.SaleName, p.LaunchMillimes, p.StudentPercent)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.Payment])
	return out, MapError(err)
}

func (r *paymentRepository) SetProviderRef(ctx context.Context, id, ref string) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	tag, err := r.store.Conn(ctx).Exec(ctx,
		`UPDATE payments SET provider_ref = $2, updated_at = now() WHERE id = $1 AND status = 'pending'`, id, ref)
	if err != nil {
		return MapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *paymentRepository) GetByProviderRef(ctx context.Context, provider, ref string) (*db.Payment, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx,
		`SELECT `+paymentColumns+` FROM payments WHERE provider = $1 AND provider_ref = $2`, provider, ref)
	if err != nil {
		return nil, MapError(err)
	}
	p, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.Payment])
	return p, MapError(err)
}

func (r *paymentRepository) MarkCompleted(ctx context.Context, id string) (bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	tag, err := r.store.Conn(ctx).Exec(ctx,
		`UPDATE payments SET status = 'completed', completed_at = now(), updated_at = now(), receipt_no = nextval('payment_receipt_seq')
		 WHERE id = $1 AND status IN ('pending', 'failed')`, id)
	if err != nil {
		return false, MapError(err)
	}
	return tag.RowsAffected() == 1, nil
}

func (r *paymentRepository) MarkFailed(ctx context.Context, id, stage, reason string) (bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	tag, err := r.store.Conn(ctx).Exec(ctx,
		`UPDATE payments SET status = 'failed', failure_stage = $2, failure_reason = $3, updated_at = now()
		 WHERE id = $1 AND status = 'pending'`, id, stage, reason)
	if err != nil {
		return false, MapError(err)
	}
	return tag.RowsAffected() == 1, nil
}

func (r *paymentRepository) ExpirePending(ctx context.Context, olderThan time.Duration, limit int, stage, reason string) ([]db.Payment, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx,
		`UPDATE payments SET status = 'failed', failure_stage = $3, failure_reason = $4, updated_at = now()
		 WHERE id IN (SELECT id FROM payments WHERE status = 'pending' AND created_at < now() - make_interval(secs => $1)
		              ORDER BY created_at LIMIT $2 FOR UPDATE SKIP LOCKED)
		 RETURNING `+paymentColumns, olderThan.Seconds(), limit, stage, reason)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[db.Payment])
	return out, MapError(err)
}

func (r *paymentRepository) SetPeriod(ctx context.Context, id string, start, end time.Time) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx,
		`UPDATE payments SET period_start = $2, period_end = $3, updated_at = now() WHERE id = $1`, id, start, end)
	return MapError(err)
}

func (r *paymentRepository) Get(ctx context.Context, userID, id string) (*db.Payment, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT `+paymentColumns+` FROM payments WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return nil, MapError(err)
	}
	p, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.Payment])
	return p, MapError(err)
}

func (r *paymentRepository) ListCompletedByUser(ctx context.Context, userID string, limit int) ([]db.Payment, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx,
		`SELECT `+paymentColumns+` FROM payments WHERE user_id = $1 AND status = 'completed'
		 ORDER BY completed_at DESC, id DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[db.Payment])
	return out, MapError(err)
}
