package controllers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"e-absensi-backend/dto"
	"e-absensi-backend/utils"
)

// ListHolidays menangani GET /api/v1/school-holidays.
func (h *ScheduleController) ListHolidays(c *gin.Context) {
	page, limit, ok := parsePageAndLimit(c)
	if !ok {
		return
	}
	year, err := parsePositiveQueryInt(c, "year", 0)
	if err != nil {
		c.Error(err)
		return
	}
	month, err := parsePositiveQueryInt(c, "month", 0)
	if err != nil {
		c.Error(err)
		return
	}
	isActive, ok := parseOptionalBoolQuery(c, "is_active")
	if !ok {
		return
	}
	var yearPtr, monthPtr *int
	if year > 0 {
		yearPtr = &year
	}
	if month > 0 {
		monthPtr = &month
	}
	result, err := h.schedules.ListHolidays(c.Request.Context(), dto.SchoolHolidayListFilter{
		Page:     page,
		Limit:    limit,
		Year:     yearPtr,
		Month:    monthPtr,
		Source:   strings.TrimSpace(c.Query("source")),
		IsActive: isActive,
		Q:        strings.TrimSpace(c.Query("q")),
		DateFrom: strings.TrimSpace(c.Query("date_from")),
		DateTo:   strings.TrimSpace(c.Query("date_to")),
	})
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar hari libur berhasil diambil", result)
}

// CreateHoliday menangani POST /api/v1/school-holidays.
func (h *ScheduleController) CreateHoliday(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	var req dto.CreateSchoolHolidayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	result, err := h.schedules.CreateHoliday(c.Request.Context(), actorID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusCreated, utils.CodeCreated, "Hari libur berhasil ditambahkan", result)
}

// UpdateHoliday menangani PATCH /api/v1/school-holidays/{id}.
func (h *ScheduleController) UpdateHoliday(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	id, ok := parseUserID(c)
	if !ok {
		return
	}
	var req dto.UpdateSchoolHolidayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	result, err := h.schedules.UpdateHoliday(c.Request.Context(), actorID, id, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Hari libur berhasil diperbarui", result)
}

// DeleteHoliday menangani DELETE /api/v1/school-holidays/{id}.
func (h *ScheduleController) DeleteHoliday(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	id, ok := parseUserID(c)
	if !ok {
		return
	}
	if err := h.schedules.DeleteHoliday(c.Request.Context(), actorID, id); err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Hari libur berhasil dihapus", nil)
}

// SyncNationalHolidays menangani POST /api/v1/school-holidays/sync-national.
func (h *ScheduleController) SyncNationalHolidays(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	var req dto.SyncNationalHolidaysRequest
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
			return
		}
	}
	result, err := h.schedules.SyncNationalHolidays(c.Request.Context(), actorID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Sinkronisasi hari libur nasional selesai", result)
}
