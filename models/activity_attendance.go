package models

import "time"

// Konstanta source pencatatan absensi kegiatan pada tabel activity_attendances (028).
const (
	ActivityAttendanceSourceManualWaliKelas       = "manual_wali_kelas"
	ActivityAttendanceSourceAutoFromLeaveRequest  = "auto_from_leave_request"
	ActivityAttendanceSourceManualCorrection      = "manual_correction"
)

// ActivityAttendance merepresentasikan satu baris absensi siswa pada jadwal
// bertipe kegiatan (Epic 8, migrasi 028_activity_attendances.sql).
type ActivityAttendance struct {
	ID               int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	ScheduleID       int64     `gorm:"column:schedule_id;not null" json:"schedule_id"`
	StudentID        int64     `gorm:"column:student_id;not null" json:"student_id"`
	Status           string    `gorm:"column:status;size:12;not null" json:"status"`
	Note             *string   `gorm:"column:note;type:text" json:"note"`
	Source           string    `gorm:"column:source;size:24;not null" json:"source"`
	RecordedByUserID *int64    `gorm:"column:recorded_by_user_id" json:"recorded_by_user_id"`
	UpdatedAt        time.Time `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`

	Schedule       Schedule `gorm:"foreignKey:ScheduleID;references:ID" json:"schedule,omitempty"`
	Student        Student  `gorm:"foreignKey:StudentID;references:ID" json:"student,omitempty"`
	RecordedByUser *User    `gorm:"foreignKey:RecordedByUserID;references:ID" json:"recorded_by_user,omitempty"`
}

// TableName memetakan ActivityAttendance ke tabel "activity_attendances".
func (ActivityAttendance) TableName() string {
	return "activity_attendances"
}
