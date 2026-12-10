package db

import "time"

// OfferBanner maps the single row of table offer_banner: the admin switch of the countdown banner.
type OfferBanner struct {
	Enabled   bool      `db:"enabled" json:"enabled"`
	UpdatedBy *string   `db:"updated_by" json:"updated_by"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`
}
