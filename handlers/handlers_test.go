package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"9itchi-payments-api/core"
	"9itchi-payments-api/models"
	"9itchi-payments-api/models/api"
	"9itchi-payments-api/services"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

type mockPlanSvc struct {
	list    func() (*api.PlanListResponse, *models.ApiError)
	create  func(api.CreatePlanRequest) (*api.PlanResponse, *models.ApiError)
	quotas  func(string) (*api.QuotasResponse, *models.ApiError)
	deactiv func(string) (*api.PlanResponse, *models.ApiError)
}

func (m *mockPlanSvc) ListPlans(context.Context) (*api.PlanListResponse, *models.ApiError) {
	return m.list()
}
func (m *mockPlanSvc) ListAllPlans(context.Context) (*api.PlanListResponse, *models.ApiError) {
	return m.list()
}
func (m *mockPlanSvc) CreatePlan(_ context.Context, _ string, r api.CreatePlanRequest) (*api.PlanResponse, *models.ApiError) {
	return m.create(r)
}
func (m *mockPlanSvc) UpdatePlan(context.Context, string, string, api.UpdatePlanRequest) (*api.PlanResponse, *models.ApiError) {
	return nil, models.NotImplemented()
}
func (m *mockPlanSvc) DeactivatePlan(_ context.Context, _ string, id string) (*api.PlanResponse, *models.ApiError) {
	return m.deactiv(id)
}
func (m *mockPlanSvc) GetQuotas(_ context.Context, id string) (*api.QuotasResponse, *models.ApiError) {
	return m.quotas(id)
}

type mockPromoSvc struct {
	validate func(api.ValidatePromoRequest) (*api.ValidatePromoResponse, *models.ApiError)
}

func (m *mockPromoSvc) ValidatePromo(_ context.Context, _ string, r api.ValidatePromoRequest) (*api.ValidatePromoResponse, *models.ApiError) {
	return m.validate(r)
}
func (m *mockPromoSvc) ListPromos(context.Context, string) (*api.PromoListResponse, *models.ApiError) {
	return &api.PromoListResponse{Items: []api.PromoResponse{}}, nil
}
func (m *mockPromoSvc) CreatePromo(context.Context, string, api.CreatePromoRequest) (*api.PromoResponse, *models.ApiError) {
	return &api.PromoResponse{ID: "p"}, nil
}
func (m *mockPromoSvc) UpdatePromo(context.Context, string, string, api.UpdatePromoRequest) (*api.PromoResponse, *models.ApiError) {
	return &api.PromoResponse{ID: "p"}, nil
}
func (m *mockPromoSvc) DeletePromo(context.Context, string, string) (*api.MessageResponse, *models.ApiError) {
	return &api.MessageResponse{Message: "ok"}, nil
}

type mockSubSvc struct {
	me       func(string) (*api.MySubscriptionResponse, *models.ApiError)
	checkout func(api.CheckoutRequest) (*api.CheckoutResponse, *models.ApiError)
	webhook  func(provider string, req core.WebhookRequest) (*api.MessageResponse, *models.ApiError)
	// paymentsOf is the user whose payments were last asked for.
	paymentsOf string
}

