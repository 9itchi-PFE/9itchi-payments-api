package repositories

import (
	"context"

	"9itchi-payments-api/models/db"

	"github.com/jackc/pgx/v5"
)

const offerBannerColumns = `enabled, updated_by, updated_at`

// OfferBannerRepository is the only layer that touches PostgreSQL for the banner switch.
type OfferBannerRepository interface {
	// Get returns the single row (seeded on by the migrations).
	Get(ctx context.Context) (*db.OfferBanner, error)
	// Update sets the switch and records who changed it.
	Update(ctx context.Context, userID string, enabled bool) (*db.OfferBanner, error)
}

type offerBannerRepository struct {
	store *Store
}

func NewOfferBannerRepository(store *Store) OfferBannerRepository {
	return &offerBannerRepository{store: store}
}

func (r *offerBannerRepository) Get(ctx context.Context) (*db.OfferBanner, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT `+offerBannerColumns+` FROM offer_banner WHERE id`)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.OfferBanner])
	return out, MapError(err)
}

func (r *offerBannerRepository) Update(ctx context.Context, userID string, enabled bool) (*db.OfferBanner, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx,
		`UPDATE offer_banner SET enabled = $1, updated_by = $2, updated_at = now() WHERE id RETURNING `+offerBannerColumns, enabled, userID)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.OfferBanner])
	return out, MapError(err)
}
