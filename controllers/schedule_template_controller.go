package controllers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"e-absensi-backend/dto"
	"e-absensi-backend/utils"
)

// PreviewTemplateImport menangani POST /api/v1/schedule-templates/import/preview.
func (h *ScheduleController) PreviewTemplateImport(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	fileBytes, err := readUploadedXLSX(c)
	if err != nil {
		c.Error(err)
		return
	}
	result, err := h.schedules.PreviewTemplateImport(c.Request.Context(), actorID, fileBytes)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Validasi preview pola jadwal selesai", result)
}

// ConfirmTemplateImport menangani POST /api/v1/schedule-templates/import/confirm.
func (h *ScheduleController) ConfirmTemplateImport(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	var req dto.ScheduleTemplateImportConfirmRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.ErrImportNotValidated)
		return
	}
	result, err := h.schedules.ConfirmTemplateImport(c.Request.Context(), actorID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusCreated, utils.CodeCreated, "Pola jadwal berhasil diimport", result)
}

// ListTemplates menangani GET /api/v1/schedule-templates.
func (h *ScheduleController) ListTemplates(c *gin.Context) {
	page, limit, ok := parsePageAndLimit(c)
	if !ok {
		return
	}
	academicYearID, ok := parseOptionalInt64Query(c, "academic_year_id")
	if !ok {
		return
	}
	classID, ok := parseOptionalInt64Query(c, "class_id")
	if !ok {
		return
	}
	teacherID, ok := parseOptionalInt64Query(c, "teacher_id")
	if !ok {
		return
	}
	semester, ok := parseOptionalInt16Query(c, "semester")
	if !ok {
		return
	}
	dayOfWeek, ok := parseOptionalInt16Query(c, "day_of_week")
	if !ok {
		return
	}
	isActive, ok := parseOptionalBoolQuery(c, "is_active")
	if !ok {
		return
	}
	result, err := h.schedules.ListTemplates(c.Request.Context(), dto.ScheduleTemplateListFilter{
		Page:           page,
		Limit:          limit,
		AcademicYearID: academicYearID,
		Semester:       semester,
		ClassID:        classID,
		TeacherID:      teacherID,
		DayOfWeek:      dayOfWeek,
		IsActive:       isActive,
		Q:              strings.TrimSpace(c.Query("q")),
	})
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar pola jadwal berhasil diambil", result)
}

// GetTemplate menangani GET /api/v1/schedule-templates/{id}.
func (h *ScheduleController) GetTemplate(c *gin.Context) {
	id, ok := parseUserID(c)
	if !ok {
		return
	}
	result, err := h.schedules.GetTemplate(c.Request.Context(), id)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Detail pola jadwal berhasil diambil", result)
}

// CreateTemplate menangani POST /api/v1/schedule-templates.
func (h *ScheduleController) CreateTemplate(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	var req dto.CreateScheduleTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	result, err := h.schedules.CreateTemplate(c.Request.Context(), actorID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusCreated, utils.CodeCreated, "Pola jadwal berhasil dibuat", result)
}

// UpdateTemplate menangani PATCH /api/v1/schedule-templates/{id}.
func (h *ScheduleController) UpdateTemplate(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	id, ok := parseUserID(c)
	if !ok {
		return
	}
	var req dto.UpdateScheduleTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	result, err := h.schedules.UpdateTemplate(c.Request.Context(), actorID, id, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Pola jadwal berhasil diperbarui", result)
}

// DeleteTemplate menangani DELETE /api/v1/schedule-templates/{id}.
func (h *ScheduleController) DeleteTemplate(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	id, ok := parseUserID(c)
	if !ok {
		return
	}
	if err := h.schedules.DeleteTemplate(c.Request.Context(), actorID, id); err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Pola jadwal berhasil dihapus", nil)
}

func parseOptionalInt16Query(c *gin.Context, key string) (*int16, bool) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return nil, true
	}
	value, err := strconv.ParseInt(raw, 10, 16)
	if err != nil {
		c.Error(utils.NewValidationError([]utils.FieldError{{
			Field:   key,
			Code:    utils.FieldInvalidStatus,
			Message: key + " tidak valid",
		}}))
		return nil, false
	}
	result := int16(value)
	return &result, true
}

func parseOptionalBoolQuery(c *gin.Context, key string) (*bool, bool) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return nil, true
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		c.Error(utils.NewValidationError([]utils.FieldError{{
			Field:   key,
			Code:    utils.FieldInvalidStatus,
			Message: key + " harus true atau false",
		}}))
		return nil, false
	}
	return &value, true
}
