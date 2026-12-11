package core

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"9itchi-payments-api/utils"
)

var (
	// ErrProviderUnavailable means the gateway is not configured or could not be reached.
	ErrProviderUnavailable = errors.New("payment provider unavailable")
	// ErrInvalidSignature means the webhook signature is missing, wrong, too old or cannot be checked (no key).
	ErrInvalidSignature = errors.New("invalid webhook signature")
	// ErrInvalidPayload means a correctly signed webhook body has no payment reference.
	ErrInvalidPayload = errors.New("invalid webhook payload")
)

// CheckoutRequest is what a provider needs to open a payment. AmountMillimes is in 1/1000 TND.
type CheckoutRequest struct {
	PaymentID      string
	AmountMillimes int64
}

// ReturnPath is the page of the client the gateway sends the user back to; the client then asks
// POST /payments/:id/verify what really happened (the query string is never trusted).
func ReturnPath(paymentID, outcome string) string {
	return "/settings/billing?payment=" + outcome + "&id=" + url.QueryEscape(paymentID)
}

// CheckoutResult is the provider's reference for the payment and the URL the user pays at.
type CheckoutResult struct {
	Ref string
	URL string
}

// PaymentState is where the gateway says a payment stands.
type PaymentState string

const (
	StatePaid    PaymentState = "paid"
	StateFailed  PaymentState = "failed"  // refused (declined card, gateway error)
	StateExpired PaymentState = "expired" // the payer left: the gateway let the payment lapse
	StatePending PaymentState = "pending"
)

// PaymentInfo is what the gateway says about one payment. Method (card, wallet, ...), Code (bank decline code) and
// Detail (decline text, at most 200 characters) may be empty. Nothing about the payer is ever kept here.
type PaymentInfo struct {
	State  PaymentState
	Method string
	Code   string
	Detail string
}

// WebhookRequest is a provider callback as received: its HTTP method, raw query string and raw body (signatures are
// computed over them byte for byte), and the signature header.
type WebhookRequest struct {
	Method    string
	RawQuery  string
	Body      []byte
	Signature string
}

// PaymentProvider is one pluggable gateway (Flouci, ...). Register it in NewProviderFactory.
type PaymentProvider interface {
	// Available reports whether the gateway credentials are configured.
	Available() bool
	CreateCheckout(ctx context.Context, req CheckoutRequest) (CheckoutResult, error)
	// VerifyWebhook checks the signature of a callback in constant time and returns the provider payment reference.
	// What it says is never trusted beyond that reference: the payment is then asked about with Inspect.
	VerifyWebhook(req WebhookRequest) (ref string, err error)
	// VerifyPayment asks the gateway whether the payment is really paid (the webhook body is never trusted).
	VerifyPayment(ctx context.Context, ref string) (paid bool, err error)
	// Inspect asks the gateway where the payment stands and why it failed (the webhook body is never trusted).
	Inspect(ctx context.Context, ref string) (PaymentInfo, error)
}

type ProviderFactory map[string]func() PaymentProvider

// NewProviderFactory registers every provider by name; callers dispatch with a map lookup.
func NewProviderFactory(cfg utils.AppConfig, client *http.Client) ProviderFactory {
	return ProviderFactory{
		FlouciProviderName: func() PaymentProvider { return NewFlouciProvider(cfg, client) },
	}
}
