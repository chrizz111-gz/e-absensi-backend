package controllers

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"e-absensi-backend/dto"
	"e-absensi-backend/services"
	"e-absensi-backend/utils"
)

// TeachingJournalController menangani seluruh endpoint HTTP EPIC 7 (Teaching Journal).
type TeachingJournalController struct {
	service *services.TeachingJournalService
}

// NewTeachingJournalController membuat instance TeachingJournalController.
func NewTeachingJournalController(service *services.TeachingJournalService) *TeachingJournalController {
	return &TeachingJournalController{service: service}
}

// FillJournal menangani POST /api/v1/schedules/:id/journal (F7.1).
func (ctrl *TeachingJournalController) FillJournal(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	scheduleID, ok := parseUserID(c)
	if !ok {
		return
	}

	var req dto.FillJournalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.service.FillJournal(c.Request.Context(), actorID, scheduleID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusCreated, utils.CodeCreated, "Jurnal mengajar berhasil disimpan", resp)
}

// UpdateJournal menangani PATCH /api/v1/journals/:id (F7.1).
func (ctrl *TeachingJournalController) UpdateJournal(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	id, ok := parseUserID(c)
	if !ok {
		return
	}

	var req dto.UpdateJournalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.service.UpdateJournal(c.Request.Context(), actorID, id, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Jurnal mengajar berhasil diperbarui", resp)
}

// CorrectJournal menangani PATCH /api/v1/journals/:id/correct (F7.4 - khusus Admin).
func (ctrl *TeachingJournalController) CorrectJournal(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	id, ok := parseUserID(c)
	if !ok {
		return
	}

	var req dto.CorrectJournalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.service.CorrectJournal(c.Request.Context(), actorID, id, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Jurnal mengajar berhasil dikoreksi oleh Admin", resp)
}

// AdminFillJournal menangani POST /api/v1/schedules/:id/journal/admin-fill (F7.4).
func (ctrl *TeachingJournalController) AdminFillJournal(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	scheduleID, ok := parseUserID(c)
	if !ok {
		return
	}

	var req dto.AdminFillJournalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.service.AdminFillJournal(c.Request.Context(), actorID, scheduleID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusCreated, utils.CodeCreated, "Jurnal mengajar berhasil diisi manual oleh Admin", resp)
}

// List menangani GET /api/v1/journals (F7.2 & F7.3).
func (ctrl *TeachingJournalController) List(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}

	page, limit, ok := parsePageAndLimit(c)
	if !ok {
		return
	}
	teacherID, ok := parseOptionalInt64Query(c, "teacher_id")
	if !ok {
		return
	}
	classID, ok := parseOptionalInt64Query(c, "class_id")
	if !ok {
		return
	}
	subjectID, ok := parseOptionalInt64Query(c, "subject_id")
	if !ok {
		return
	}

	var isFilledPtr *bool
	if rawFilled := strings.TrimSpace(c.Query("is_filled")); rawFilled != "" {
		val, err := parseBoolQuery(c, "is_filled", false)
		if err != nil {
			c.Error(err)
			return
		}
		isFilledPtr = &val
	}

	filter := dto.JournalListFilter{
		Page:      page,
		Limit:     limit,
		DateFrom:  strings.TrimSpace(c.Query("date_from")),
		DateTo:    strings.TrimSpace(c.Query("date_to")),
		TeacherID: teacherID,
		ClassID:   classID,
		SubjectID: subjectID,
		IsFilled:  isFilledPtr,
	}

	resp, err := ctrl.service.List(c.Request.Context(), actorID, filter)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar jurnal mengajar berhasil diambil", resp)
}

// DownloadPDF menangani GET /api/v1/journals/:id/download (F7.2).
func (ctrl *TeachingJournalController) DownloadPDF(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	id, ok := parseUserID(c)
	if !ok {
		return
	}

	pdfBytes, filename, err := ctrl.service.DownloadPDF(c.Request.Context(), actorID, id)
	if err != nil {
		c.Error(err)
		return
	}

	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "application/pdf", pdfBytes)
}

// ExportExcel menangani GET /api/v1/journals/export (F7.3).
func (ctrl *TeachingJournalController) ExportExcel(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}

	teacherID, ok := parseOptionalInt64Query(c, "teacher_id")
	if !ok {
		return
	}
	classID, ok := parseOptionalInt64Query(c, "class_id")
	if !ok {
		return
	}
	subjectID, ok := parseOptionalInt64Query(c, "subject_id")
	if !ok {
		return
	}

	var isFilledPtr *bool
	if rawFilled := strings.TrimSpace(c.Query("is_filled")); rawFilled != "" {
		val, err := parseBoolQuery(c, "is_filled", false)
		if err != nil {
			c.Error(err)
			return
		}
		isFilledPtr = &val
	}

	filter := dto.JournalListFilter{
		DateFrom:  strings.TrimSpace(c.Query("date_from")),
		DateTo:    strings.TrimSpace(c.Query("date_to")),
		TeacherID: teacherID,
		ClassID:   classID,
		SubjectID: subjectID,
		IsFilled:  isFilledPtr,
	}

	content, filename, err := ctrl.service.ExportExcel(c.Request.Context(), actorID, filter)
	if err != nil {
		c.Error(err)
		return
	}

	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", content)
}
