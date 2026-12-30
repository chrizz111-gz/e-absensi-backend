package services

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/utils"
)

func TestNormalizePositiveIDs(t *testing.T) {
	single := int64(5)
	got := normalizePositiveIDs([]int64{0, -1, 5, 8, 8, 12}, &single)
	assert.Equal(t, []int64{5, 8, 12}, got)
	assert.Empty(t, normalizePositiveIDs([]int64{0, -3}, nil))
}

func TestValidateOptionalTimeRange(t *testing.T) {
	assert.NoError(t, validateOptionalTimeRange("", ""))
	assert.NoError(t, validateOptionalTimeRange("08:00", "10:30"))

	errBadFormat := validateOptionalTimeRange("08", "10:00")
	appErr, ok := errBadFormat.(*utils.AppError)
	assert.True(t, ok)
	assert.Equal(t, http.StatusUnprocessableEntity, appErr.HTTPStatus)

	errReversed := validateOptionalTimeRange("10:00", "09:00")
	appErr2, ok := errReversed.(*utils.AppError)
	assert.True(t, ok)
	assert.Equal(t, http.StatusUnprocessableEntity, appErr2.HTTPStatus)
}

func TestDispensationSubmitRequiresSiswaInti(t *testing.T) {
	svc := NewDispensationService(nil, nil, nil)
	_, err := svc.Submit(context.Background(), 1, []string{models.RoleSiswa}, dto.SubmitDispensationPayload{
		StudentIDs:      []int64{10},
		Reason:          "Lomba LKS",
		EvidenceFileURL: "/uploads/dispensations/surat.pdf",
	})
	appErr, ok := err.(*utils.AppError)
	assert.True(t, ok)
	assert.Equal(t, http.StatusForbidden, appErr.HTTPStatus)
}

func TestDispensationReviewRequiresWaliKelas(t *testing.T) {
	svc := NewDispensationService(nil, nil, nil)
	_, err := svc.Approve(context.Background(), 1, []string{models.RoleGuruMapel}, 99, dto.ReviewDispensationPayload{})
	appErr, ok := err.(*utils.AppError)
	assert.True(t, ok)
	assert.Equal(t, http.StatusForbidden, appErr.HTTPStatus)
}

func TestToDispensationResponseAndAttendanceFormMarker(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	reviewerID := int64(7)
	rec := &models.Dispensation{
		ID:              15,
		StudentID:       101,
		ClassID:         3,
		Date:            now,
		Reason:          "Lomba Provinsi",
		EvidenceFileURL: "/uploads/dispensations/tugas.pdf",
		Status:          models.DispensationStatusDraft,
		ReviewedBy:      &reviewerID,
		Reviewer:        &models.User{ID: 7, Name: "Wali X RPL"},
		Student: models.Student{
			ID:     101,
			UserID: 201,
			NISN:   "0123456789",
			User:   models.User{Name: "Budi", IsActive: true},
		},
		Class: models.Class{ID: 3, Name: "X RPL 1", GradeLevel: 10, IsActive: true},
	}
	resp := toDispensationResponse(rec)
	assert.Equal(t, "2026-12-29", resp.Date)
	assert.Equal(t, "draft", resp.Status)
	assert.NotNil(t, resp.ReviewerName)
	assert.Equal(t, "Wali X RPL", *resp.ReviewerName)
	assert.Equal(t, "Budi", resp.Student.Name)

	st := models.DispensationStatusDraft
	item := dto.AttendanceFormStudentItem{
		StudentID:          101,
		Name:               "Budi",
		Status:             models.StudentAttendanceStatusHadir,
		DispensationStatus: &st,
	}
	raw, err := json.Marshal(item)
	assert.NoError(t, err)
	assert.Contains(t, string(raw), `"dispensation_status":"draft"`)
}

func TestDispensationConstants(t *testing.T) {
	assert.Equal(t, "auto_from_dispensation", models.AttendanceSourceAutoFromDispensation)
	assert.Equal(t, "DISPENSATION_APPROVED", models.NotificationTypeDispensationApproved)
	assert.Equal(t, "DISPENSATION_REJECTED", models.NotificationTypeDispensationRejected)
	assert.Equal(t, "DISPENSATION_SUBMITTED", ActionDispensationSubmitted)
	assert.Equal(t, "DISPENSATION_APPROVED", ActionDispensationApproved)
	assert.Equal(t, "DISPENSATION_REJECTED", ActionDispensationRejected)
}
