package handlers

import (
	"net/http"

	"9itchi-payments-api/models"
	"9itchi-payments-api/models/api"
	"9itchi-payments-api/services"

	"github.com/gin-gonic/gin"
)

// GiveDays: POST /admin/users/:id/gifts (admin) gives the student {"days": N} days (no body: 30); the admin comes
// from the token.
func GiveDays(svc services.GiftService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req api.GiveGiftRequest
		if c.Request.ContentLength != 0 {
			if err := c.ShouldBindJSON(&req); err != nil {
				models.FormatError(c, &models.ApiError{Code: http.StatusBadRequest, Error: err})
				return
			}
		}
		result, apiErr := svc.GiveDays(c.Request.Context(), c.GetString("user_id"), c.Param("id"), req.Days)
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusCreated, result)
	}
}

// ListGifts: GET /admin/users/:id/gifts (admin) what the team gave one student.
func ListGifts(svc services.GiftService) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, apiErr := svc.ListGifts(c.Request.Context(), c.Param("id"))
		if apiErr != nil {
			models.FormatError(c, apiErr)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}