func (m *mockSubSvc) Checkout(_ context.Context, _ string, r api.CheckoutRequest) (*api.CheckoutResponse, *models.ApiError) {
	return m.checkout(r)
}
func (m *mockSubSvc) ListPayments(_ context.Context, uid string) (*api.PaymentListResponse, *models.ApiError) {
	m.paymentsOf = uid
	if uid == "nope" {
		return nil, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("invalid user id")}
	}
	return &api.PaymentListResponse{Items: []api.PaymentResponse{{ID: "p1", Status: "completed", ReceiptNo: "2026-000001"}}}, nil
}
func (m *mockSubSvc) VerifyPayment(_ context.Context, _ string, id string) (*api.PaymentResponse, *models.ApiError) {
	if id == "missing" {
		return nil, &models.ApiError{Code: http.StatusNotFound, Error: errors.New("payment not found")}
	}
	return &api.PaymentResponse{ID: id, Status: "pending"}, nil
}
func (m *mockSubSvc) MySubscription(_ context.Context, uid string) (*api.MySubscriptionResponse, *models.ApiError) {
	return m.me(uid)
}
func (m *mockSubSvc) CancelSubscription(context.Context, string) (*api.MySubscriptionResponse, *models.ApiError) {
	return &api.MySubscriptionResponse{Subscription: &api.SubscriptionResponse{ID: "s", Renews: false}}, nil
}
func (m *mockSubSvc) ResumeSubscription(context.Context, string) (*api.MySubscriptionResponse, *models.ApiError) {
	return &api.MySubscriptionResponse{Subscription: &api.SubscriptionResponse{ID: "s", Renews: true}}, nil
}
func (m *mockSubSvc) SendRenewalReminders(context.Context) (*api.RenewalRemindersResponse, *models.ApiError) {
	return &api.RenewalRemindersResponse{Due: 2, Lapsed: 1}, nil
}
func (m *mockSubSvc) ListFailures(_ context.Context, q api.PaymentFailuresQuery) (*api.PaymentFailuresResponse, *models.ApiError) {
	if q.From == "bad" {
		return nil, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("invalid from date")}
	}
	return &api.PaymentFailuresResponse{Items: []api.PaymentFailureItem{{ID: "p1", Reason: q.Kind + q.Limit}}, Total: 7}, nil
}
func (m *mockSubSvc) ListActive(context.Context) (*api.ActiveSubscribersResponse, *models.ApiError) {
	return &api.ActiveSubscribersResponse{Items: []api.ActiveSubscriberItem{{UserID: "u1", PlanID: "p1", PlanName: "Mensuel"}}, Total: 1}, nil
}
func (m *mockSubSvc) ExpirePendingPayments(context.Context) (*api.ExpirePendingResponse, *models.ApiError) {
	return &api.ExpirePendingResponse{Failed: 3, Abandoned: 2, Completed: 1}, nil
}
func (m *mockSubSvc) Webhook(_ context.Context, provider string, req core.WebhookRequest) (*api.MessageResponse, *models.ApiError) {
	return m.webhook(provider, req)
}

