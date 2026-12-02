package controllers

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"e-absensi-backend/dto"
	"e-absensi-backend/middlewares"
	"e-absensi-backend/services"
	"e-absensi-backend/utils"
)

// ActivityAttendanceController menangani seluruh endpoint HTTP EPIC 8 (School Activity Attendance).
type ActivityAttendanceController struct {
	service *services.ActivityAttendanceService
}

// NewActivityAttendanceController membuat instance ActivityAttendanceController.
func NewActivityAttendanceController(service *services.ActivityAttendanceService) *ActivityAttendanceController {
	return &ActivityAttendanceController{service: service}
}

// GetParticipants menangani GET /api/v1/schedules/:id/activity-participants (F8.1).
func (ctrl *ActivityAttendanceController) GetParticipants(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)

	scheduleID, ok := parseUserID(c)
	if !ok {
		return
	}

	resp, err := ctrl.service.GetParticipants(c.Request.Context(), actorID, actorRoles, scheduleID)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar peserta kegiatan berhasil diambil", resp)
}

// SubmitActivityAttendance menangani POST /api/v1/schedules/:id/activity-attendance (F8.2).
func (ctrl *ActivityAttendanceController) SubmitActivityAttendance(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)

	scheduleID, ok := parseUserID(c)
	if !ok {
		return
	}

	var req dto.SubmitActivityAttendanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.service.SubmitActivityAttendance(c.Request.Context(), actorID, actorRoles, scheduleID, req)
	if err != nil {
		c.Error(err)
		return
	}

	statusCode := http.StatusCreated
	code := utils.CodeCreated
	msg := "Absensi kegiatan berhasil disimpan"
	if resp.IsUpdate {
		statusCode = http.StatusOK
		code = utils.CodeSuccess
		msg = "Absensi kegiatan berhasil diperbarui"
	}
	utils.SuccessResponse(c, statusCode, code, msg, resp)
}

// List menangani GET /api/v1/activity-attendance (F8.4).
func (ctrl *ActivityAttendanceController) List(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)

	page, limit, ok := parsePageAndLimit(c)
	if !ok {
		return
	}
	classID, ok := parseOptionalInt64Query(c, "class_id")
	if !ok {
		return
	}

	filter := dto.ActivityAttendanceListFilter{
		Page:         page,
		Limit:        limit,
		DateFrom:     strings.TrimSpace(c.Query("date_from")),
		DateTo:       strings.TrimSpace(c.Query("date_to")),
		ClassID:      classID,
		ActivityName: strings.TrimSpace(c.Query("activity_name")),
		Status:       strings.TrimSpace(c.Query("status")),
	}

	resp, err := ctrl.service.List(c.Request.Context(), actorID, actorRoles, filter)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar absensi kegiatan berhasil diambil", resp)
}

// Correct menangani PATCH /api/v1/activity-attendance/:id/correct (F8.4).
func (ctrl *ActivityAttendanceController) Correct(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)

	id, ok := parseUserID(c)
	if !ok {
		return
	}

	var req dto.CorrectActivityAttendanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.service.Correct(c.Request.Context(), actorID, actorRoles, id, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Absensi kegiatan berhasil dikoreksi", resp)
}

// ExportExcel menangani GET /api/v1/activity-attendance/export (F8.5).
func (ctrl *ActivityAttendanceController) ExportExcel(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)

	classID, ok := parseOptionalInt64Query(c, "class_id")
	if !ok {
		return
	}

	filter := dto.ActivityAttendanceListFilter{
		DateFrom:     strings.TrimSpace(c.Query("date_from")),
		DateTo:       strings.TrimSpace(c.Query("date_to")),
		ClassID:      classID,
		ActivityName: strings.TrimSpace(c.Query("activity_name")),
		Status:       strings.TrimSpace(c.Query("status")),
	}

	content, filename, count, err := ctrl.service.ExportExcel(c.Request.Context(), actorID, actorRoles, filter)
	if err != nil {
		c.Error(err)
		return
	}

	if count == 0 || len(content) == 0 {
		utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Tidak ada data absensi kegiatan yang sesuai dengan filter untuk diekspor", gin.H{
			"exported_count": 0,
		})
		return
	}

	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", content)
}
