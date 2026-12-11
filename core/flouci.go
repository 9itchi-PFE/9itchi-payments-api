package core

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"9itchi-payments-api/utils"
)

const (
	FlouciProviderName = "flouci"
	// FlouciHTTPTimeout bounds every call to the gateway.
	FlouciHTTPTimeout = 30 * time.Second
	maxFlouciBody     = 1 << 20
	// maxFlouciDetail bounds the decline text kept from the gateway.
	maxFlouciDetail = 200
)

type flouciProvider struct {
	baseURL     string
	publicKey   string
	privateKey  string
	webhookURL  string
	frontendURL string
	client      *http.Client
	now         func() time.Time
}

// NewFlouciProvider builds the Flouci gateway client. A nil client gets the default timeout.
func NewFlouciProvider(cfg utils.AppConfig, client *http.Client) PaymentProvider {
	if client == nil {
		client = &http.Client{Timeout: FlouciHTTPTimeout}
	}
	return &flouciProvider{
		baseURL:     strings.TrimRight(cfg.FlouciBaseURL, "/"),
		publicKey:   cfg.FlouciPublicKey,
		privateKey:  cfg.FlouciPrivateKey,
		webhookURL:  cfg.FlouciWebhookURL,
		frontendURL: strings.TrimRight(cfg.FrontendURL, "/"),
		client:      client,
		now:         time.Now,
	}
}

func (f *flouciProvider) Available() bool { return f.publicKey != "" && f.privateKey != "" }

func (f *flouciProvider) do(ctx context.Context, method, path string, body []byte, out any) error {
	if !f.Available() {
		return ErrProviderUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, method, f.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.publicKey+":"+f.privateKey)
	resp, err := f.client.Do(req)
	if err != nil {
		return fmt.Errorf("flouci request: %w", ErrProviderUnavailable)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxFlouciBody))
	if err != nil {
		return fmt.Errorf("flouci read: %w", ErrProviderUnavailable)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("flouci: status %d", resp.StatusCode)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("flouci: unexpected response: %w", err)
	}
	return nil
}

func (f *flouciProvider) CreateCheckout(ctx context.Context, req CheckoutRequest) (CheckoutResult, error) {
	if req.AmountMillimes <= 0 {
		return CheckoutResult{}, fmt.Errorf("flouci: invalid amount")
	}
	payload := map[string]any{
		"amount":                req.AmountMillimes,
		"success_link":          f.frontendURL + ReturnPath(req.PaymentID, "success"),
		"fail_link":             f.frontendURL + ReturnPath(req.PaymentID, "failed"),
		"developer_tracking_id": req.PaymentID,
		"accept_card":           true,
	}
	if sendableWebhookURL(f.webhookURL) {
		payload["webhook"] = f.webhookURL
		// v2 sends a POST with a JSON body (event, payment_id, ...); without it Flouci uses v1, a GET with the
		// payment in the query.
		payload["webhook_version"] = 2
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return CheckoutResult{}, err
	}
	var out struct {
		Result struct {
			PaymentID string `json:"payment_id"`
			Link      string `json:"link"`
			Success   *bool  `json:"success"`
		} `json:"result"`
	}
	if err := f.do(ctx, http.MethodPost, "/api/v2/generate_payment", body, &out); err != nil {
		return CheckoutResult{}, err
	}
	if (out.Result.Success != nil && !*out.Result.Success) || out.Result.PaymentID == "" || out.Result.Link == "" {
		return CheckoutResult{}, fmt.Errorf("flouci: payment rejected")
	}
	return CheckoutResult{Ref: out.Result.PaymentID, URL: out.Result.Link}, nil
}

// webhookTolerance is how far the timestamp of a signature may be from now (replay protection).
const webhookTolerance = 300 * time.Second