// do runs one handler on a gin engine so path params and JSON binding behave as in production.
func do(method, route, path, body string, h gin.HandlerFunc) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Handle(method, route, func(c *gin.Context) { c.Set("user_id", "u-1"); h(c) })
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func TestListPlansHandler(t *testing.T) {
	svc := &mockPlanSvc{list: func() (*api.PlanListResponse, *models.ApiError) {
		return &api.PlanListResponse{Items: []api.PlanResponse{{ID: "1", Name: "Free", Quotas: map[string]int{"resumes": 3}}}}, nil
	}}
	w := do(http.MethodGet, "/plans", "/plans", "", ListPlans(svc))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"items"`)
	assert.Contains(t, w.Body.String(), `"duration_days"`)
}

func TestListPlansHandlerError(t *testing.T) {
	svc := &mockPlanSvc{list: func() (*api.PlanListResponse, *models.ApiError) {
		return nil, &models.ApiError{Code: http.StatusInternalServerError, Error: errors.New("internal server error")}
	}}
	w := do(http.MethodGet, "/plans", "/plans", "", ListPlans(svc))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.JSONEq(t, `{"error":"internal server error","status":500}`, w.Body.String())
}

func TestCreatePlanHandler(t *testing.T) {
	svc := &mockPlanSvc{create: func(r api.CreatePlanRequest) (*api.PlanResponse, *models.ApiError) {
		return &api.PlanResponse{ID: "n", Name: r.Name}, nil
	}}
	tests := []struct {
		name string
		body string
		want int
	}{
		{"ok", `{"name":"Pro","price":10,"duration_days":30,"quotas":{"resumes":10}}`, http.StatusCreated},
		{"negative price", `{"name":"Pro","price":-1,"duration_days":30,"quotas":{}}`, http.StatusBadRequest},
		{"with regular price", `{"name":"Pro","price":35,"regular_price":50,"duration_days":30,"quotas":{}}`, http.StatusCreated},
		{"zero regular price", `{"name":"Pro","price":35,"regular_price":0,"duration_days":30,"quotas":{}}`, http.StatusBadRequest},
		{"zero duration", `{"name":"Pro","price":1,"duration_days":0,"quotas":{}}`, http.StatusBadRequest},
		{"missing name", `{"price":1,"duration_days":5,"quotas":{}}`, http.StatusBadRequest},
		{"bad json", `{`, http.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := do(http.MethodPost, "/admin/plans", "/admin/plans", tc.body, CreatePlan(svc))
			assert.Equal(t, tc.want, w.Code)
			if tc.want != http.StatusCreated {
				assert.Contains(t, w.Body.String(), `"error"`)
			}
		})
	}
}

func TestDeactivatePlanHandlerNotFound(t *testing.T) {
	svc := &mockPlanSvc{deactiv: func(id string) (*api.PlanResponse, *models.ApiError) {
		assert.Equal(t, "abc", id)
		return nil, &models.ApiError{Code: http.StatusNotFound, Error: errors.New("plan not found")}
	}}
	w := do(http.MethodDelete, "/admin/plans/:id", "/admin/plans/abc", "", DeactivatePlan(svc))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestGetQuotasHandler(t *testing.T) {
	svc := &mockPlanSvc{quotas: func(id string) (*api.QuotasResponse, *models.ApiError) {
		return &api.QuotasResponse{UserID: id, Quotas: map[string]int{"resumes": 3}}, nil
	}}
	w := do(http.MethodGet, "/internal/quotas/:userId", "/internal/quotas/u9", "", GetQuotas(svc))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"user_id":"u9","plan_id":"","plan_name":"","quotas":{"resumes":3},"period_start":null}`, w.Body.String())
}

func TestValidatePromoHandler(t *testing.T) {
	svc := &mockPromoSvc{validate: func(r api.ValidatePromoRequest) (*api.ValidatePromoResponse, *models.ApiError) {
		return &api.ValidatePromoResponse{Valid: true, DiscountAmount: 5, FinalPrice: 45}, nil
	}}
	w := do(http.MethodPost, "/promo-codes/validate", "/promo-codes/validate",
		`{"code":"SAVE","plan_id":"11111111-1111-1111-1111-111111111111"}`, ValidatePromo(svc))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"valid":true,"discount_amount":5,"final_price":45}`, w.Body.String())

	for _, body := range []string{`{"code":"SAVE","plan_id":"nope"}`, `{"plan_id":"11111111-1111-1111-1111-111111111111"}`} {
		w = do(http.MethodPost, "/promo-codes/validate", "/promo-codes/validate", body, ValidatePromo(svc))
		assert.Equal(t, http.StatusBadRequest, w.Code, body)
	}
}

func TestCreatePromoHandlerValidation(t *testing.T) {
	svc := &mockPromoSvc{}
	ok := `{"code":"WELCOME","type":"percentage","value":10,"valid_from":"2026-01-01T00:00:00Z","valid_until":"2026-02-01T00:00:00Z","usage_limit":0,"plan_ids":[]}`
	assert.Equal(t, http.StatusCreated, do(http.MethodPost, "/admin/promo-codes", "/admin/promo-codes", ok, CreatePromo(svc)).Code)

	bad := `{"code":"WELCOME","type":"bogus","value":10,"valid_from":"2026-01-01T00:00:00Z","valid_until":"2026-02-01T00:00:00Z"}`
	assert.Equal(t, http.StatusBadRequest, do(http.MethodPost, "/admin/promo-codes", "/admin/promo-codes", bad, CreatePromo(svc)).Code)

	badPlan := `{"code":"WELCOME","type":"fixed","value":10,"valid_from":"2026-01-01T00:00:00Z","valid_until":"2026-02-01T00:00:00Z","plan_ids":["x"]}`
	assert.Equal(t, http.StatusBadRequest, do(http.MethodPost, "/admin/promo-codes", "/admin/promo-codes", badPlan, CreatePromo(svc)).Code)
}

func TestMySubscriptionHandler(t *testing.T) {
	svc := &mockSubSvc{me: func(uid string) (*api.MySubscriptionResponse, *models.ApiError) {
		assert.Equal(t, "u-1", uid, "user id comes from the auth context")
		return &api.MySubscriptionResponse{IsFree: true, Plan: api.PlanResponse{Name: "Free"}}, nil
	}}
	w := do(http.MethodGet, "/subscriptions/me", "/subscriptions/me", "", MySubscription(svc))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"is_free":true`)
	assert.Contains(t, w.Body.String(), `"subscription":null`)
}

