package controllers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"e-absensi-backend/dto"
	"e-absensi-backend/middlewares"
	"e-absensi-backend/models"
	"e-absensi-backend/services"
	"e-absensi-backend/utils"
)

// ReportingController menangani endpoint Epic 11 (Reporting & Async Export).
type ReportingController struct {
	svc *services.ReportingService
}

func NewReportingController(svc *services.ReportingService) *ReportingController {
	return &ReportingController{svc: svc}
}

// GetSummary menangani GET /api/v1/reports/summary (F11.1).
func (h *ReportingController) GetSummary(c *gin.Context) {
	roles, _ := middlewares.CurrentRoles(c)
	canViewAll := hasAnyRoleSlice(roles, models.RoleAdmin, models.RoleWakaKurikulum)

	var req dto.ReportFilterRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	result, err := h.svc.GetSummary(c.Request.Context(), roles, canViewAll, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Ringkasan laporan berhasil diambil", result)
}

// ExportSummary menangani POST /api/v1/reports/export (F11.2).
func (h *ReportingController) ExportSummary(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	roles, _ := middlewares.CurrentRoles(c)
	canViewAll := hasAnyRoleSlice(roles, models.RoleAdmin, models.RoleWakaKurikulum)
	isKesiswaanOnly := !canViewAll && hasAnyRoleSlice(roles, models.RoleWakaKesiswaan)

	var req dto.ReportFilterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	h.handleExportExecution(c, actorID, canViewAll, isKesiswaanOnly, req)
}

// ListExports menangani GET /api/v1/reports/export (F11.2).
func (h *ReportingController) ListExports(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	page, limit, ok := parsePageAndLimit(c)
	if !ok {
		return
	}
	result, err := h.svc.ListExportJobs(c.Request.Context(), actorID, c.Query("status"), page, limit)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Riwayat export berhasil diambil", result)
}

// GetExport menangani GET /api/v1/reports/export/:job_id (F11.2).
func (h *ReportingController) GetExport(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	jobID, err := strconv.ParseInt(strings.TrimSpace(c.Param("job_id")), 10, 64)
	if err != nil || jobID <= 0 {
		c.Error(utils.ErrExportNotFound)
		return
	}
	result, err := h.svc.GetExportJob(c.Request.Context(), actorID, jobID)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Detail export job berhasil diambil", result)
}

// DownloadExport menangani GET /api/v1/reports/export/:job_id/download (F11.2).
func (h *ReportingController) DownloadExport(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	jobID, err := strconv.ParseInt(strings.TrimSpace(c.Param("job_id")), 10, 64)
	if err != nil || jobID <= 0 {
		c.Error(utils.ErrExportNotFound)
		return
	}
	clientPlatform := strings.TrimSpace(c.GetHeader("X-Client-Platform"))
	if clientPlatform == "" {
		clientPlatform = strings.TrimSpace(c.Query("client_platform"))
	}

	pending, content, filename, err := h.svc.DownloadExportJob(c.Request.Context(), actorID, jobID, clientPlatform)
	if err != nil {
		c.Error(err)
		return
	}
	if pending {
		utils.SuccessResponse(c, http.StatusAccepted, utils.CodeSuccess, "File export sedang diproses, silakan coba beberapa saat lagi", gin.H{"status": "processing"})
		return
	}
	c.Header("Content-Disposition", "attachment; filename=\""+filename+"\"")
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", content)
}

// GetMySummary menangani GET /api/v1/reports/my-summary (F11.3).
func (h *ReportingController) GetMySummary(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	var req dto.ReportFilterRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	result, err := h.svc.GetMySummary(c.Request.Context(), actorID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Rekap mengajar Anda berhasil diambil", result)
}

// ExportMySummary menangani POST /api/v1/reports/my-summary/export (F11.3).
func (h *ReportingController) ExportMySummary(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	var req dto.ReportFilterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	req.Scope = models.ExportScopeGuruSelf
	h.handleExportExecution(c, actorID, false, false, req)
}

// GetClassSummary menangani GET /api/v1/reports/class-summary (F11.4).
func (h *ReportingController) GetClassSummary(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	var req dto.ReportFilterRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	result, err := h.svc.GetClassSummary(c.Request.Context(), actorID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Rekap kelas Anda berhasil diambil", result)
}

// ExportClassSummary menangani POST /api/v1/reports/class-summary/export (F11.4).
func (h *ReportingController) ExportClassSummary(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	var req dto.ReportFilterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	req.Scope = models.ExportScopeWaliKelasSelf
	h.handleExportExecution(c, actorID, false, false, req)
}

func (h *ReportingController) handleExportExecution(c *gin.Context, actorID int64, canViewAll, isKesiswaanOnly bool, req dto.ReportFilterRequest) {
	res, err := h.svc.RequestExport(c.Request.Context(), actorID, canViewAll, isKesiswaanOnly, req)
	if err != nil {
		c.Error(err)
		return
	}
	if res.IsEmpty {
		utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Tidak ada data pada rentang ini untuk diekspor", gin.H{
			"exported_count": 0,
		})
		return
	}
	if res.IsAsync {
		utils.SuccessResponse(c, http.StatusAccepted, utils.CodeSuccess, "Permintaan export sedang diproses di latar belakang", res.Job)
		return
	}
	c.Header("Content-Disposition", "attachment; filename=\""+res.Filename+"\"")
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", res.FileContent)
}

func hasAnyRoleSlice(roles []string, targets ...string) bool {
	for _, r := range roles {
		for _, t := range targets {
			if r == t {
				return true
			}
		}
	}
	return false
}
