package models

import (
	"encoding/json"
	"time"
)

const (
	ExportScopeDashboardAdmin           = "dashboard_admin"
	ExportScopeGuruSelf                 = "guru_self"
	ExportScopeWaliKelasSelf            = "wali_kelas_self"
	ExportScopeStudentAttendance        = "student_attendance"
	ExportScopeTeacherAttendance        = "teacher_attendance"
	ExportScopeTeachingJournal          = "teaching_journal"
	ExportScopeSchoolActivityAttendance = "school_activity_attendance"

	ExportPlatformWebOnly = "web_only"
	ExportPlatformAll     = "all"

	ExportStatusPending    = "pending"
	ExportStatusProcessing = "processing"
	ExportStatusCompleted  = "completed"
	ExportStatusFailed     = "failed"
)

// ExportJob merepresentasikan antrean export laporan asinkron (Epic 11).
type ExportJob struct {
	ID                int64           `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	RequestedByUserID *int64          `gorm:"column:requested_by_user_id" json:"requested_by_user_id"`
	Scope             string          `gorm:"column:scope;type:varchar(40);not null" json:"scope"`
	PlatformScope     string          `gorm:"column:platform_scope;type:varchar(10);not null" json:"platform_scope"`
	Filters           json.RawMessage `gorm:"column:filters;type:jsonb;not null" json:"filters"`
	Status            string          `gorm:"column:status;type:varchar(12);not null;default:'pending'" json:"status"`
	FileURL           *string         `gorm:"column:file_url;type:varchar(500)" json:"file_url,omitempty"`
	ErrorMessage      *string         `gorm:"column:error_message" json:"error_message,omitempty"`
	ExpiresAt         *time.Time      `gorm:"column:expires_at" json:"expires_at,omitempty"`
	CreatedAt         time.Time       `gorm:"column:created_at;not null;autoCreateTime" json:"created_at"`
	CompletedAt       *time.Time      `gorm:"column:completed_at" json:"completed_at,omitempty"`
}

func (ExportJob) TableName() string {
	return "export_jobs"
}