// The team reads the plan and the payments of the student named in the path, not their own.
func TestUserSubscriptionAndPaymentsHandlers(t *testing.T) {
	const student = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
	svc := &mockSubSvc{me: func(uid string) (*api.MySubscriptionResponse, *models.ApiError) {
		if uid != student {
			return nil, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("invalid user id")}
		}
		return &api.MySubscriptionResponse{IsFree: true, Plan: api.PlanResponse{Name: "Free"}}, nil
	}}
	w := do(http.MethodGet, "/admin/users/:id/subscription", "/admin/users/"+student+"/subscription", "", UserSubscription(svc))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"is_free":true`)
	w = do(http.MethodGet, "/admin/users/:id/subscription", "/admin/users/nope/subscription", "", UserSubscription(svc))
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = do(http.MethodGet, "/admin/users/:id/payments", "/admin/users/"+student+"/payments", "", UserPayments(svc))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, student, svc.paymentsOf)
	assert.Contains(t, w.Body.String(), `"receipt_no":"2026-000001"`)
	w = do(http.MethodGet, "/admin/users/:id/payments", "/admin/users/nope/payments", "", UserPayments(svc))
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCheckoutHandler(t *testing.T) {
	svc := &mockSubSvc{checkout: func(r api.CheckoutRequest) (*api.CheckoutResponse, *models.ApiError) {
		return &api.CheckoutResponse{PaymentURL: "https://pay.example/x", PaymentID: "pay-1"}, nil
	}}
	body := `{"plan_id":"11111111-1111-1111-1111-111111111111","promo_code":"SAVE"}`
	w := do(http.MethodPost, "/subscriptions/checkout", "/subscriptions/checkout", body, Checkout(svc))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"payment_url":"https://pay.example/x","payment_id":"pay-1"}`, w.Body.String())

	for _, bad := range []string{`{}`, `{"plan_id":"nope"}`, `{`} {
		w = do(http.MethodPost, "/subscriptions/checkout", "/subscriptions/checkout", bad, Checkout(svc))
		assert.Equal(t, http.StatusBadRequest, w.Code, bad)
	}
}

