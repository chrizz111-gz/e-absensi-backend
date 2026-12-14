package controllers

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"e-absensi-backend/dto"
	"e-absensi-backend/services"
	"e-absensi-backend/utils"
)

// AcademicYearMigrationController menangani endpoint Epic 10 (Migrasi Tahun Ajaran).
type AcademicYearMigrationController struct {
	svc *services.AcademicYearMigrationService
}

func NewAcademicYearMigrationController(svc *services.AcademicYearMigrationService) *AcademicYearMigrationController {
	return &AcademicYearMigrationController{svc: svc}
}

// Preview menangani GET /api/v1/academic-year-migration/preview (F10.1).
func (h *AcademicYearMigrationController) Preview(c *gin.Context) {
	result, err := h.svc.Preview(c.Request.Context())
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Preview migrasi tahun ajaran berhasil diambil", result)
}

// Run menangani POST /api/v1/academic-year-migration/run (F10.1).
func (h *AcademicYearMigrationController) Run(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	var req dto.MigrationRunRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	result, err := h.svc.Run(c.Request.Context(), actorID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusCreated, utils.CodeCreated, "Migrasi tahun ajaran berhasil dijalankan", result)
}

// ListHistory menangani GET /api/v1/academic-year-migration/history (F10.4).
func (h *AcademicYearMigrationController) ListHistory(c *gin.Context) {
	page, limit, ok := parsePageAndLimit(c)
	if !ok {
		return
	}
	result, err := h.svc.ListHistory(c.Request.Context(), page, limit)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Riwayat migrasi tahun ajaran berhasil diambil", result)
}

// GetHistory menangani GET /api/v1/academic-year-migration/history/:id (F10.4).
func (h *AcademicYearMigrationController) GetHistory(c *gin.Context) {
	id, ok := parseUserID(c)
	if !ok {
		return
	}
	result, err := h.svc.GetHistory(c.Request.Context(), id)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Detail riwayat migrasi tahun ajaran berhasil diambil", result)
}
