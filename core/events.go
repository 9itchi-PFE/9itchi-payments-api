package core

import (
	"context"

	"9itchi-payments-api/utils"

	"go.uber.org/zap"
)

// Event names exchanged over RabbitMQ (exchange "9itchi.events"). Never rename a published name.
const (
	EventUserRegistered      = "user.registered"
	EventEmailSent           = "email.sent"
	EventEmailFailed         = "email.failed"
	EventEmailOpened         = "email.opened"
	EventJobsMatched         = "jobs.matched"
	EventSubscriptionCreated = "subscription.created"
	EventPaymentCompleted    = "payment.completed"
	// EventPaymentFailed: a payment ended in failure. Payload: user_id, plan_id, payment_id, amount_millimes,
	// provider, stage (checkout_error | return_failed | pending_timeout), reason (provider_unavailable |
	// provider_error | declined | abandoned).
	EventPaymentFailed = "payment.failed"
	// EventSubscriptionRenewalDue: a renewing subscription ends soon (stage "due") or ended without a renewal ("lapsed").
	EventSubscriptionRenewalDue = "subscription.renewal_due"
	// EventSubscriptionGifted: the team gave a student free days of a plan (no payment, no receipt).
	EventSubscriptionGifted = "subscription.gifted"
)

// Publisher sends domain events. Swap LogPublisher for a RabbitMQ implementation without touching services.
type Publisher interface {
	Publish(ctx context.Context, event string, payload any) error
}

// LogPublisher logs the event name only (never the payload). Default until RabbitMQ is wired.
type LogPublisher struct{}

func (LogPublisher) Publish(_ context.Context, event string, _ any) error {
	utils.Logger.Info("event", zap.String("name", event))
	return nil
}
