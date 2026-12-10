package repositories

import (
	"context"

	"9itchi-payments-api/models/db"

	"github.com/jackc/pgx/v5"
)

const offerBannerColumns = `enabled, source, source_id, ends_at, updated_by, updated_at`

// OfferBannerRepository is the only layer that touches PostgreSQL for the banner settings.
type OfferBannerRepository interface {
	// Get returns the single row (seeded on by the migrations).
	Get(ctx context.Context) (*db.OfferBanner, error)
	// Update replaces the settings and records who changed them.
	Update(ctx context.Context, userID string, b *db.OfferBanner) (*db.OfferBanner, error)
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

func (r *offerBannerRepository) Update(ctx context.Context, userID string, b *db.OfferBanner) (*db.OfferBanner, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx,
		`UPDATE offer_banner SET enabled = $1, source = $2, source_id = $3, ends_at = $4, updated_by = $5, updated_at = now()
		 WHERE id RETURNING `+offerBannerColumns, b.Enabled, b.Source, b.SourceID, b.EndsAt, userID)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.OfferBanner])
	return out, MapError(err)
}
