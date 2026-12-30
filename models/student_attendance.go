package models

import "time"

// Konstanta status absensi siswa pada tabel student_attendances (020 & 039).
const (
	AttendanceStatusHadir             = "hadir"
	AttendanceStatusIzin              = "izin"
	AttendanceStatusSakit             = "sakit"
	AttendanceStatusAlpha             = "alpha"
	AttendanceStatusDispensasi        = "dispensasi"
	StudentAttendanceStatusHadir      = "hadir"
	StudentAttendanceStatusIzin       = "izin"
	StudentAttendanceStatusSakit      = "sakit"
	StudentAttendanceStatusAlpha      = "alpha"
	StudentAttendanceStatusDispensasi = "dispensasi"
)

// Konstanta source pencatatan absensi siswa (039_epic5_6_7_operational.sql).
const (
	AttendanceSourceManualGuru                  = "manual_guru"
	AttendanceSourceFallbackWaliKelas           = "fallback_wali_kelas"
	AttendanceSourceAutoFromLeaveRequest        = "auto_from_leave_request"
	AttendanceSourceAutoFromDispensation        = "auto_from_dispensation"
	AttendanceSourceManualEdit                  = "manual_edit"
	StudentAttendanceSourceCeklisGuru           = "manual_guru"
	StudentAttendanceSourceFallbackWaliKelas    = "fallback_wali_kelas"
	StudentAttendanceSourceAutoFromLeaveRequest = "auto_from_leave_request"
	StudentAttendanceSourceAutoFromDispensation = "auto_from_dispensation"
	StudentAttendanceSourceManualEdit           = "manual_edit"
)

// StudentAttendance merepresentasikan satu baris absensi siswa per jadwal (Epic 5).
// class_id dan academic_year_id adalah snapshot yang diisi otomatis oleh trigger DB.
// Revisi 6: created_by dan updated_by dipisah; tanpa kolom version.
type StudentAttendance struct {
	ID             int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	ScheduleID     int64     `gorm:"column:schedule_id;not null" json:"schedule_id"`
	StudentID      int64     `gorm:"column:student_id;not null" json:"student_id"`
	ClassID        int64     `gorm:"column:class_id;not null" json:"class_id"`
	AcademicYearID int64     `gorm:"column:academic_year_id;not null" json:"academic_year_id"`
	Status         string    `gorm:"column:status;size:12;not null" json:"status"`
	Source         string    `gorm:"column:source;size:24;not null" json:"source"`
	CreatedBy      int64     `gorm:"column:created_by;not null" json:"created_by"`
	UpdatedBy      int64     `gorm:"column:updated_by;not null" json:"updated_by"`
	Note           *string   `gorm:"column:note;size:500" json:"note"`
	UpdatedAt      time.Time `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`

	Schedule Schedule `gorm:"foreignKey:ScheduleID;references:ID" json:"schedule,omitempty"`
	Student  Student  `gorm:"foreignKey:StudentID;references:ID" json:"student,omitempty"`
	Class    Class    `gorm:"foreignKey:ClassID;references:ID" json:"class,omitempty"`
}

// TableName memetakan StudentAttendance ke tabel "student_attendances".
func (StudentAttendance) TableName() string {
	return "student_attendances"
}
