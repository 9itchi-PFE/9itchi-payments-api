package api

import "time"

// UpdateOfferBannerRequest is the validated body of UpdateOfferBanner (full replacement). Source is auto, promo,
// sale or plan; anything but auto needs SourceID. EndsAt (RFC 3339, empty = the offer's own end) replaces the end.
type UpdateOfferBannerRequest struct {
	Enabled  *bool      `json:"enabled" binding:"required"`
	Source   string     `json:"source" binding:"omitempty,oneof=auto promo sale plan"`
	SourceID string     `json:"source_id" binding:"max=64"`
	EndsAt   *time.Time `json:"ends_at"`
}

// OfferBannerSettingResponse is the admin settings of the banner.
type OfferBannerSettingResponse struct {
	Enabled   bool       `json:"enabled"`
	Source    string     `json:"source"`
	SourceID  string     `json:"source_id"`
	EndsAt    *time.Time `json:"ends_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// OfferBannerResponse is what the banner shows: the offer to count down to, nil when none.
type OfferBannerResponse struct {
	Offer *Offer `json:"offer"`
}

// Offer is one ending offer. Kind is promo, sale or launch; Key changes when the offer changes, so a closed banner
// stays closed for the same offer only. Percent is the share of the price; for a fixed-amount
// code it is worked out on the dearest plan the code applies to, and Amount is the amount in TND.
type Offer struct {
	Kind    string    `json:"kind"`
	Key     string    `json:"key"`
	Name    string    `json:"name,omitempty"`
	Code    string    `json:"code,omitempty"`
	Percent int       `json:"percent"`
	Amount  float64   `json:"amount,omitempty"`
	EndsAt  time.Time `json:"ends_at"`
}
