package handlers

import (
	"net/http"

	"9itchi-payments-api/models"
	"9itchi-payments-api/models/api"
	"9itchi-payments-api/services"

	"github.com/gin-gonic/gin"
)

// GetAutoPromo: GET /admin/auto-promo (admin) the switch and the code.
func GetAutoPromo(svc services.AutoPromoService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.GetAutoPromo(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// UpdateAutoPromo: PUT /admin/auto-promo (admin) replace the switch and the code.
func UpdateAutoPromo(svc services.AutoPromoService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.UpdateAutoPromoRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
			return
		}
		result, apiErr := svc.UpdateAutoPromo(c.Request.Context(), c.GetString("user_id"), req)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// MyAutoPromo: GET /auto-promo (user) the code the subscribe form applies by itself ("" when off).
func MyAutoPromo(svc services.AutoPromoService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.MyAutoPromo(c.Request.Context())
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}
