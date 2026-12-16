package controllers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"e-absensi-backend/middlewares"
	"e-absensi-backend/services"
	"e-absensi-backend/utils"
)

// DashboardController menangani endpoint Epic 14 (Dashboard Summary).
type DashboardController struct {
	svc *services.DashboardService
}

func NewDashboardController(svc *services.DashboardService) *DashboardController {
	return &DashboardController{svc: svc}
}

// GetSummary menangani GET /api/v1/dashboard/summary.
func (h *DashboardController) GetSummary(c *gin.Context) {
	roles, _ := middlewares.CurrentRoles(c)
	result, err := h.svc.GetSummary(c.Request.Context(), roles)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Ringkasan dashboard berhasil diambil", result)
}
