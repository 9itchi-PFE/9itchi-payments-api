package repositories

import (
	"context"

	"9itchi-payments-api/models/db"

	"github.com/jackc/pgx/v5"
)

const autoPromoColumns = `enabled, code, updated_by, updated_at`

// AutoPromoRepository is the only layer that touches PostgreSQL for the auto promo.
type AutoPromoRepository interface {
	// Get returns the single auto promo row (seeded by the migrations).
	Get(ctx context.Context) (*db.AutoPromo, error)
	// Update replaces the switch and the code and records who changed them.
	Update(ctx context.Context, userID string, a *db.AutoPromo) (*db.AutoPromo, error)
}

type autoPromoRepository struct {
	store *Store
}

func NewAutoPromoRepository(store *Store) AutoPromoRepository {
	return &autoPromoRepository{store: store}
}

func (r *autoPromoRepository) Get(ctx context.Context) (*db.AutoPromo, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT `+autoPromoColumns+` FROM auto_promo WHERE id`)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.AutoPromo])
	return out, MapError(err)
}

func (r *autoPromoRepository) Update(ctx context.Context, userID string, a *db.AutoPromo) (*db.AutoPromo, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx,
		`UPDATE auto_promo SET enabled = $1, code = $2, updated_by = $3, updated_at = now()
		 WHERE id RETURNING `+autoPromoColumns, a.Enabled, a.Code, userID)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.AutoPromo])
	return out, MapError(err)
}
