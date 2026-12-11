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
	// MarkFailed flips a pending payment to failed and stores why (empty method, code, detail are stored as null);
	// flipped=false when it was not pending.
	MarkFailed(ctx context.Context, id string, f db.Failure) (flipped bool, err error)
	// ListStalePending returns the pending payments created more than olderThan ago, oldest first, at most limit.
	ListStalePending(ctx context.Context, olderThan time.Duration, limit int) ([]db.Payment, error)
	// ListFailures returns the failed payments created in [from, to) of one kind (db.FailureKind*), newest first, at
	// most limit, and how many match before the limit.
	ListFailures(ctx context.Context, from, to time.Time, kind string, limit int) (rows []db.PaymentFailureRow, total int, err error)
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

func (r *paymentRepository) MarkFailed(ctx context.Context, id string, f db.Failure) (bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	tag, err := r.store.Conn(ctx).Exec(ctx,
		`UPDATE payments SET status = 'failed', failure_stage = $2, failure_reason = $3, failure_method = NULLIF($4, ''),
		        failure_code = NULLIF($5, ''), failure_detail = NULLIF($6, ''), updated_at = now()
		 WHERE id = $1 AND status = 'pending'`, id, f.Stage, f.Reason, f.Method, f.Code, f.Detail)
	if err != nil {
		return false, MapError(err)
	}
	return tag.RowsAffected() == 1, nil
}

func (r *paymentRepository) ListStalePending(ctx context.Context, olderThan time.Duration, limit int) ([]db.Payment, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx,
		`SELECT `+paymentColumns+` FROM payments WHERE status = 'pending' AND created_at < now() - make_interval(secs => $1)
		 ORDER BY created_at LIMIT $2`, olderThan.Seconds(), limit)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[db.Payment])
	return out, MapError(err)
}

func (r *paymentRepository) ListFailures(ctx context.Context, from, to time.Time, kind string, limit int) ([]db.PaymentFailureRow, int, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx,
		`SELECT p.id, p.user_id, COALESCE(pl.name, '') AS plan_name, p.amount_millimes, p.status, p.provider, COALESCE(p.provider_ref, '') AS provider_ref,
		        COALESCE(p.failure_stage, '') AS stage, COALESCE(p.failure_reason, '') AS reason,
		        COALESCE(p.failure_method, '') AS method, COALESCE(p.failure_code, '') AS code,
		        COALESCE(p.failure_detail, '') AS detail, p.created_at, count(*) OVER () AS total
		 FROM payments p LEFT JOIN plans pl ON pl.id = p.plan_id
		 WHERE p.status = 'failed' AND p.created_at >= $1 AND p.created_at < $2
		   AND ($3 = 'all'
		        OR ($3 = 'abandoned' AND p.failure_reason = 'abandoned')
		        OR ($3 = 'failed' AND p.failure_reason IS DISTINCT FROM 'abandoned'))
		 ORDER BY p.created_at DESC, p.id DESC LIMIT $4`, from, to, kind, limit)
	if err != nil {
		return nil, 0, MapError(err)
	}
	type row struct {
		db.PaymentFailureRow
		Total int `db:"total"`
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[row])
	if err != nil {
		return nil, 0, MapError(err)
	}
	items := make([]db.PaymentFailureRow, len(out))
	total := 0
	for i := range out {
		items[i], total = out[i].PaymentFailureRow, out[i].Total
	}
	return items, total, nil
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