func TestWebhookHandler(t *testing.T) {
	var gotProvider string
	var gotReq core.WebhookRequest
	svc := &mockSubSvc{webhook: func(provider string, req core.WebhookRequest) (*api.MessageResponse, *models.ApiError) {
		gotProvider, gotReq = provider, req
		if req.Signature != "good" {
			return nil, &models.ApiError{Code: http.StatusUnauthorized, Error: errors.New("invalid signature")}
		}
		return &api.MessageResponse{Message: "ok"}, nil
	}}
	run := func(method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.GET("/webhooks/:provider", Webhook(svc))
		r.POST("/webhooks/:provider", Webhook(svc))
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		r.ServeHTTP(w, req)
		return w
	}

	// v2: POST with the raw body.
	w := run(http.MethodPost, "/webhooks/flouci", `{"payment_id":"r1"}`, map[string]string{"X-Flouci-Signature": "good"})
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "flouci", gotProvider)
	assert.Equal(t, core.WebhookRequest{Method: http.MethodPost, Body: []byte(`{"payment_id":"r1"}`), Signature: "good"}, gotReq,
		"raw body is passed untouched for signature checks")

	// v1: GET with the payment in the query.
	w = run(http.MethodGet, "/webhooks/flouci?payment_id=r1&success=True", "", map[string]string{"X-Flouci-Signature": "good"})
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, http.MethodGet, gotReq.Method)
	assert.Equal(t, "payment_id=r1&success=True", gotReq.RawQuery, "raw query is passed untouched")

	// The header without the X- prefix is read too.
	w = run(http.MethodGet, "/webhooks/flouci?payment_id=r1", "", map[string]string{"Flouci-Signature": "good"})
	assert.Equal(t, http.StatusOK, w.Code)

	for _, m := range []string{http.MethodGet, http.MethodPost} {
		w = run(m, "/webhooks/flouci?payment_id=r1", "{}", map[string]string{"X-Flouci-Signature": "forged"})
		assert.Equal(t, http.StatusUnauthorized, w.Code, m)
		assert.Contains(t, w.Body.String(), `"error":"invalid signature"`)
		w = run(m, "/webhooks/flouci?payment_id=r1", "{}", nil)
		assert.Equal(t, http.StatusUnauthorized, w.Code, m+" without a signature")
	}
}

func TestCancelSubscriptionHandler(t *testing.T) {
	w := do(http.MethodPost, "/subscriptions/cancel", "/subscriptions/cancel", "", CancelSubscription(&mockSubSvc{}))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"renews":false`)

	w = do(http.MethodPost, "/subscriptions/resume", "/subscriptions/resume", "", ResumeSubscription(&mockSubSvc{}))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"renews":true`)
}

func TestPaymentHandlers(t *testing.T) {
	w := do(http.MethodGet, "/payments", "/payments", "", ListPayments(&mockSubSvc{}))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"receipt_no":"2026-000001"`)

	w = do(http.MethodPost, "/payments/:id/verify", "/payments/p1/verify", "", VerifyPayment(&mockSubSvc{}))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"status":"pending"`)

	w = do(http.MethodPost, "/payments/:id/verify", "/payments/missing/verify", "", VerifyPayment(&mockSubSvc{}))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

type mockIssuerSvc struct{ fail bool }

func (m *mockIssuerSvc) GetReceiptIssuer(context.Context) (*api.ReceiptIssuerResponse, *models.ApiError) {
	if m.fail {
		return nil, &models.ApiError{Code: http.StatusInternalServerError, Error: errors.New("internal server error")}
	}
	return &api.ReceiptIssuerResponse{LegalName: "Example SARL"}, nil
}
func (m *mockIssuerSvc) UpdateReceiptIssuer(_ context.Context, _ string, r api.UpdateReceiptIssuerRequest) (*api.ReceiptIssuerResponse, *models.ApiError) {
	return &api.ReceiptIssuerResponse{LegalName: r.LegalName, TaxID: r.TaxID}, nil
}

func TestReceiptIssuerHandlers(t *testing.T) {
	w := do(http.MethodGet, "/receipt-issuer", "/receipt-issuer", "", GetReceiptIssuer(&mockIssuerSvc{}))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"legal_name":"Example SARL"`)
	assert.Contains(t, w.Body.String(), `"tax_id":""`, "an unknown field is sent empty, not left out")

	w = do(http.MethodGet, "/receipt-issuer", "/receipt-issuer", "", GetReceiptIssuer(&mockIssuerSvc{fail: true}))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), `"error"`)

	tests := []struct {
		name string
		body string
		want int
	}{
		{"ok", `{"legal_name":"Example SARL","tax_id":"0000000/A/A/M/000"}`, http.StatusOK},
		{"all empty is allowed", `{}`, http.StatusOK},
		{"legal name too long", `{"legal_name":"` + strings.Repeat("a", 201) + `"}`, http.StatusBadRequest},
		{"tax id too long", `{"tax_id":"` + strings.Repeat("1", 51) + `"}`, http.StatusBadRequest},
		{"bad json", `{`, http.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := do(http.MethodPut, "/admin/receipt-issuer", "/admin/receipt-issuer", tc.body, UpdateReceiptIssuer(&mockIssuerSvc{}))
			assert.Equal(t, tc.want, w.Code)
			if tc.want != http.StatusOK {
				assert.Contains(t, w.Body.String(), `"error"`)
			}
		})
	}
}

func TestSendRenewalRemindersHandler(t *testing.T) {
	w := do(http.MethodPost, "/internal/subscriptions/renewal-reminders", "/internal/subscriptions/renewal-reminders", "", SendRenewalReminders(&mockSubSvc{}))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"due":2,"lapsed":1,"failed":0}`, w.Body.String())
}

