package core

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"9itchi-payments-api/utils"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func flouciCfg(baseURL string) utils.AppConfig {
	return utils.AppConfig{FlouciBaseURL: baseURL, FlouciPublicKey: "pub", FlouciPrivateKey: "priv",
		FlouciWebhookURL: "https://api.example.com/webhooks/flouci", FrontendURL: "https://app.example.com/"}
}

// webhookSig is the X-Flouci-Signature header: t=<ts>,v1=HMAC-SHA256(key, "<ts>.<content>").
func webhookSig(key string, ts time.Time, content string) string {
	sec := strconv.FormatInt(ts.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(sec + "." + content))
	return "t=" + sec + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func TestFactoryRegistersFlouci(t *testing.T) {
	f := NewProviderFactory(flouciCfg("http://x"), nil)
	require.Contains(t, f, "flouci")
	assert.True(t, f["flouci"]().Available())
	assert.NotContains(t, f, "stripe")
}

func TestFlouciCreateCheckout(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v2/generate_payment", r.URL.Path)
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"result":{"payment_id":"ref-1","link":"https://pay.example/ref-1","success":true}}`))
	}))
	defer srv.Close()

	res, err := NewFlouciProvider(flouciCfg(srv.URL), srv.Client()).CreateCheckout(context.Background(), CheckoutRequest{PaymentID: "pay-1", AmountMillimes: 40000})
	require.NoError(t, err)
	assert.Equal(t, CheckoutResult{Ref: "ref-1", URL: "https://pay.example/ref-1"}, res)
	assert.Equal(t, "Bearer pub:priv", auth)
	assert.EqualValues(t, 40000, got["amount"])
	assert.Equal(t, "pay-1", got["developer_tracking_id"])
	assert.Equal(t, "https://app.example.com/settings/billing?payment=success&id=pay-1", got["success_link"])
	assert.Equal(t, "https://app.example.com/settings/billing?payment=failed&id=pay-1", got["fail_link"])
	assert.Equal(t, "https://api.example.com/webhooks/flouci", got["webhook"])
	assert.EqualValues(t, 2, got["webhook_version"], "v2: POST with a JSON body")
}

func TestFlouciCreateCheckoutErrors(t *testing.T) {
	status, body := http.StatusOK, `{"result":{"success":false}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	p := NewFlouciProvider(flouciCfg(srv.URL), srv.Client())
	req := CheckoutRequest{PaymentID: "pay-1", AmountMillimes: 1000}

	_, err := p.CreateCheckout(context.Background(), req)
	assert.Error(t, err, "success=false")
	status = http.StatusInternalServerError
	_, err = p.CreateCheckout(context.Background(), req)
	assert.Error(t, err, "http 500")
	_, err = p.CreateCheckout(context.Background(), CheckoutRequest{PaymentID: "pay-1"})
	assert.Error(t, err, "zero amount")

	noKeys := NewFlouciProvider(utils.AppConfig{FlouciBaseURL: srv.URL}, srv.Client())
	assert.False(t, noKeys.Available())
	_, err = noKeys.CreateCheckout(context.Background(), req)
	assert.ErrorIs(t, err, ErrProviderUnavailable)
}

func TestFlouciVerifyWebhook(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	p := NewFlouciProvider(flouciCfg("http://x"), nil)
	p.(*flouciProvider).now = func() time.Time { return now }
	const key = "priv"
	body := `{"event":"payment.succeeded","event_id":"e1","payment_id":"ref-1","developer_tracking_id":"pay-1"}`
	const rawQuery = "payment_id=ref-1&success=True"
	v1 := func(sig string, q string) WebhookRequest {
		return WebhookRequest{Method: http.MethodGet, RawQuery: q, Signature: sig}
	}
	v2 := func(sig string, b string) WebhookRequest {
		return WebhookRequest{Method: http.MethodPost, Body: []byte(b), Signature: sig}
	}

	t.Run("v1 GET and v2 POST with a valid signature", func(t *testing.T) {
		ref, err := p.VerifyWebhook(v1(webhookSig(key, now, "payment_id=ref-1&success=True"), rawQuery))
		require.NoError(t, err)
		assert.Equal(t, "ref-1", ref)
		ref, err = p.VerifyWebhook(v2(webhookSig(key, now, body), body))
		require.NoError(t, err)
		assert.Equal(t, "ref-1", ref)
	})
	t.Run("v1: success=False and an extra query parameter are signed as received", func(t *testing.T) {
		_, err := p.VerifyWebhook(v1(webhookSig(key, now, "payment_id=ref-1&success=False"), "payment_id=ref-1&success=False&x=1"))
		require.NoError(t, err)
	})
	t.Run("tolerance: 300 s either way is accepted, more is not", func(t *testing.T) {
		for _, d := range []time.Duration{-300 * time.Second, 300 * time.Second} {
			_, err := p.VerifyWebhook(v2(webhookSig(key, now.Add(d), body), body))
			assert.NoError(t, err, d.String())
		}
		for _, d := range []time.Duration{-301 * time.Second, 301 * time.Second, -24 * time.Hour} {
			_, err := p.VerifyWebhook(v2(webhookSig(key, now.Add(d), body), body))
			assert.ErrorIs(t, err, ErrInvalidSignature, d.String())
			_, err = p.VerifyWebhook(v1(webhookSig(key, now.Add(d), "payment_id=ref-1&success=True"), rawQuery))
			assert.ErrorIs(t, err, ErrInvalidSignature, "v1 "+d.String())
		}
	})
	t.Run("tampered content is rejected", func(t *testing.T) {
		sig := webhookSig(key, now, body)
		_, err := p.VerifyWebhook(v2(sig, strings.Replace(body, "ref-1", "ref-2", 1)))
		assert.ErrorIs(t, err, ErrInvalidSignature, "body")
		_, err = p.VerifyWebhook(v2(sig, body+" "))
		assert.ErrorIs(t, err, ErrInvalidSignature, "body is signed byte for byte")
		qsig := webhookSig(key, now, "payment_id=ref-1&success=False")
		_, err = p.VerifyWebhook(v1(qsig, "payment_id=ref-1&success=True"))
		assert.ErrorIs(t, err, ErrInvalidSignature, "success flipped")
		_, err = p.VerifyWebhook(v1(qsig, "payment_id=ref-2&success=False"))
		assert.ErrorIs(t, err, ErrInvalidSignature, "payment_id changed")
		// A v2 signature is not a v1 one and the other way round.
		_, err = p.VerifyWebhook(v1(sig, rawQuery))
		assert.ErrorIs(t, err, ErrInvalidSignature)
	})
	t.Run("wrong key, missing or malformed header", func(t *testing.T) {
		for name, sig := range map[string]string{
			"wrong key": webhookSig("other", now, body), "public key": webhookSig("pub", now, body), "empty": "", "garbage": "zz",
			"no timestamp": "v1=" + strings.Repeat("a", 64), "no v1": "t=" + strconv.FormatInt(now.Unix(), 10),
			"bad timestamp": "t=abc,v1=" + strings.Repeat("a", 64), "old scheme (plain hex of the body)": hex.EncodeToString([]byte(body)),
		} {
			_, err := p.VerifyWebhook(v2(sig, body))
			assert.ErrorIs(t, err, ErrInvalidSignature, name)
		}
	})
	t.Run("without the private key nothing validates", func(t *testing.T) {
		noKey := NewFlouciProvider(utils.AppConfig{}, nil)
		noKey.(*flouciProvider).now = func() time.Time { return now }
		_, err := noKey.VerifyWebhook(v2(webhookSig("", now, body), body))
		assert.ErrorIs(t, err, ErrInvalidSignature)
	})
	t.Run("signed but without a payment reference, or another method", func(t *testing.T) {
		empty := `{"event":"payment.failed"}`
		_, err := p.VerifyWebhook(v2(webhookSig(key, now, empty), empty))
		assert.ErrorIs(t, err, ErrInvalidPayload)
		_, err = p.VerifyWebhook(v2(webhookSig(key, now, "nope"), "nope"))
		assert.ErrorIs(t, err, ErrInvalidPayload, "not JSON")
		_, err = p.VerifyWebhook(v1(webhookSig(key, now, "payment_id=&success=True"), "payment_id=&success=True"))
		assert.ErrorIs(t, err, ErrInvalidPayload)
		_, err = p.VerifyWebhook(WebhookRequest{Method: http.MethodPut, Body: []byte(body), Signature: webhookSig(key, now, body)})
		assert.ErrorIs(t, err, ErrInvalidPayload)
	})
}

func TestFlouciVerifyPayment(t *testing.T) {
	status := "SUCCESS"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v2/verify_payment/ref-1", r.URL.Path)
		assert.Equal(t, "Bearer pub:priv", r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"success":true,"result":{"status":"` + status + `"}}`))
	}))
	defer srv.Close()
	p := NewFlouciProvider(flouciCfg(srv.URL), srv.Client())

	paid, err := p.VerifyPayment(context.Background(), "ref-1")
	require.NoError(t, err)
	assert.True(t, paid)

	status = "PENDING"
	paid, err = p.VerifyPayment(context.Background(), "ref-1")
	require.NoError(t, err)
	assert.False(t, paid)

	_, err = p.VerifyPayment(context.Background(), "")
	assert.Error(t, err)
}

func TestFlouciInspect(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v2/verify_payment/ref-1", r.URL.Path)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	p := NewFlouciProvider(flouciCfg(srv.URL), srv.Client())
	ctx := context.Background()
	long := strings.Repeat("é", 250)

	for _, c := range []struct {
		name string
		body string
		want PaymentInfo
	}{
		{"paid", `{"success":true,"result":{"type":"card","status":"SUCCESS"}}`, PaymentInfo{State: StatePaid}},
		{"preauth is paid", `{"success":true,"result":{"type":"card","status":"PREAUTH_SUCCESS"}}`, PaymentInfo{State: StatePaid}},
		{"pending", `{"success":true,"result":{"type":"NA","status":"PENDING"}}`, PaymentInfo{State: StatePending}},
		{"unknown status is pending", `{"success":true,"result":{"status":"WHATEVER"}}`, PaymentInfo{State: StatePending}},
		{"expired", `{"success":true,"result":{"type":"NA","status":"EXPIRED","details":{}}}`, PaymentInfo{State: StateExpired}},
		{"card declined: code and text, nothing of the payer", `{"success":true,"result":{"type":"card","status":"FAILURE","details":{"details":"Rejected Authorization - Invalid CCV2 [140: processing.error.140]","payment_system":"VISA","name":"Jane Doe","email":"jane@example.com","pan":"4111111111111111"}}}`,
			PaymentInfo{State: StateFailed, Method: "card", Code: "140", Detail: "Rejected Authorization - Invalid CCV2 [140: processing.error.140]"}},
		{"negative code", `{"success":true,"result":{"type":"card","status":"FAILURE","details":{"details":"Bad [-5: x]"}}}`, PaymentInfo{State: StateFailed, Method: "card", Code: "-5", Detail: "Bad [-5: x]"}},
		{"system failure without details", `{"success":true,"result":{"type":"wallet","status":"SYSTEM_FAILURE"}}`, PaymentInfo{State: StateFailed, Method: "wallet"}},
		{"details of an unexpected shape", `{"success":true,"result":{"type":"card","status":"FAILURE","details":"oops"}}`, PaymentInfo{State: StateFailed, Method: "card"}},
		{"text without a code", `{"success":true,"result":{"type":"card","status":"FAILURE","details":{"details":"Declined"}}}`, PaymentInfo{State: StateFailed, Method: "card", Detail: "Declined"}},
		{"text cut at 200 characters", `{"success":true,"result":{"type":"card","status":"FAILURE","details":{"details":"` + long + `"}}}`, PaymentInfo{State: StateFailed, Method: "card", Detail: strings.Repeat("é", 200)}},
	} {
		body = c.body
		got, err := p.Inspect(ctx, "ref-1")
		require.NoError(t, err, c.name)
		assert.Equal(t, c.want, got, c.name)
	}

	body = `{"success":false}`
	_, err := p.Inspect(ctx, "ref-1")
	assert.Error(t, err, "an unsuccessful answer says nothing about the payment")
	_, err = p.Inspect(ctx, "")
	assert.Error(t, err)
}
