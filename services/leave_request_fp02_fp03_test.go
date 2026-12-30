package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"e-absensi-backend/models"
)

func TestScheduleOverlapsLeaveTime(t *testing.T) {
	schedMorning := models.Schedule{StartTime: "07:00:00", EndTime: "08:30:00"}
	schedMid := models.Schedule{StartTime: "08:30:00", EndTime: "10:00:00"}
	schedLate := models.Schedule{StartTime: "10:15:00", EndTime: "11:45:00"}

	assert.True(t, scheduleOverlapsLeaveTime(schedMorning, nil, nil))
	assert.True(t, scheduleOverlapsLeaveTime(schedMid, nil, nil))

	st := "08:00:00"
	et := "10:00:00"
	assert.True(t, scheduleOverlapsLeaveTime(schedMorning, &st, &et))
	assert.True(t, scheduleOverlapsLeaveTime(schedMid, &st, &et))
	assert.False(t, scheduleOverlapsLeaveTime(schedLate, &st, &et))
}

func TestToLeaveRequestResponseIncludesTimeAndEndDate(t *testing.T) {
	start := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	st := "08:00:00"
	et := "10:00:00"

	rec := &models.LeaveRequest{
		ID:              10,
		StudentID:       5,
		ClassID:         2,
		Type:            models.LeaveRequestTypeIzin,
		Date:            start,
		EndDate:         &end,
		StartTime:       &st,
		EndTime:         &et,
		Reason:          "Urusan keluarga",
		EvidenceFileURL: "/uploads/leave_requests/bukti.pdf",
		Status:          models.LeaveRequestStatusDraft,
	}

	resp := toLeaveRequestResponse(rec, false)
	if assert.NotNil(t, resp.EndDate) {
		assert.Equal(t, "2026-12-31", *resp.EndDate)
	}
	if assert.NotNil(t, resp.StartTime) {
		assert.Equal(t, "08:00", *resp.StartTime)
	}
	if assert.NotNil(t, resp.EndTime) {
		assert.Equal(t, "10:00", *resp.EndTime)
	}
}
