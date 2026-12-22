package db

import "time"

// Subscription maps table subscriptions.
type Subscription struct {
	ID          string    `db:"id" json:"id"`
	UserID      string    `db:"user_id" json:"user_id"`
	PlanID      string    `db:"plan_id" json:"plan_id"`
	PromoCodeID *string   `db:"promo_code_id" json:"promo_code_id"`
	Status      string    `db:"status" json:"status"`
	Amount      float64   `db:"amount" json:"amount"`
	StartsAt    time.Time `db:"starts_at" json:"starts_at"`
	EndsAt      time.Time `db:"ends_at" json:"ends_at"`
	// StoppedAt is when the student stopped the renewal; nil means a new payment is asked when the period ends.
	StoppedAt *time.Time `db:"stopped_at" json:"stopped_at"`
	// LaunchMillimes is the launch price the student keeps on this plan (nil: none). See KeepGap.
	LaunchMillimes *int64    `db:"launch_millimes" json:"launch_millimes"`
	CreatedAt      time.Time `db:"created_at" json:"created_at"`
	UpdatedAt      time.Time `db:"updated_at" json:"updated_at"`
}

// ActiveSubscriber is the running subscription of one user (the one ending last), with the name of its plan.
type ActiveSubscriber struct {
	UserID   string    `db:"user_id" json:"user_id"`
	PlanID   string    `db:"plan_id" json:"plan_id"`
	PlanName string    `db:"plan_name" json:"plan_name"`
	EndsAt   time.Time `db:"ends_at" json:"ends_at"`
}

// KeepGap is the longest gap between the end of a subscription and its renewal for the student to keep their
// launch price.
const KeepGap = 7 * 24 * time.Hour

// Renewal reminder stages.
const (
	ReminderDue    = "due"    // the period ends soon
	ReminderLapsed = "lapsed" // the period ended and was not renewed
)

// RenewalReminder is one subscription a reminder has just been claimed for, with what the reminder says.
type RenewalReminder struct {
	SubscriptionID string    `db:"id" json:"subscription_id"`
	UserID         string    `db:"user_id" json:"user_id"`
	PlanID         string    `db:"plan_id" json:"plan_id"`
	PlanName       string    `db:"name" json:"plan_name"`
	PlanPrice      float64   `db:"price" json:"plan_price"`
	EndsAt         time.Time `db:"ends_at" json:"ends_at"`
}
