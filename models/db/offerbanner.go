package db

import "time"

// OfferBanner maps the single row of table offer_banner: the admin settings of the countdown banner.
type OfferBanner struct {
	Enabled bool `db:"enabled" json:"enabled"`
	// Source is auto (the offer that ends first), or promo, sale or plan: the one picked by SourceID.
	Source   string  `db:"source" json:"source"`
	SourceID *string `db:"source_id" json:"source_id"`
	// EndsAt replaces the end of the picked offer when set.
	EndsAt    *time.Time `db:"ends_at" json:"ends_at"`
	UpdatedBy *string    `db:"updated_by" json:"updated_by"`
	UpdatedAt time.Time  `db:"updated_at" json:"updated_at"`
}
