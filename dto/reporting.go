package dto

import (
	"encoding/json"
	"time"
)

type ReportFilterRequest struct {
	StartDate string   `json:"start_date" form:"start_date"`
	EndDate   string   `json:"end_date" form:"end_date"`
	ClassID   *int64   `json:"class_id" form:"class_id"`
	StudentID *int64   `json:"student_id" form:"student_id"`
	TeacherID *int64   `json:"teacher_id" form:"teacher_id"`
	SubjectID *int64   `json:"subject_id" form:"subject_id"`
	Domains   []string `json:"domains" form:"domains"`
	Scope     string   `json:"scope" form:"scope"`
}

type ReportStudentAttendanceDomain struct {
	TotalRecords      int64   `json:"total_records"`
	HadirCount        int64   `json:"hadir_count"`
	IzinCount         int64   `json:"izin_count"`
	SakitCount        int64   `json:"sakit_count"`
	AlphaCount        int64   `json:"alpha_count"`
	DispensasiCount   int64   `json:"dispensasi_count"`
	AttendancePercent float64 `json:"attendance_percent"`
}

type ReportTeacherAttendanceDomain struct {
	TotalSchedules     int64 `json:"total_schedules"`
	HadirCount         int64 `json:"hadir_count"`
	GuruPenggantiCount int64 `json:"guru_pengganti_count"`
	TidakHadirCount    int64 `json:"tidak_hadir_count"`
	SelfConfirmedCount int64 `json:"self_confirmed_count"`
}

type ReportTeachingJournalDomain struct {
	TotalRequiredSchedules int64   `json:"total_required_schedules"`
	TotalFilled            int64   `json:"total_filled"`
	TotalUnfilled          int64   `json:"total_unfilled"`
	CompletionPercent      float64 `json:"completion_percent"`
}

type ReportSchoolActivityDomain struct {
	TotalActivities   int64   `json:"total_activities"`
	TotalRecords      int64   `json:"total_records"`
	HadirCount        int64   `json:"hadir_count"`
	IzinCount         int64   `json:"izin_count"`
	SakitCount        int64   `json:"sakit_count"`
	AlphaCount        int64   `json:"alpha_count"`
	DispensasiCount   int64   `json:"dispensasi_count"`
	AttendancePercent float64 `json:"attendance_percent"`
}

type ReportSummaryResponse struct {
	StartDate         string                         `json:"start_date"`
	EndDate           string                         `json:"end_date"`
	StudentAttendance *ReportStudentAttendanceDomain `json:"student_attendance,omitempty"`
	TeacherAttendance *ReportTeacherAttendanceDomain `json:"teacher_attendance,omitempty"`
	TeachingJournal   *ReportTeachingJournalDomain   `json:"teaching_journal,omitempty"`
	SchoolActivity    *ReportSchoolActivityDomain    `json:"school_activity_attendance,omitempty"`
}

type ReportMySummaryResponse struct {
	StartDate         string                        `json:"start_date"`
	EndDate           string                        `json:"end_date"`
	StudentAttendance ReportStudentAttendanceDomain `json:"student_attendance"`
	MyJournals        ReportTeachingJournalDomain   `json:"my_journals"`
}

type ReportClassInfo struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	GradeLevel int16  `json:"grade_level"`
}

type ReportClassSummaryResponse struct {
	StartDate          string                         `json:"start_date"`
	EndDate            string                         `json:"end_date"`
	Class              *ReportClassInfo               `json:"class"`
	LessonAttendance   *ReportStudentAttendanceDomain `json:"lesson_attendance,omitempty"`
	ActivityAttendance *ReportSchoolActivityDomain    `json:"activity_attendance,omitempty"`
}

type ExportJobResponse struct {
	ID            int64           `json:"id"`
	Scope         string          `json:"scope"`
	PlatformScope string          `json:"platform_scope"`
	Status        string          `json:"status"`
	Filters       json.RawMessage `json:"filters"`
	DownloadURL   *string         `json:"download_url,omitempty"`
	ErrorMessage  *string         `json:"error_message,omitempty"`
	IsExpired     bool            `json:"is_expired"`
	ExpiresAt     *time.Time      `json:"expires_at,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	CompletedAt   *time.Time      `json:"completed_at,omitempty"`
}

type ExportJobListResponse struct {
	Items []ExportJobResponse `json:"items"`
	Meta  PaginationResponse  `json:"meta"`
}
