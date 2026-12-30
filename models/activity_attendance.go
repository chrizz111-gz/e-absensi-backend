package models

import "time"

// Konstanta source pencatatan absensi kegiatan pada tabel activity_attendances.
const (
	ActivityAttendanceSourceManualWaliKelas      = "manual_wali_kelas"
	ActivityAttendanceSourceAutoFromLeaveRequest = "auto_from_leave_request"
	ActivityAttendanceSourceAutoFromDispensation = "auto_from_dispensation"
	ActivityAttendanceSourceManualCorrection     = "manual_correction"
)

// ActivityAttendance merepresentasikan satu baris absensi siswa pada kegiatan
// sekolah terpusat (Epic 8, migrasi 040_epic8_activity_attendance.sql).
// Unique key: (school_activity_id, class_id, student_id).
type ActivityAttendance struct {
	ID               int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	SchoolActivityID int64     `gorm:"column:school_activity_id;not null" json:"school_activity_id"`
	ClassID          int64     `gorm:"column:class_id;not null" json:"class_id"`
	StudentID        int64     `gorm:"column:student_id;not null" json:"student_id"`
	Status           string    `gorm:"column:status;size:12;not null" json:"status"`
	Note             *string   `gorm:"column:note;type:text" json:"note"`
	Source           string    `gorm:"column:source;size:24;not null" json:"source"`
	RecordedBy       int64     `gorm:"column:recorded_by;not null" json:"recorded_by"`
	CorrectionReason *string   `gorm:"column:correction_reason;type:text" json:"correction_reason"`
	UpdatedAt        time.Time `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`

	SchoolActivity *SchoolActivity `gorm:"foreignKey:SchoolActivityID;references:ID" json:"school_activity,omitempty"`
	Class          *Class          `gorm:"foreignKey:ClassID;references:ID" json:"class,omitempty"`
	Student        *Student        `gorm:"foreignKey:StudentID;references:ID" json:"student,omitempty"`
	RecordedByUser *User           `gorm:"foreignKey:RecordedBy;references:ID" json:"recorded_by_user,omitempty"`
}

// TableName memetakan ActivityAttendance ke tabel "activity_attendances".
func (ActivityAttendance) TableName() string {
	return "activity_attendances"
}
