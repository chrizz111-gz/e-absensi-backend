package models

import "time"

// Konstanta status kehadiran guru pada tabel teacher_attendances (019 & 039).
const (
	TeacherAttendanceHadir               = "hadir"
	TeacherAttendanceGuruPengganti       = "guru_pengganti"
	TeacherAttendanceTidakHadir          = "tidak_hadir"
	TeacherAttendanceStatusHadir         = "hadir"
	TeacherAttendanceStatusGuruPengganti = "guru_pengganti"
	TeacherAttendanceStatusTidakHadir    = "tidak_hadir"
)

// Konstanta metode konfirmasi kehadiran guru (039_epic5_6_7_operational.sql).
const (
	ConfirmationMethodQRScan        = "qr_scan"
	ConfirmationMethodKodeCadangan  = "kode_cadangan"
	ConfirmationMethodManualCorrect = "manual_correction"
	TeacherConfirmationQRScan       = "qr_scan"
	TeacherConfirmationBackupCode   = "kode_cadangan"
	TeacherConfirmationKoreksiAdmin = "manual_correction"
)

// Konstanta role pembuat QR kehadiran guru (019).
const (
	TeacherQRGeneratedBySiswaInti = "siswa_inti"
	TeacherQRGeneratedByWaliKelas = "wali_kelas"
)

// TeacherAttendance merepresentasikan kehadiran guru per jadwal pelajaran (Epic 6).
// Satu baris per schedule_id (UNIQUE). Revisi 6 menambahkan scheduled_teacher_id,
// is_self_confirmed, corrected_by_user_id, dan correction_reason.
type TeacherAttendance struct {
	ID                  int64      `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	ScheduleID          int64      `gorm:"column:schedule_id;not null" json:"schedule_id"`
	ScheduledTeacherID  int64      `gorm:"column:scheduled_teacher_id;not null" json:"scheduled_teacher_id"`
	Status              string     `gorm:"column:status;size:20;not null" json:"status"`
	ConfirmedTeacherID  *int64     `gorm:"column:confirmed_teacher_id" json:"confirmed_teacher_id"`
	ConfirmationMethod  *string    `gorm:"column:confirmation_method;size:20" json:"confirmation_method"`
	ConfirmedAt         *time.Time `gorm:"column:confirmed_at" json:"confirmed_at"`
	GeneratedByUserID   *int64     `gorm:"column:generated_by_user_id" json:"generated_by_user_id"`
	GeneratedByRole     *string    `gorm:"column:generated_by_role;size:20" json:"generated_by_role"`
	IsSelfConfirmed     bool       `gorm:"column:is_self_confirmed;not null;default:false" json:"is_self_confirmed"`
	Keterangan          *string    `gorm:"column:keterangan" json:"keterangan"`
	KeteranganUpdatedBy *int64     `gorm:"column:keterangan_updated_by" json:"keterangan_updated_by,omitempty"`
	CorrectedByUserID   *int64     `gorm:"column:corrected_by_user_id" json:"corrected_by_user_id,omitempty"`
	CorrectionReason    *string    `gorm:"column:correction_reason" json:"correction_reason,omitempty"`
	CreatedAt           time.Time  `gorm:"column:created_at;not null;autoCreateTime" json:"created_at"`
	UpdatedAt           time.Time  `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`

	Schedule         Schedule `gorm:"foreignKey:ScheduleID;references:ID" json:"schedule,omitempty"`
	ScheduledTeacher *Teacher `gorm:"foreignKey:ScheduledTeacherID;references:ID" json:"scheduled_teacher,omitempty"`
	ConfirmedTeacher *Teacher `gorm:"foreignKey:ConfirmedTeacherID;references:ID" json:"confirmed_teacher,omitempty"`
	GeneratedByUser  *User    `gorm:"foreignKey:GeneratedByUserID;references:ID" json:"generated_by_user,omitempty"`
	KeteranganEditor *User    `gorm:"foreignKey:KeteranganUpdatedBy;references:ID" json:"keterangan_editor,omitempty"`
	CorrectedByUser  *User    `gorm:"foreignKey:CorrectedByUserID;references:ID" json:"corrected_by_user,omitempty"`
}

// TableName memetakan TeacherAttendance ke tabel "teacher_attendances".
func (TeacherAttendance) TableName() string {
	return "teacher_attendances"
}
