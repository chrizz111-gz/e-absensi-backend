package controllers

import (
	"fmt"
	"net/http"
	"strconv"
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

// ListMySchoolActivities menangani GET /api/v1/classes/my/school-activities (F8.1).
func (ctrl *ActivityAttendanceController) ListMySchoolActivities(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)

	filter := dto.MySchoolActivitiesFilter{
		Scope:     strings.TrimSpace(c.Query("scope")),
		StartDate: strings.TrimSpace(c.Query("start_date")),
		EndDate:   strings.TrimSpace(c.Query("end_date")),
	}

	resp, err := ctrl.service.ListMySchoolActivities(c.Request.Context(), actorID, actorRoles, filter)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar kegiatan sekolah kelas berhasil dimuat", resp)
}

// GetParticipants menangani GET /api/v1/school-activities/:id/classes/:class_id/participants (F8.1).
func (ctrl *ActivityAttendanceController) GetParticipants(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)

	activityID, ok := parseActivityPathID(c, "id", "id kegiatan")
	if !ok {
		return
	}
	classID, ok := parseActivityPathID(c, "class_id", "class_id")
	if !ok {
		return
	}

	resp, err := ctrl.service.GetParticipants(c.Request.Context(), actorID, actorRoles, activityID, classID)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar peserta kegiatan sekolah berhasil dimuat", resp)
}

// SubmitActivityAttendance menangani
// POST /api/v1/school-activities/:id/classes/:class_id/attendances (F8.2).
func (ctrl *ActivityAttendanceController) SubmitActivityAttendance(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)

	activityID, ok := parseActivityPathID(c, "id", "id kegiatan")
	if !ok {
		return
	}
	classID, ok := parseActivityPathID(c, "class_id", "class_id")
	if !ok {
		return
	}

	var req dto.SubmitActivityAttendanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.service.SubmitActivityAttendance(c.Request.Context(), actorID, actorRoles, activityID, classID, req)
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

// List menangani GET /api/v1/activity-attendances (F8.4).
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
	activityID, ok := parseOptionalInt64Query(c, "activity_id")
	if !ok {
		return
	}

	resp, err := ctrl.service.List(c.Request.Context(), actorID, actorRoles, activityListFilterFromQuery(c, page, limit, classID, activityID))
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar absensi kegiatan berhasil diambil", resp)
}

// CorrectCreate menangani POST /api/v1/activity-attendances/correct (F8.4).
func (ctrl *ActivityAttendanceController) CorrectCreate(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)

	var req dto.CreateCorrectedActivityAttendanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.service.CorrectCreate(c.Request.Context(), actorID, actorRoles, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusCreated, utils.CodeCreated, "Absensi kegiatan berhasil diinput", resp)
}

// Correct menangani PATCH /api/v1/activity-attendances/:id/correct (F8.4).
func (ctrl *ActivityAttendanceController) Correct(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)

	id, ok := parseActivityPathID(c, "id", "id absensi kegiatan")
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

// ExportExcel menangani GET /api/v1/activity-attendances/export (F8.5).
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
	activityID, ok := parseOptionalInt64Query(c, "activity_id")
	if !ok {
		return
	}

	filter := activityListFilterFromQuery(c, 1, 20, classID, activityID)
	content, filename, count, err := ctrl.service.ExportExcel(c.Request.Context(), actorID, actorRoles, filter)
	if err != nil {
		c.Error(err)
		return
	}
	if count == 0 || len(content) == 0 {
		c.Error(utils.ErrNoDataToExport)
		return
	}

	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", content)
}

func parseActivityPathID(c *gin.Context, key, label string) (int64, bool) {
	raw := strings.TrimSpace(c.Param(key))
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 1 {
		c.Error(utils.NewValidationError([]utils.FieldError{{
			Field:   key,
			Code:    utils.FieldInvalidID,
			Message: label + " tidak valid",
		}}))
		return 0, false
	}
	return value, true
}

func activityListFilterFromQuery(c *gin.Context, page, limit int, classID, activityID *int64) dto.ActivityAttendanceListFilter {
	startDate := strings.TrimSpace(c.Query("start_date"))
	if startDate == "" {
		startDate = strings.TrimSpace(c.Query("date_from"))
	}
	endDate := strings.TrimSpace(c.Query("end_date"))
	if endDate == "" {
		endDate = strings.TrimSpace(c.Query("date_to"))
	}
	return dto.ActivityAttendanceListFilter{
		Page:         page,
		Limit:        limit,
		DateFrom:     startDate,
		DateTo:       endDate,
		ClassID:      classID,
		ActivityID:   activityID,
		ActivityName: strings.TrimSpace(c.Query("activity_name")),
		Status:       strings.TrimSpace(c.Query("status")),
		Source:       strings.TrimSpace(c.Query("source")),
	}
}
