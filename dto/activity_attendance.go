package dto

import "time"

// =============================================================================
// EPIC 8 — School Activity Attendance (Absensi Kegiatan Sekolah)
// =============================================================================

// ActivityParticipantItem adalah satu baris siswa peserta kegiatan pada
// GET /school-activities/:id/classes/:class_id/participants (F8.1).
type ActivityParticipantItem struct {
	StudentID           int64      `json:"student_id"`
	NISN                string     `json:"nisn"`
	StudentName         string     `json:"student_name"`
	AttendanceID        *int64     `json:"attendance_id"`
	Status              *string    `json:"status"`
	Source              *string    `json:"source"`
	SourceLabel         *string    `json:"source_label"`
	LeaveRequestOutcome *string    `json:"leave_request_outcome"`
	PrefilledStatus     *string    `json:"prefilled_status,omitempty"`
	Note                *string    `json:"note"`
	CorrectionReason    *string    `json:"correction_reason"`
	UpdatedAt           *time.Time `json:"updated_at"`
}

// ActivityParticipantsResponse adalah payload
// GET /school-activities/:id/classes/:class_id/participants (F8.1).
type ActivityParticipantsResponse struct {
	SchoolActivityID int64                     `json:"school_activity_id"`
	Name             string                    `json:"name"`
	Date             string                    `json:"date"`
	StartTime        string                    `json:"start_time"`
	EndTime          string                    `json:"end_time"`
	ClassID          int64                     `json:"class_id"`
	ClassName        string                    `json:"class_name"`
	IsSnapshot       bool                      `json:"is_snapshot"`
	TotalStudents    int                       `json:"total_students"`
	FilledCount      int                       `json:"filled_count"`
	Participants     []ActivityParticipantItem `json:"participants"`
}

// SubmitActivityAttendanceItem adalah satu item input absensi kegiatan pada
// POST /school-activities/:id/classes/:class_id/attendances (F8.2).
// UpdatedAt wajib dikirim (boleh null untuk baris baru).
type SubmitActivityAttendanceItem struct {
	StudentID int64      `json:"student_id" binding:"required"`
	Status    string     `json:"status" binding:"required"`
	Note      *string    `json:"note"`
	UpdatedAt *time.Time `json:"updated_at"`
}

// SubmitActivityAttendanceRequest adalah payload
// POST /school-activities/:id/classes/:class_id/attendances (F8.2).
type SubmitActivityAttendanceRequest struct {
	Items []SubmitActivityAttendanceItem `json:"items" binding:"required"`
}

// ActivityAttendanceResponse adalah representasi satu baris absensi kegiatan.
type ActivityAttendanceResponse struct {
	ID               int64                  `json:"id"`
	SchoolActivityID int64                  `json:"school_activity_id"`
	SchoolActivity   *SchoolActivitySummary `json:"school_activity,omitempty"`
	ClassID          int64                  `json:"class_id"`
	Class            *ScheduleClassSummary  `json:"class,omitempty"`
	StudentID        int64                  `json:"student_id"`
	Student          *StudentSummary        `json:"student,omitempty"`
	Status           string                 `json:"status"`
	Note             *string                `json:"note"`
	Source           string                 `json:"source"`
	SourceLabel      string                 `json:"source_label"`
	RecordedBy       int64                  `json:"recorded_by"`
	CorrectionReason *string                `json:"correction_reason"`
	UpdatedAt        time.Time              `json:"updated_at"`
}

// SchoolActivitySummary adalah ringkasan kegiatan untuk response absensi.
type SchoolActivitySummary struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Date      string `json:"date"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
}

// SubmitActivityAttendanceResponse adalah hasil
// POST /school-activities/:id/classes/:class_id/attendances (F8.2).
type SubmitActivityAttendanceResponse struct {
	SchoolActivityID int64                        `json:"school_activity_id"`
	ClassID          int64                        `json:"class_id"`
	RecordedCount    int                          `json:"recorded_count"`
	IsUpdate         bool                         `json:"is_update"`
	Items            []ActivityAttendanceResponse `json:"items"`
}

// ActivityAttendanceListFilter adalah parameter query untuk
// GET /activity-attendances & /activity-attendances/export (F8.4/F8.5).
type ActivityAttendanceListFilter struct {
	Page         int
	Limit        int
	DateFrom     string
	DateTo       string
	ClassID      *int64
	ActivityID   *int64
	ActivityName string
	Status       string
	Source       string
}

// ActivityAttendanceListResponse adalah hasil berhalaman GET /activity-attendances (F8.4).
type ActivityAttendanceListResponse struct {
	Items    []ActivityAttendanceResponse `json:"items"`
	DateFrom string                       `json:"date_from"`
	DateTo   string                       `json:"date_to"`
	Meta     PaginationResponse           `json:"meta"`
}

// CreateCorrectedActivityAttendanceRequest adalah payload
// POST /activity-attendances/correct (F8.4 - input baris baru oleh Admin/Waka).
type CreateCorrectedActivityAttendanceRequest struct {
	SchoolActivityID int64   `json:"school_activity_id" binding:"required"`
	ClassID          int64   `json:"class_id" binding:"required"`
	StudentID        int64   `json:"student_id" binding:"required"`
	Status           string  `json:"status" binding:"required"`
	Note             *string `json:"note"`
	CorrectionReason string  `json:"correction_reason" binding:"required"`
}

// CorrectActivityAttendanceRequest adalah payload
// PATCH /activity-attendances/:id/correct (F8.4).
type CorrectActivityAttendanceRequest struct {
	Status           string     `json:"status" binding:"required"`
	Note             *string    `json:"note"`
	CorrectionReason string     `json:"correction_reason" binding:"required"`
	UpdatedAt        *time.Time `json:"updated_at" binding:"required"`
}

// WaliKelasSchoolActivityItem adalah satu kartu kegiatan pada
// GET /classes/my/school-activities (F8.1).
type WaliKelasSchoolActivityItem struct {
	SchoolActivityID  int64  `json:"school_activity_id"`
	ClassID           int64  `json:"class_id"`
	ClassName         string `json:"class_name"`
	Name              string `json:"name"`
	Date              string `json:"date"`
	StartTime         string `json:"start_time"`
	EndTime           string `json:"end_time"`
	IsHolidayActivity bool   `json:"is_holiday_activity"`
	TotalStudents     int    `json:"total_students"`
	FilledCount       int    `json:"filled_count"`
	ProgressStatus    string `json:"progress_status"`
}

// MySchoolActivitiesResponse adalah payload GET /classes/my/school-activities (F8.1).
type MySchoolActivitiesResponse struct {
	ClassID    int64                         `json:"class_id"`
	ClassName  string                        `json:"class_name"`
	Activities []WaliKelasSchoolActivityItem `json:"activities"`
}

// MySchoolActivitiesFilter adalah filter GET /classes/my/school-activities.
type MySchoolActivitiesFilter struct {
	Scope     string
	StartDate string
	EndDate   string
}
