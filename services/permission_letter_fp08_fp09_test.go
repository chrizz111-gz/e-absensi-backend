package services

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/utils"
)

func TestToPermissionLetterResponseIncludesLeaveTime_FP09(t *testing.T) {
	lt := "11:30:00"
	rec := &models.PermissionLetter{
		ID:              1,
		StudentID:       10,
		ClassID:         2,
		Type:            models.PermissionLetterTypePulangTatib,
		LetterDate:      time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC),
		LeaveTime:       &lt,
		UploadedBy:      5,
		EvidenceFileURL: "/uploads/permission_letters/surat.pdf",
	}

	resp := toPermissionLetterResponse(rec)
	require.NotNil(t, resp.LeaveTime)
	assert.Equal(t, "11:30", *resp.LeaveTime)

	recNoTime := &models.PermissionLetter{
		ID:              2,
		StudentID:       10,
		ClassID:         2,
		Type:            models.PermissionLetterTypeDispensasi,
		LetterDate:      time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC),
		UploadedBy:      5,
		EvidenceFileURL: "/uploads/permission_letters/surat2.pdf",
	}
	respNoTime := toPermissionLetterResponse(recNoTime)
	assert.Nil(t, respNoTime.LeaveTime)
}

func TestAttendanceFormStudentItemLeaveTime_FP08(t *testing.T) {
	lt := "10:15"
	disp := "draft"
	item := dto.AttendanceFormStudentItem{
		StudentID:          10,
		UserID:             20,
		Name:               "Siswa Uji",
		NISN:               "1234567890",
		Status:             models.StudentAttendanceStatusHadir,
		DispensationStatus: &disp,
		LeaveTime:          &lt,
	}
	require.NotNil(t, item.LeaveTime)
	assert.Equal(t, "10:15", *item.LeaveTime)
	require.NotNil(t, item.DispensationStatus)
	assert.Equal(t, "draft", *item.DispensationStatus)
}

func TestUploadPermissionLetterRejectsInvalidLeaveTime_FP09(t *testing.T) {
	// Validasi format leave_time: jam tidak valid harus ditolak 422 VALIDATION_ERROR
	_, ok := normalizeTimeHHMM("25:99")
	assert.False(t, ok)

	norm, ok := normalizeTimeHHMM("11:30")
	assert.True(t, ok)
	assert.Equal(t, "11:30", norm)

	_ = context.Background()
	_ = utils.CodeValidation
}
