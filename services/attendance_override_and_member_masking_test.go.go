package services

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
)

func TestResolveScheduleFormAccessFP06(t *testing.T) {
	fixedNow := time.Date(2026, 12, 30, 12, 0, 0, 0, jakartaLocation())
	svc := &StudentAttendanceService{now: func() time.Time { return fixedNow }}

	oldSched := &models.Schedule{
		ID:           10,
		ClassID:      1,
		ScheduleDate: time.Date(2026, 12, 15, 0, 0, 0, 0, jakartaLocation()), // > 7 hari lalu
		StartTime:    "07:00:00",
		EndTime:      "08:30:00",
		ScheduleType: models.ScheduleTypeLesson,
	}

	// Admin dan Waka Kurikulum diizinkan input absensi > 7 hari dengan mode manual_edit
	for _, role := range []string{models.RoleAdmin, models.RoleWakaKurikulum} {
		mode, canSubmit, err := svc.resolveScheduleFormAccess(1, []string{role}, oldSched, nil, true)
		require.NoError(t, err)
		assert.Equal(t, models.StudentAttendanceSourceManualEdit, mode)
		assert.True(t, canSubmit)
	}

	// Dalam 7 hari, Admin mode read-only (tidak mengambil alih jalur guru/wali kelas)
	recentSched := &models.Schedule{
		ID:           11,
		ClassID:      1,
		ScheduleDate: time.Date(2026, 12, 29, 0, 0, 0, 0, jakartaLocation()),
		StartTime:    "07:00:00",
		EndTime:      "08:30:00",
		ScheduleType: models.ScheduleTypeLesson,
	}
	_, canSubmitRecent, err := svc.resolveScheduleFormAccess(1, []string{models.RoleAdmin}, recentSched, nil, true)
	require.NoError(t, err)
	assert.False(t, canSubmitRecent)
}

func TestClassMemberItemJSONMasking_T09_08(t *testing.T) {
	pos := "ketua_kelas"

	// Untuk role Siswa: Email dan NISN nil -> tidak muncul sama sekali di JSON
	studentView := dto.ClassMemberItem{
		StudentID:         5,
		UserID:            15,
		Name:              "Budi",
		SiswaIntiPosition: &pos,
		IsActive:          true,
	}
	rawStudent, err := json.Marshal(studentView)
	require.NoError(t, err)
	var mStudent map[string]interface{}
	require.NoError(t, json.Unmarshal(rawStudent, &mStudent))
	_, hasEmail := mStudent["email"]
	_, hasNISN := mStudent["nisn"]
	assert.False(t, hasEmail, "email tidak boleh ada di payload JSON untuk Siswa")
	assert.False(t, hasNISN, "nisn tidak boleh ada di payload JSON untuk Siswa")
	assert.Equal(t, "Budi", mStudent["name"])
	assert.Equal(t, "ketua_kelas", mStudent["siswa_inti_position"])

	// Untuk role berwenang (Wali Kelas / Admin / Waka): Email dan NISN tetap muncul
	email := "budi@example.com"
	nisn := "1234567890"
	staffView := dto.ClassMemberItem{
		StudentID:         5,
		UserID:            15,
		Name:              "Budi",
		Email:             &email,
		NISN:              &nisn,
		SiswaIntiPosition: &pos,
		IsActive:          true,
	}
	rawStaff, err := json.Marshal(staffView)
	require.NoError(t, err)
	var mStaff map[string]interface{}
	require.NoError(t, json.Unmarshal(rawStaff, &mStaff))
	assert.Equal(t, "budi@example.com", mStaff["email"])
	assert.Equal(t, "1234567890", mStaff["nisn"])
}
