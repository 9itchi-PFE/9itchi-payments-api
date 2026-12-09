package db

import "time"

// AutoPromo maps the single row of table auto_promo: the promo code the subscribe form applies by itself.
type AutoPromo struct {
	Enabled   bool      `db:"enabled" json:"enabled"`
	Code      string    `db:"code" json:"code"`
	UpdatedBy *string   `db:"updated_by" json:"updated_by"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`
}