// VerifyWebhook checks the X-Flouci-Signature header, `t=<unix ts>,v1=<hex>`: v1 is HMAC-SHA256 of "<t>.<signed content>"
// keyed with the private token. The signed content is the raw body of a v2 POST, and for a v1 GET
// `payment_id=<payment_id>&success=<success>` as received. A missing key, a missing or malformed header, a wrong
// signature or a timestamp more than 300 s from now are all ErrInvalidSignature. Only the payment reference is read
// from a correctly signed callback; the payment is then asked about with Inspect.
func (f *flouciProvider) VerifyWebhook(req WebhookRequest) (string, error) {
	if f.privateKey == "" || req.Signature == "" {
		return "", ErrInvalidSignature
	}
	var ts string
	var sigs []string
	for _, part := range strings.Split(req.Signature, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		switch {
		case ok && k == "t":
			ts = v
		case ok && k == "v1":
			sigs = append(sigs, strings.ToLower(v))
		}
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || len(sigs) == 0 {
		return "", ErrInvalidSignature
	}
	if d := f.now().Sub(time.Unix(sec, 0)); d > webhookTolerance || d < -webhookTolerance {
		return "", ErrInvalidSignature
	}

	var content, ref string
	switch req.Method {
	case http.MethodGet:
		q, err := url.ParseQuery(req.RawQuery)
		if err != nil {
			return "", ErrInvalidSignature
		}
		ref = q.Get("payment_id")
		content = "payment_id=" + ref + "&success=" + q.Get("success")
	case http.MethodPost:
		content = string(req.Body)
	default:
		return "", ErrInvalidPayload
	}
	mac := hmac.New(sha256.New, []byte(f.privateKey))
	mac.Write([]byte(ts + "." + content))
	expected := []byte(hex.EncodeToString(mac.Sum(nil)))
	valid := false
	for _, s := range sigs {
		if hmac.Equal(expected, []byte(s)) {
			valid = true
		}
	}
	if !valid {
		return "", ErrInvalidSignature
	}

	if req.Method == http.MethodPost {
		var body struct {
			PaymentID string `json:"payment_id"`
		}
		if err := json.Unmarshal(req.Body, &body); err != nil {
			return "", ErrInvalidPayload
		}
		ref = body.PaymentID
	}
	if ref == "" {
		return "", ErrInvalidPayload
	}
	return ref, nil
}

func (f *flouciProvider) VerifyPayment(ctx context.Context, ref string) (bool, error) {
	info, err := f.Inspect(ctx, ref)
	return info.State == StatePaid, err
}

// flouciCode finds the bank code in a decline text such as "Rejected Authorization - Invalid CCV2 [140: processing.error.140]".
var flouciCode = regexp.MustCompile(`\[(-?\d+):`)

// Inspect maps the Flouci status (SUCCESS | PREAUTH_SUCCESS paid, FAILURE | SYSTEM_FAILURE failed, EXPIRED expired,
// anything else pending). Of result.details only the decline text is read: the rest holds the payer's data.
func (f *flouciProvider) Inspect(ctx context.Context, ref string) (PaymentInfo, error) {
	if ref == "" {
		return PaymentInfo{}, fmt.Errorf("flouci: payment reference required")
	}
	var out struct {
		Success bool `json:"success"`
		Result  struct {
			Type    string          `json:"type"`
			Status  string          `json:"status"`
			Details json.RawMessage `json:"details"`
		} `json:"result"`
	}
	if err := f.do(ctx, http.MethodGet, "/api/v2/verify_payment/"+url.PathEscape(ref), nil, &out); err != nil {
		return PaymentInfo{}, err
	}
	if !out.Success {
		return PaymentInfo{}, fmt.Errorf("flouci: verify payment not successful")
	}
	info := PaymentInfo{State: StatePending}
	switch out.Result.Status {
	case "SUCCESS", "PREAUTH_SUCCESS":
		info.State = StatePaid
	case "FAILURE", "SYSTEM_FAILURE":
		info.State = StateFailed
	case "EXPIRED":
		info.State = StateExpired
	}
	if info.State == StatePaid || info.State == StatePending {
		return info, nil
	}
	if t := out.Result.Type; t != "" && t != "NA" {
		info.Method = t
	}
	var d struct {
		Details string `json:"details"`
	}
	if json.Unmarshal(out.Result.Details, &d) == nil && d.Details != "" {
		if m := flouciCode.FindStringSubmatch(d.Details); m != nil {
			info.Code = m[1]
		}
		info.Detail = d.Details
		if r := []rune(info.Detail); len(r) > maxFlouciDetail {
			info.Detail = string(r[:maxFlouciDetail])
		}
	}
	return info, nil
}

// sendableWebhookURL skips unset or local URLs, which the gateway cannot reach.
func sendableWebhookURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
		return false
	}
	return true
}