func TestListPaymentFailuresHandler(t *testing.T) {
	w := do(http.MethodGet, "/admin/payments/failures", "/admin/payments/failures?kind=all&limit=5", "", ListPaymentFailures(&mockSubSvc{}))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"reason":"all5"`, "query reaches the service")
	assert.Contains(t, w.Body.String(), `"total":7`)
	w = do(http.MethodGet, "/admin/payments/failures", "/admin/payments/failures?from=bad", "", ListPaymentFailures(&mockSubSvc{}))
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestListActiveSubscriptionsHandler(t *testing.T) {
	w := do(http.MethodGet, "/admin/subscriptions/active", "/admin/subscriptions/active", "", ListActiveSubscriptions(&mockSubSvc{}))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"items":[{"user_id":"u1","plan_id":"p1","plan_name":"Mensuel","ends_at":"0001-01-01T00:00:00Z","granted":false}],"total":1}`, w.Body.String())
}

func TestExpirePendingPaymentsHandler(t *testing.T) {
	w := do(http.MethodPost, "/internal/payments/expire-pending", "/internal/payments/expire-pending", "", ExpirePendingPayments(&mockSubSvc{}))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"failed":3,"abandoned":2,"completed":1}`, w.Body.String())
}

type mockGiftSvc struct {
	admin, student string
	days           int
}

func (m *mockGiftSvc) GiveDays(_ context.Context, adminID, userID string, days int) (*api.GiftResponse, *models.ApiError) {
	m.admin, m.student, m.days = adminID, userID, days
	if userID == "nope" {
		return nil, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("invalid user id")}
	}
	if userID == "twice" {
		return nil, &models.ApiError{Code: http.StatusConflict, Error: errors.New("days were just given to this student")}
	}
	return &api.GiftResponse{ID: "g1", PlanName: "Pro", Days: 30, GivenBy: adminID}, nil
}
func (m *mockGiftSvc) ListGifts(_ context.Context, userID string) (*api.GiftListResponse, *models.ApiError) {
	if userID == "nope" {
		return nil, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("invalid user id")}
	}
	return &api.GiftListResponse{Items: []api.GiftResponse{{ID: "g1", PlanName: "Pro", Days: 30}}}, nil
}

// The month goes to the student named in the path, given by the admin of the token.
func TestGiftHandlers(t *testing.T) {
	const student = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
	svc := &mockGiftSvc{}
	w := do(http.MethodPost, "/admin/users/:id/gifts", "/admin/users/"+student+"/gifts", "", GiveDays(svc))
	assert.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, "u-1", svc.admin)
	assert.Equal(t, student, svc.student)
	assert.Contains(t, w.Body.String(), `"plan_name":"Pro"`)
	assert.Contains(t, w.Body.String(), `"days":30`)
	assert.Equal(t, 0, svc.days, "no body: the service picks the default")

	w = do(http.MethodPost, "/admin/users/:id/gifts", "/admin/users/"+student+"/gifts", `{"days":12}`, GiveDays(svc))
	assert.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, 12, svc.days)
	w = do(http.MethodPost, "/admin/users/:id/gifts", "/admin/users/"+student+"/gifts", `{"days":"x"}`, GiveDays(svc))
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = do(http.MethodPost, "/admin/users/:id/gifts", "/admin/users/nope/gifts", "", GiveDays(svc))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = do(http.MethodPost, "/admin/users/:id/gifts", "/admin/users/twice/gifts", "", GiveDays(svc))
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), `"error":"days were just given to this student"`)

	w = do(http.MethodGet, "/admin/users/:id/gifts", "/admin/users/"+student+"/gifts", "", ListGifts(svc))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"items":[{"id":"g1"`)
	w = do(http.MethodGet, "/admin/users/:id/gifts", "/admin/users/nope/gifts", "", ListGifts(svc))
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

