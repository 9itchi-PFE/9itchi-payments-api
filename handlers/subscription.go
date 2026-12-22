package handlers

import (
	"errors"
	"io"
	"net/http"

	"9itchi-payments-api/core"
	"9itchi-payments-api/models"
	"9itchi-payments-api/models/api"
	"9itchi-payments-api/services"

	"github.com/gin-gonic/gin"
)

// Checkout: POST /subscriptions/checkout (user) start payment for a plan (+ promo).
func Checkout(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.CheckoutRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		req.Email, req.EmailVerified = c.GetString("email"), c.GetBool("email_verified")
		result, apiErr := svc.Checkout(c.Request.Context(), c.GetString("user_id"), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// MySubscription: GET /subscriptions/me (user) current subscription.
func MySubscription(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.MySubscription(c.Request.Context(), c.GetString("user_id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// CancelSubscription: POST /subscriptions/cancel (user) stop the renewal; access lasts until the period ends.
func CancelSubscription(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.CancelSubscription(c.Request.Context(), c.GetString("user_id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// maxWebhookBody caps the raw webhook body read into memory.
const maxWebhookBody = 1 << 20

// Webhook: GET|POST /webhooks/:provider (public) payment provider callback (signature verified): Flouci v1 is a GET
// with the payment in the query, v2 a POST with a JSON body.
func Webhook(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxWebhookBody))
		if err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("invalid webhook")})
			return
		}
		signature := c.GetHeader("X-Flouci-Signature")
		if signature == "" {
			signature = c.GetHeader("Flouci-Signature")
		}
		result, apiErr := svc.Webhook(c.Request.Context(), c.Param("provider"), core.WebhookRequest{
			Method: c.Request.Method, RawQuery: c.Request.URL.RawQuery, Body: body, Signature: signature})
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// ListPayments: GET /payments (user) completed payments of the user, newest first (receipts).
func ListPayments(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.ListPayments(c.Request.Context(), c.GetString("user_id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// VerifyPayment: POST /payments/:id/verify (user) where a payment stands, re-checked with the gateway.
func VerifyPayment(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.VerifyPayment(c.Request.Context(), c.GetString("user_id"), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// ResumeSubscription: POST /subscriptions/resume (user) renew again a stopped subscription that has not ended.
func ResumeSubscription(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.ResumeSubscription(c.Request.Context(), c.GetString("user_id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// SendRenewalReminders: POST /internal/subscriptions/renewal-reminders (internal) raise the renewal reminders that are due.
func SendRenewalReminders(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.SendRenewalReminders(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// ExpirePendingPayments: POST /internal/payments/expire-pending (internal) settle the payments left pending for over an hour.
func ExpirePendingPayments(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.ExpirePendingPayments(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// UserSubscription: GET /admin/users/:id/subscription (admin) the plan and subscription of one student.
func UserSubscription(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.MySubscription(c.Request.Context(), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// ListPaymentFailures: GET /admin/payments/failures (admin) the failed payments of a period, newest first. Query from, to
// (YYYY-MM-DD), kind (failed | abandoned | all), limit.
func ListPaymentFailures(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.ListFailures(c.Request.Context(), api.PaymentFailuresQuery{
			From: c.Query("from"), To: c.Query("to"), Kind: c.Query("kind"), Limit: c.Query("limit")})
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// ListActiveSubscriptions: GET /admin/subscriptions/active (admin) the students whose subscription is running now.
func ListActiveSubscriptions(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.ListActive(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// UserPayments: GET /admin/users/:id/payments (admin) the completed payments of one student.
func UserPayments(svc services.SubscriptionService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.ListPayments(c.Request.Context(), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}
