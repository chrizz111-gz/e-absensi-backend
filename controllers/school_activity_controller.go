package controllers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"e-absensi-backend/dto"
	"e-absensi-backend/utils"
)

// ListSchoolActivities menangani GET /api/v1/school-activities.
func (h *ScheduleController) ListSchoolActivities(c *gin.Context) {
	page, limit, ok := parsePageAndLimit(c)
	if !ok {
		return
	}
	classID, ok := parseOptionalInt64Query(c, "class_id")
	if !ok {
		return
	}
	result, err := h.schedules.ListSchoolActivities(c.Request.Context(), dto.SchoolActivityListFilter{
		Page:     page,
		Limit:    limit,
		DateFrom: strings.TrimSpace(c.Query("date_from")),
		DateTo:   strings.TrimSpace(c.Query("date_to")),
		ClassID:  classID,
		Q:        strings.TrimSpace(c.Query("q")),
	})
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar kegiatan sekolah berhasil diambil", result)
}

// GetSchoolActivity menangani GET /api/v1/school-activities/{id}.
func (h *ScheduleController) GetSchoolActivity(c *gin.Context) {
	id, ok := parseUserID(c)
	if !ok {
		return
	}
	result, err := h.schedules.GetSchoolActivity(c.Request.Context(), id)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Detail kegiatan sekolah berhasil diambil", result)
}

// CreateSchoolActivity menangani POST /api/v1/school-activities.
func (h *ScheduleController) CreateSchoolActivity(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	var req dto.CreateSchoolActivityRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	result, err := h.schedules.CreateSchoolActivity(c.Request.Context(), actorID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusCreated, utils.CodeCreated, "Kegiatan sekolah berhasil dibuat", result)
}

// DeleteSchoolActivity menangani DELETE /api/v1/school-activities/{id}.
func (h *ScheduleController) DeleteSchoolActivity(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	id, ok := parseUserID(c)
	if !ok {
		return
	}
	result, err := h.schedules.DeleteSchoolActivity(c.Request.Context(), actorID, id)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Kegiatan sekolah berhasil dibatalkan", result)
}

// CreateSchoolActivityFromSchedules menangani POST /api/v1/school-activities/from-schedules.
func (h *ScheduleController) CreateSchoolActivityFromSchedules(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	var req dto.CreateSchoolActivityFromSchedulesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	result, err := h.schedules.CreateSchoolActivityFromSchedules(c.Request.Context(), actorID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusCreated, utils.CodeCreated, "Jadwal berhasil dikonversi menjadi kegiatan sekolah", result)
}

// UpdateSchoolActivity menangani PATCH /api/v1/school-activities/{id}.
func (h *ScheduleController) UpdateSchoolActivity(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	id, ok := parseUserID(c)
	if !ok {
		return
	}
	var req dto.UpdateSchoolActivityRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}
	result, err := h.schedules.UpdateSchoolActivity(c.Request.Context(), actorID, id, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Kegiatan sekolah berhasil diperbarui", result)
}
