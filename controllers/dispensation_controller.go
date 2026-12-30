package controllers

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"e-absensi-backend/dto"
	"e-absensi-backend/middlewares"
	"e-absensi-backend/services"
	"e-absensi-backend/utils"
)

// DispensationController menangani endpoint Epic 5 Dispensasi (FP-01).
type DispensationController struct {
	svc *services.DispensationService
}

func NewDispensationController(svc *services.DispensationService) *DispensationController {
	return &DispensationController{svc: svc}
}

// Submit menangani POST /api/v1/dispensations.
func (ctrl *DispensationController) Submit(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)

	var payload dto.SubmitDispensationPayload
	contentType := strings.ToLower(c.GetHeader("Content-Type"))
	if strings.Contains(contentType, "multipart/form-data") {
		payload.Date = strings.TrimSpace(c.PostForm("date"))
		payload.StartTime = strings.TrimSpace(c.PostForm("start_time"))
		payload.EndTime = strings.TrimSpace(c.PostForm("end_time"))
		payload.Reason = strings.TrimSpace(c.PostForm("reason"))
		payload.EvidenceFileURL = strings.TrimSpace(c.PostForm("evidence_file_url"))

		rawIDs := append([]string(nil), c.PostFormArray("student_ids[]")...)
		rawIDs = append(rawIDs, c.PostFormArray("student_ids")...)
		if single := strings.TrimSpace(c.PostForm("student_id")); single != "" {
			rawIDs = append(rawIDs, single)
		}
		for _, raw := range rawIDs {
			for _, part := range strings.Split(raw, ",") {
				trimmed := strings.TrimSpace(part)
				if trimmed == "" {
					continue
				}
				parsed, err := strconv.ParseInt(trimmed, 10, 64)
				if err != nil || parsed <= 0 {
					c.Error(utils.NewValidationError([]utils.FieldError{{
						Field:   "student_ids",
						Code:    utils.FieldInvalidID,
						Message: "student_ids harus berupa bilangan positif",
					}}))
					return
				}
				payload.StudentIDs = append(payload.StudentIDs, parsed)
			}
		}

		fileHeader, err := c.FormFile("evidence_file")
		if err != nil {
			if payload.EvidenceFileURL == "" {
				c.Error(utils.ErrEvidenceFileRequired.WithField("evidence_file", utils.CodeEvidenceFileRequired, "Lampiran surat tugas (gambar/PDF) wajib diunggah"))
				return
			}
		} else {
			savedURL, uploadErr := saveUploadedEvidenceFile(fileHeader, "dispensations")
			if uploadErr != nil {
				c.Error(uploadErr)
				return
			}
			payload.EvidenceFileURL = savedURL
		}
	} else {
		if err := c.ShouldBindJSON(&payload); err != nil {
			c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
			return
		}
	}

	resp, err := ctrl.svc.Submit(c.Request.Context(), actorID, actorRoles, payload)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusCreated, utils.CodeCreated, "Pengajuan dispensasi berhasil dibuat", resp)
}

// Approve menangani PATCH /api/v1/dispensations/:id/approve.
func (ctrl *DispensationController) Approve(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)
	id, ok := parseUserID(c)
	if !ok {
		return
	}

	var payload dto.ReviewDispensationPayload
	if err := c.ShouldBindJSON(&payload); err != nil && !errors.Is(err, io.EOF) {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.svc.Approve(c.Request.Context(), actorID, actorRoles, id, payload)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Pengajuan dispensasi disetujui", resp)
}

// Reject menangani PATCH /api/v1/dispensations/:id/reject.
func (ctrl *DispensationController) Reject(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)
	id, ok := parseUserID(c)
	if !ok {
		return
	}

	var payload dto.ReviewDispensationPayload
	if err := c.ShouldBindJSON(&payload); err != nil && !errors.Is(err, io.EOF) {
		c.Error(utils.NewValidationError(utils.FormatValidationErrors(err)))
		return
	}

	resp, err := ctrl.svc.Reject(c.Request.Context(), actorID, actorRoles, id, payload)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Pengajuan dispensasi ditolak", resp)
}

// List menangani GET /api/v1/dispensations.
func (ctrl *DispensationController) List(c *gin.Context) {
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
	studentID, ok := parseOptionalInt64Query(c, "student_id")
	if !ok {
		return
	}

	resp, err := ctrl.svc.List(c.Request.Context(), actorID, actorRoles, dto.DispensationListFilter{
		Page:      page,
		Limit:     limit,
		Date:      strings.TrimSpace(c.Query("date")),
		DateFrom:  strings.TrimSpace(c.Query("date_from")),
		DateTo:    strings.TrimSpace(c.Query("date_to")),
		ClassID:   classID,
		StudentID: studentID,
		Status:    strings.TrimSpace(c.Query("status")),
	})
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar pengajuan dispensasi berhasil diambil", resp)
}

// Get menangani GET /api/v1/dispensations/:id.
func (ctrl *DispensationController) Get(c *gin.Context) {
	actorID, ok := currentActorID(c)
	if !ok {
		return
	}
	actorRoles, _ := middlewares.CurrentRoles(c)
	id, ok := parseUserID(c)
	if !ok {
		return
	}

	resp, err := ctrl.svc.Get(c.Request.Context(), actorID, actorRoles, id)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Detail pengajuan dispensasi berhasil diambil", resp)
}
