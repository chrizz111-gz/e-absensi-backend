package controllers

import (
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"e-absensi-backend/dto"
	"e-absensi-backend/middlewares"
	"e-absensi-backend/services"
	"e-absensi-backend/utils"
)

// ScheduleController menangani endpoint Manajemen Jadwal (Epic 4).
type ScheduleController struct {
	schedules *services.ScheduleService
}

// NewScheduleController membuat ScheduleController baru.
func NewScheduleController(schedules *services.ScheduleService) *ScheduleController {
	return &ScheduleController{schedules: schedules}
}

// DownloadTemplate menangani GET /api/v1/schedule-templates/template.
func (h *ScheduleController) DownloadTemplate(c *gin.Context) {
	data, err := h.schedules.GenerateTemplate(c.Request.Context())
	if err != nil {
		c.Error(utils.ErrInternal)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="template_pola_jadwal.xlsx"`)
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
}

// List menangani GET /api/v1/schedules.
func (h *ScheduleController) List(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	roles, _ := middlewares.CurrentRoles(c)

	page, limit, ok := parsePageAndLimit(c)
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
	subjectID, ok := parseOptionalInt64Query(c, "subject_id")
	if !ok {
		return
	}

	result, err := h.schedules.List(c.Request.Context(), actorID, roles, dto.ScheduleListFilter{
		Page:      page,
		Limit:     limit,
		DateFrom:  strings.TrimSpace(c.Query("date_from")),
		DateTo:    strings.TrimSpace(c.Query("date_to")),
		ClassID:   classID,
		TeacherID: teacherID,
		SubjectID: subjectID,
		Type:      strings.TrimSpace(c.Query("type")),
	})
	if err != nil {
		c.Error(err)
		return
	}

	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar jadwal berhasil diambil", result)
}

// Get menangani GET /api/v1/schedules/{id}.
func (h *ScheduleController) Get(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	roles, _ := middlewares.CurrentRoles(c)

	id, ok := parseUserID(c)
	if !ok {
		return
	}

	result, err := h.schedules.Get(c.Request.Context(), actorID, roles, id)
	if err != nil {
		c.Error(err)
		return
	}

	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Detail jadwal berhasil diambil", result)
}

// Update menangani PATCH /api/v1/schedules/{id}.
func (h *ScheduleController) Update(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	id, ok := parseUserID(c)
	if !ok {
		return
	}

	var req dto.UpdateScheduleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	result, err := h.schedules.Update(c.Request.Context(), actorID, id, req)
	if err != nil {
		c.Error(err)
		return
	}

	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Jadwal berhasil diperbarui", result)
}

// Delete menangani DELETE /api/v1/schedules/{id}.
func (h *ScheduleController) Delete(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	id, ok := parseUserID(c)
	if !ok {
		return
	}

	if err := h.schedules.Delete(c.Request.Context(), actorID, id); err != nil {
		c.Error(err)
		return
	}

	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Jadwal berhasil dihapus", nil)
}

// BulkDeleteByDate menangani DELETE /api/v1/schedules/bulk-by-date.
func (h *ScheduleController) BulkDeleteByDate(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	classID, ok := parseOptionalInt64Query(c, "class_id")
	if !ok {
		return
	}
	result, err := h.schedules.BulkDeleteSchedulesByDate(
		c.Request.Context(),
		actorID,
		strings.TrimSpace(c.Query("date")),
		classID,
		strings.TrimSpace(c.Query("type")),
	)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Jadwal pada tanggal tersebut berhasil diproses", result)
}

func readUploadedXLSX(c *gin.Context) ([]byte, error) {
	fileHeader, err := c.FormFile("file")
	if err != nil || fileHeader == nil {
		return nil, utils.ErrImportFileInvalid.WithField("file", utils.FieldRequired, "File Excel (.xlsx) wajib diunggah pada field 'file'")
	}
	f, err := fileHeader.Open()
	if err != nil {
		return nil, utils.ErrImportFileInvalid
	}
	defer f.Close()
	fileBytes, err := io.ReadAll(io.LimitReader(f, 10*1024*1024))
	if err != nil || len(fileBytes) == 0 {
		return nil, utils.ErrImportFileInvalid
	}
	return fileBytes, nil
}