type mockSaleSvc struct {
	services.SaleService
	created api.SaleRequest
	deleted string
	err     *models.ApiError
}

func (m *mockSaleSvc) ListSales(context.Context) (*api.SaleListResponse, *models.ApiError) {
	return &api.SaleListResponse{Items: []api.SaleResponse{{ID: "s1", Name: "Rentrée", Percent: 30, State: "running"}}}, m.err
}
func (m *mockSaleSvc) CreateSale(_ context.Context, r api.SaleRequest) (*api.SaleResponse, *models.ApiError) {
	m.created = r
	return &api.SaleResponse{ID: "s1", Name: r.Name, Percent: r.Percent}, m.err
}
func (m *mockSaleSvc) UpdateSale(_ context.Context, id string, r api.SaleRequest) (*api.SaleResponse, *models.ApiError) {
	return &api.SaleResponse{ID: id, Name: r.Name, Percent: r.Percent}, m.err
}
func (m *mockSaleSvc) DeleteSale(_ context.Context, id string) *models.ApiError {
	m.deleted = id
	return m.err
}

func TestSaleHandlers(t *testing.T) {
	m := &mockSaleSvc{}
	w := do(http.MethodGet, "/admin/sales", "/admin/sales", "", ListSales(m))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"state":"running"`)

	body := `{"name":"Rentrée","percent":30,"starts_on":"2027-02-01","ends_on":"2027-02-15"}`
	w = do(http.MethodPost, "/admin/sales", "/admin/sales", body, CreateSale(m))
	assert.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, 30, m.created.Percent)
	w = do(http.MethodPut, "/admin/sales/:id", "/admin/sales/s9", body, UpdateSale(m))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"id":"s9"`)
	w = do(http.MethodDelete, "/admin/sales/:id", "/admin/sales/s9", "", DeleteSale(m))
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, "s9", m.deleted)

	// What the binding refuses never reaches the service.
	for _, bad := range []string{
		`{"percent":30,"starts_on":"2027-02-01","ends_on":"2027-02-15"}`,
		`{"name":"x","percent":95,"starts_on":"2027-02-01","ends_on":"2027-02-15"}`,
		`{"name":"x","percent":30,"starts_on":"01/02/2027","ends_on":"2027-02-15"}`,
		`{"name":"x","percent":30,"starts_on":"2027-02-01","ends_on":"2027-02-15","plan_ids":["nope"]}`,
	} {
		assert.Equal(t, http.StatusBadRequest, do(http.MethodPost, "/admin/sales", "/admin/sales", bad, CreateSale(m)).Code, bad)
		assert.Equal(t, http.StatusBadRequest, do(http.MethodPut, "/admin/sales/:id", "/admin/sales/s9", bad, UpdateSale(m)).Code, bad)
	}

	m.err = &models.ApiError{Code: http.StatusNotFound, Error: assert.AnError}
	assert.Equal(t, http.StatusNotFound, do(http.MethodDelete, "/admin/sales/:id", "/admin/sales/s9", "", DeleteSale(m)).Code)
	assert.Equal(t, http.StatusNotFound, do(http.MethodGet, "/admin/sales", "/admin/sales", "", ListSales(m)).Code)
}
