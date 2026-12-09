package api

import "time"

// UpdateAutoPromoRequest is the validated body of UpdateAutoPromo (full replacement).
type UpdateAutoPromoRequest struct {
	Enabled *bool  `json:"enabled" binding:"required"`
	Code    string `json:"code" binding:"max=64"`
}

// AutoPromoResponse is the auto promo as the admin set it.
type AutoPromoResponse struct {
	Enabled   bool      `json:"enabled"`
	Code      string    `json:"code"`
	UpdatedAt time.Time `json:"updated_at"`
}

// MyAutoPromoResponse is the code to apply for the signed-in user; empty when the feature is off.
type MyAutoPromoResponse struct {
	Code string `json:"code"`
}
