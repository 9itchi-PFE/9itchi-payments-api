package handlers

import (
	"net/http"

	"9itchi-payments-api/models"
	"9itchi-payments-api/models/api"
	"9itchi-payments-api/services"

	"github.com/gin-gonic/gin"
)

// MyOfferBanner: GET /offer-banner (user) the ending offer to count down, null when none.
func MyOfferBanner(svc services.OfferBannerService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.MyOfferBanner(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// GetOfferBanner: GET /admin/offer-banner (admin) the switch.
func GetOfferBanner(svc services.OfferBannerService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.GetOfferBanner(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// UpdateOfferBanner: PUT /admin/offer-banner (admin) switch the banner on or off.
func UpdateOfferBanner(svc services.OfferBannerService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.UpdateOfferBannerRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		result, apiErr := svc.UpdateOfferBanner(c.Request.Context(), c.GetString("user_id"), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}
