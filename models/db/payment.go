package db

import "time"

// Payment maps table payments. Amounts are integer millimes (1/1000 TND).
type Payment struct {
	ID               string  `db:"id" json:"id"`
	UserID           string  `db:"user_id" json:"user_id"`
	PlanID           string  `db:"plan_id" json:"plan_id"`
	PromoCodeID      *string `db:"promo_code_id" json:"promo_code_id"`
	Provider         string  `db:"provider" json:"provider"`
	ProviderRef      *string `db:"provider_ref" json:"provider_ref"`
	Status           string  `db:"status" json:"status"`
	AmountMillimes   int64   `db:"amount_millimes" json:"amount_millimes"`
	DiscountMillimes int64   `db:"discount_millimes" json:"discount_millimes"`
	// RegularMillimes is the plan's regular price when the payment was opened (nil: the plan had none).
	RegularMillimes *int64 `db:"regular_millimes" json:"regular_millimes"`
	// SaleName is the sale the payment was opened in ("" when none): the receipt names it.
	SaleName string `db:"sale_name" json:"sale_name"`
	// LaunchMillimes is the launch price this payment charged before a promo code (nil: not a launch price).
	LaunchMillimes *int64 `db:"launch_millimes" json:"launch_millimes"`
	// StudentPercent is the student discount taken off after any promo code (0: none).
	StudentPercent int        `db:"student_percent" json:"student_percent"`
	CompletedAt    *time.Time `db:"completed_at" json:"completed_at"`
	// ReceiptNo is set when the payment completes; PeriodStart and PeriodEnd are the days it paid for.
	ReceiptNo   *int64     `db:"receipt_no" json:"receipt_no"`
	PeriodStart *time.Time `db:"period_start" json:"period_start"`
	PeriodEnd   *time.Time `db:"period_end" json:"period_end"`
	CreatedAt   time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt   time.Time  `db:"updated_at" json:"updated_at"`
}

// Failure is why a payment ended in failure: where (Stage) and why (Reason), plus what the gateway said (Method, Code,
// Detail: all may be empty, never the payer's details).
type Failure struct {
	Stage, Reason, Method, Code, Detail string
}

// PaymentFailureRow is one failed payment as the admin list shows it: no payer name or email, only the user id.
// Null failure columns (payments failed before they existed) read as "".
type PaymentFailureRow struct {
	ID             string    `db:"id"`
	UserID         string    `db:"user_id"`
	PlanName       string    `db:"plan_name"`
	AmountMillimes int64     `db:"amount_millimes"`
	Status         string    `db:"status"`
	Provider       string    `db:"provider"`
	ProviderRef    string    `db:"provider_ref"`
	Stage          string    `db:"stage"`
	Reason         string    `db:"reason"`
	Method         string    `db:"method"`
	Code           string    `db:"code"`
	Detail         string    `db:"detail"`
	CreatedAt      time.Time `db:"created_at"`
}

// Kinds of failed payment the admin list filters on.
const (
	FailureKindFailed    = "failed"    // failed and not abandoned: refused by the gateway or broken at checkout
	FailureKindAbandoned = "abandoned" // the payer left
	FailureKindAll       = "all"
)
