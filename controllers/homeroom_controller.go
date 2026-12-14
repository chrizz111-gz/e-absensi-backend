package controllers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"e-absensi-backend/dto"
	"e-absensi-backend/middlewares"
	"e-absensi-backend/services"
	"e-absensi-backend/utils"
)

// HomeroomController menangani seluruh endpoint HTTP EPIC 9 (Homeroom Management).
type HomeroomController struct {
	service *services.HomeroomService
}

// NewHomeroomController membuat instance HomeroomController.
func NewHomeroomController(service *services.HomeroomService) *HomeroomController {
	return &HomeroomController{service: service}
}

// AssignWaliKelas menangani PATCH /api/v1/classes/:id/wali-kelas (F9.1).
func (ctrl *HomeroomController) AssignWaliKelas(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	classID, ok := parseUserID(c)
	if !ok {
		return
	}

	var req dto.AssignWaliKelasRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.service.AssignWaliKelas(c.Request.Context(), actorID, classID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Wali Kelas berhasil diperbarui", resp)
}

// ListWaliKelas menangani GET /api/v1/classes/wali-kelas (F9.2).
func (ctrl *HomeroomController) ListWaliKelas(c *gin.Context) {
	academicYearID, ok := parseOptionalInt64Query(c, "academic_year_id")
	if !ok {
		return
	}
	isActive, ok := parseOptionalActiveFilter(c)
	if !ok {
		return
	}

	items, err := ctrl.service.ListWaliKelas(c.Request.Context(), academicYearID, isActive)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar monitoring Wali Kelas berhasil diambil", gin.H{
		"items": items,
	})
}

// EligibleStudents menangani GET /api/v1/classes/:id/eligible-students (F9.3).
func (ctrl *HomeroomController) EligibleStudents(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	classID, ok := parseUserID(c)
	if !ok {
		return
	}

	items, err := ctrl.service.ListEligibleStudents(c.Request.Context(), actorID, classID, strings.TrimSpace(c.Query("q")))
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar siswa tanpa kelas berhasil diambil", gin.H{
		"items": items,
	})
}

// InviteStudent menangani POST /api/v1/classes/:id/invite-student (F9.3).
func (ctrl *HomeroomController) InviteStudent(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	classID, ok := parseUserID(c)
	if !ok {
		return
	}

	var req dto.InviteStudentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.service.InviteStudent(c.Request.Context(), actorID, classID, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusCreated, utils.CodeCreated, "Siswa berhasil ditambahkan ke kelas", resp)
}

// AssignSiswaInti menangani PATCH /api/v1/classes/:id/siswa-inti/:position (F9.4).
func (ctrl *HomeroomController) AssignSiswaInti(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	classID, ok := parseUserID(c)
	if !ok {
		return
	}
	position := strings.TrimSpace(c.Param("position"))

	var req dto.AssignSiswaIntiRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.service.AssignSiswaInti(c.Request.Context(), actorID, classID, position, req)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Jabatan Siswa Inti berhasil diperbarui", resp)
}

// RevokeSiswaInti menangani DELETE /api/v1/classes/:id/siswa-inti/:position (F9.4).
func (ctrl *HomeroomController) RevokeSiswaInti(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	classID, ok := parseUserID(c)
	if !ok {
		return
	}
	position := strings.TrimSpace(c.Param("position"))

	resp, err := ctrl.service.RevokeSiswaInti(c.Request.Context(), actorID, classID, position)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Jabatan Siswa Inti berhasil dicabut", resp)
}

// GetMembers menangani GET /api/v1/classes/:id/members (F9.5).
func (ctrl *HomeroomController) GetMembers(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)
	classID, ok := parseUserID(c)
	if !ok {
		return
	}

	resp, err := ctrl.service.GetMembers(c.Request.Context(), actorID, actorRoles, classID)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar anggota kelas berhasil diambil", resp)
}
