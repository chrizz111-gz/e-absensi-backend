package dto

import "time"

// =============================================================================
// EPIC 8 — School Activity Attendance (Absensi Kegiatan Sekolah)
// =============================================================================

// ActivityParticipantItem adalah satu baris siswa peserta kegiatan pada
// GET /api/v1/schedules/:id/activity-participants (F8.1).
type ActivityParticipantItem struct {
	StudentID            int64      `json:"student_id"`
	UserID               int64      `json:"user_id"`
	Name                 string     `json:"name"`
	NISN                 string     `json:"nisn"`
	ActivityAttendanceID *int64     `json:"activity_attendance_id,omitempty"`
	Status               string     `json:"status"`
	Note                 *string    `json:"note,omitempty"`
	Source               *string    `json:"source,omitempty"`
	PreFilledFromLeave   bool       `json:"pre_filled_from_leave"`
	UpdatedAt            *time.Time `json:"updated_at,omitempty"`
}

// ActivityParticipantsResponse adalah payload GET /api/v1/schedules/:id/activity-participants (F8.1).
type ActivityParticipantsResponse struct {
	Schedule          ScheduleResponse          `json:"schedule"`
	IsAlreadyRecorded bool                      `json:"is_already_recorded"`
	Participants      []ActivityParticipantItem `json:"participants"`
}

// SubmitActivityAttendanceItem adalah satu item input absensi kegiatan pada
// POST /api/v1/schedules/:id/activity-attendance (F8.2).
type SubmitActivityAttendanceItem struct {
	StudentID int64   `json:"student_id" binding:"required"`
	Status    string  `json:"status" binding:"required"`
	Note      *string `json:"note"`
}

// SubmitActivityAttendanceRequest adalah payload POST /api/v1/schedules/:id/activity-attendance (F8.2).
type SubmitActivityAttendanceRequest struct {
	Items []SubmitActivityAttendanceItem `json:"items" binding:"required"`
}

// ActivityAttendanceResponse adalah representasi satu baris absensi kegiatan (F8.2/F8.4).
type ActivityAttendanceResponse struct {
	ID               int64             `json:"id"`
	ScheduleID       int64             `json:"schedule_id"`
	Schedule         *ScheduleResponse `json:"schedule,omitempty"`
	StudentID        int64             `json:"student_id"`
	Student          *StudentSummary   `json:"student,omitempty"`
	Status           string            `json:"status"`
	Note             *string           `json:"note"`
	Source           string            `json:"source"`
	RecordedByUserID *int64            `json:"recorded_by_user_id"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

// SubmitActivityAttendanceResponse adalah hasil POST /api/v1/schedules/:id/activity-attendance (F8.2).
type SubmitActivityAttendanceResponse struct {
	ScheduleID    int64                        `json:"schedule_id"`
	RecordedCount int                          `json:"recorded_count"`
	IsUpdate      bool                         `json:"is_update"`
	Items         []ActivityAttendanceResponse `json:"items"`
}

// ActivityAttendanceListFilter adalah parameter query untuk GET /activity-attendance & /export (F8.4/F8.5).
type ActivityAttendanceListFilter struct {
	Page         int
	Limit        int
	DateFrom     string
	DateTo       string
	ClassID      *int64
	ActivityName string
	Status       string
}

// ActivityAttendanceListResponse adalah hasil berhalaman GET /api/v1/activity-attendance (F8.4).
type ActivityAttendanceListResponse struct {
	Items    []ActivityAttendanceResponse `json:"items"`
	DateFrom string                       `json:"date_from"`
	DateTo   string                       `json:"date_to"`
	Meta     PaginationResponse           `json:"meta"`
}

// CorrectActivityAttendanceRequest adalah payload PATCH /api/v1/activity-attendance/:id/correct (F8.4).
type CorrectActivityAttendanceRequest struct {
	Status        string     `json:"status" binding:"required"`
	AlasanKoreksi string     `json:"alasan_koreksi" binding:"required"`
	UpdatedAt     *time.Time `json:"updated_at" binding:"required"`
}
