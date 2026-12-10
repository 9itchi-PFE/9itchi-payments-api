package api

import "time"

// UpdateOfferBannerRequest is the validated body of UpdateOfferBanner.
type UpdateOfferBannerRequest struct {
	Enabled *bool `json:"enabled" binding:"required"`
}

// OfferBannerSettingResponse is the admin switch of the banner.
type OfferBannerSettingResponse struct {
	Enabled   bool      `json:"enabled"`
	UpdatedAt time.Time `json:"updated_at"`
}

// OfferBannerResponse is what the banner shows: the offer that ends first within the window, nil when none.
type OfferBannerResponse struct {
	Offer *Offer `json:"offer"`
}

// Offer is one ending offer. Kind is promo, sale or launch; Key changes when the offer changes, so a closed
// banner stays closed for the same offer only. Percent is 0 when unknown (a fixed-amount code).
type Offer struct {
	Kind    string    `json:"kind"`
	Key     string    `json:"key"`
	Name    string    `json:"name,omitempty"`
	Code    string    `json:"code,omitempty"`
	Percent int       `json:"percent"`
	EndsAt  time.Time `json:"ends_at"`
}
