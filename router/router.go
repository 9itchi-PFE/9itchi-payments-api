package router

import (
	"9itchi-payments-api/handlers"
	"9itchi-payments-api/services"

	"github.com/gin-gonic/gin"
)

func InitializeRouter(services *services.Services) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())

	initializeMiddlewares(r)
	initializeRoutes(r, services)

	return r
}

func initializeRoutes(r *gin.Engine, services *services.Services) {
	// Health endpoints
	r.GET("/", handlers.GetHealth)
	r.GET("/health", handlers.GetHealth)

	// public endpoints
	{
		r.GET("/plans", handlers.ListPlans(services.Plan))
		r.GET("/webhooks/:provider", handlers.Webhook(services.Subscription))
		r.POST("/webhooks/:provider", handlers.Webhook(services.Subscription))
	}

	// user endpoints
	userGroup := r.Group("/")
	userGroup.Use(AuthMiddleware())
	{
		userGroup.POST("/promo-codes/validate", handlers.ValidatePromo(services.Promo))
		userGroup.POST("/subscriptions/checkout", handlers.Checkout(services.Subscription))
		userGroup.GET("/subscriptions/me", handlers.MySubscription(services.Subscription))
		userGroup.POST("/subscriptions/cancel", handlers.CancelSubscription(services.Subscription))
		userGroup.POST("/subscriptions/resume", handlers.ResumeSubscription(services.Subscription))
		userGroup.GET("/payments", handlers.ListPayments(services.Subscription))
		userGroup.POST("/payments/:id/verify", handlers.VerifyPayment(services.Subscription))
		userGroup.GET("/receipt-issuer", handlers.GetReceiptIssuer(services.Issuer))
		userGroup.GET("/student-discount/me", handlers.MyStudentDiscount(services.Student))
		userGroup.GET("/auto-promo", handlers.MyAutoPromo(services.AutoPromo))
		userGroup.GET("/offer-banner", handlers.MyOfferBanner(services.OfferBanner))
	}

	// admin endpoints
	adminGroup := r.Group("/")
	adminGroup.Use(AuthMiddleware(), RequireRole("admin"))
	{
		adminGroup.GET("/admin/plans", handlers.ListAllPlans(services.Plan))
		adminGroup.POST("/admin/plans", handlers.CreatePlan(services.Plan))
		adminGroup.PUT("/admin/plans/:id", handlers.UpdatePlan(services.Plan))
		adminGroup.DELETE("/admin/plans/:id", handlers.DeactivatePlan(services.Plan))
		adminGroup.GET("/admin/promo-codes", handlers.ListPromos(services.Promo))
		adminGroup.POST("/admin/promo-codes", handlers.CreatePromo(services.Promo))
		adminGroup.PUT("/admin/promo-codes/:id", handlers.UpdatePromo(services.Promo))
		adminGroup.DELETE("/admin/promo-codes/:id", handlers.DeletePromo(services.Promo))
		adminGroup.GET("/admin/sales", handlers.ListSales(services.Sale))
		adminGroup.POST("/admin/sales", handlers.CreateSale(services.Sale))
		adminGroup.PUT("/admin/sales/:id", handlers.UpdateSale(services.Sale))
		adminGroup.DELETE("/admin/sales/:id", handlers.DeleteSale(services.Sale))
		adminGroup.PUT("/admin/receipt-issuer", handlers.UpdateReceiptIssuer(services.Issuer))
		adminGroup.GET("/admin/student-discount", handlers.GetStudentDiscount(services.Student))
		adminGroup.PUT("/admin/student-discount", handlers.UpdateStudentDiscount(services.Student))
		adminGroup.GET("/admin/auto-promo", handlers.GetAutoPromo(services.AutoPromo))
		adminGroup.PUT("/admin/auto-promo", handlers.UpdateAutoPromo(services.AutoPromo))
		adminGroup.GET("/admin/offer-banner", handlers.GetOfferBanner(services.OfferBanner))
		adminGroup.PUT("/admin/offer-banner", handlers.UpdateOfferBanner(services.OfferBanner))
		adminGroup.GET("/admin/payments/failures", handlers.ListPaymentFailures(services.Subscription))
		adminGroup.GET("/admin/subscriptions/active", handlers.ListActiveSubscriptions(services.Subscription))
		adminGroup.GET("/admin/users/:id/subscription", handlers.UserSubscription(services.Subscription))
		adminGroup.GET("/admin/users/:id/payments", handlers.UserPayments(services.Subscription))
		adminGroup.GET("/admin/users/:id/gifts", handlers.ListGifts(services.Gift))
		adminGroup.POST("/admin/users/:id/gifts", handlers.GiveDays(services.Gift))
		adminGroup.GET("/admin/free-grants", handlers.ListFreeGrants(services.FreeGrant))
		adminGroup.POST("/admin/free-grants", handlers.GiveFreeGrants(services.FreeGrant))
		adminGroup.PUT("/admin/free-grants/:email", handlers.UpdateFreeGrant(services.FreeGrant))
		adminGroup.DELETE("/admin/free-grants/:email", handlers.DeleteFreeGrant(services.FreeGrant))
	}

	// internal endpoints
	internalGroup := r.Group("/")
	internalGroup.Use(InternalAPIKeyMiddleware())
	{
		internalGroup.DELETE("/internal/users/:id", handlers.EraseUser(services.Erase))
		internalGroup.GET("/internal/quotas/:userId", handlers.GetQuotas(services.Plan))
		internalGroup.POST("/internal/subscriptions/renewal-reminders", handlers.SendRenewalReminders(services.Subscription))
		internalGroup.POST("/internal/payments/expire-pending", handlers.ExpirePendingPayments(services.Subscription))
	}

	// Fallback
	r.NoRoute(handlers.NoRoute)
}
