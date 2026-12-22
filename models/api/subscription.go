package api

import "time"

// CheckoutRequest is the validated body of Checkout. PromoCode is optional.
type CheckoutRequest struct {
	PlanID    string `json:"plan_id" binding:"required,uuid"`
	PromoCode string `json:"promo_code" binding:"max=64"`
	// Email and EmailVerified come from the access token (never from the body): they decide the student discount.
	Email         string `json:"-"`
	EmailVerified bool   `json:"-"`
}

// CheckoutResponse tells the client where to pay. PaymentURL is empty when nothing is due (activated directly).
type CheckoutResponse struct {
	PaymentURL string `json:"payment_url"`
	PaymentID  string `json:"payment_id"`
}

// SubscriptionResponse is a subscription row as returned to its owner.
type SubscriptionResponse struct {
	ID          string    `json:"id"`
	PlanID      string    `json:"plan_id"`
	PromoCodeID *string   `json:"promo_code_id"`
	Status      string    `json:"status"`
	Amount      float64   `json:"amount"`
	StartsAt    time.Time `json:"starts_at"`
	EndsAt      time.Time `json:"ends_at"`
	// Renews is true until the student stops the subscription: a new payment is then asked when the period ends
	// (nothing is charged automatically). StoppedAt is when they stopped it.
	Renews    bool       `json:"renews"`
	StoppedAt *time.Time `json:"stopped_at"`
}

// MySubscriptionResponse is the active subscription with its plan, or the Free plan view (subscription null).
type MySubscriptionResponse struct {
	Subscription *SubscriptionResponse `json:"subscription"`
	Plan         PlanResponse          `json:"plan"`
	IsFree       bool                  `json:"is_free"`
	// Granted is set on the Free view when the team gave the user's email free usage: Plan.Quotas include it.
	Granted bool `json:"granted"`
	// Lapsed is set on the Free view when the last subscription ended without its renewal being paid and the
	// student had not stopped it: the renewal is still due.
	Lapsed *SubscriptionResponse `json:"lapsed"`
	// KeptPrice is the launch price the student keeps when they renew without a gap of more than 7 days (null:
	// none). When it is lower than today's price, Plan is shown at it.
	KeptPrice *float64 `json:"kept_price"`
}

// PaymentResponse is one payment of the user: its state after the return from the gateway, and its receipt.
// Amounts are integer millimes (1/1000 TND): amount is what was paid, discount what the promo code took off.
type PaymentResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	// ReceiptNo is "<year>-<6 digits>", empty until the payment is completed.
	ReceiptNo        string `json:"receipt_no"`
	PlanID           string `json:"plan_id"`
	PlanName         string `json:"plan_name"`
	DurationDays     int    `json:"duration_days"`
	AmountMillimes   int64  `json:"amount_millimes"`
	DiscountMillimes int64  `json:"discount_millimes"`
	// RegularMillimes is the regular price of the plan that day, when it had one: the receipt shows the difference.
	RegularMillimes *int64 `json:"regular_millimes,omitempty"`
	// SaleName is the sale the payment was opened in, when there was one.
	SaleName string `json:"sale_name,omitempty"`
	// StudentPercent is the student discount taken off, when there was one (part of DiscountMillimes).
	StudentPercent int        `json:"student_percent,omitempty"`
	PromoCode      string     `json:"promo_code"`
	Provider       string     `json:"provider"`
	ProviderRef    string     `json:"provider_ref"`
	PeriodStart    *time.Time `json:"period_start"`
	PeriodEnd      *time.Time `json:"period_end"`
	CompletedAt    *time.Time `json:"completed_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

// PaymentListResponse wraps the user's completed payments, newest first.
type PaymentListResponse struct {
	Items []PaymentResponse `json:"items"`
}

// ExpirePendingResponse counts what one sweep of the stale pending payments did: refused by the gateway (Failed),
// left by the payer (Abandoned), or found paid after all, the webhook having been lost (Completed).
type ExpirePendingResponse struct {
	Failed    int `json:"failed"`
	Abandoned int `json:"abandoned"`
	Completed int `json:"completed"`
}

// RenewalRemindersResponse counts the reminders raised by one call: before the end of a period, after a lapse, and
// those that could not be raised (they are tried again at the next call).
type RenewalRemindersResponse struct {
	Due    int `json:"due"`
	Lapsed int `json:"lapsed"`
	Failed int `json:"failed"`
}

// PaymentFailureItem is one failed payment of GET /admin/payments/failures. UserID only: the client looks the person up.
type PaymentFailureItem struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id"`
	PlanName       string    `json:"plan_name"`
	AmountMillimes int64     `json:"amount_millimes"`
	Status         string    `json:"status"`
	Provider       string    `json:"provider"`
	ProviderRef    string    `json:"provider_ref"` // the gateway payment id; ID is what the gateway calls developer_tracking_id
	Stage          string    `json:"stage"`
	Reason         string    `json:"reason"`
	Method         string    `json:"method"`
	Code           string    `json:"code"`
	Detail         string    `json:"detail"`
	CreatedAt      time.Time `json:"created_at"`
}

// PaymentFailuresResponse is the newest failed payments (at most the limit) and how many match before the limit.
type PaymentFailuresResponse struct {
	Items []PaymentFailureItem `json:"items"`
	Total int                  `json:"total"`
}

// ActiveSubscriberItem is one student of GET /admin/subscriptions/active. Granted is always false: free grants are
// matched by email in account-api, which this list does not call, so grants are not shown.
type ActiveSubscriberItem struct {
	UserID   string    `json:"user_id"`
	PlanID   string    `json:"plan_id"`
	PlanName string    `json:"plan_name"`
	EndsAt   time.Time `json:"ends_at"`
	Granted  bool      `json:"granted"`
}

// ActiveSubscribersResponse lists every student whose subscription period includes now, one row per student.
type ActiveSubscribersResponse struct {
	Items []ActiveSubscriberItem `json:"items"`
	Total int                    `json:"total"`
}

// PaymentFailuresQuery holds the raw query of GET /admin/payments/failures; the service validates it.
type PaymentFailuresQuery struct {
	From, To, Kind, Limit string
}
