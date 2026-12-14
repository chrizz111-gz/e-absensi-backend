package models

import "time"

// TeachingJournal merepresentasikan satu entri jurnal mengajar per jadwal
// (Epic 7, migrasi 026_teaching_journals.sql). Berlaku untuk jadwal bertipe
// pelajaran maupun kegiatan, dan tidak bergantung pada teacher_attendances.
type TeachingJournal struct {
	ID                int64      `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	ScheduleID        int64      `gorm:"column:schedule_id;not null" json:"schedule_id"`
	Materi            string     `gorm:"column:materi;size:255;not null" json:"materi"`
	DeskripsiKegiatan string     `gorm:"column:deskripsi_kegiatan;type:text;not null" json:"deskripsi_kegiatan"`
	FilledAt          time.Time  `gorm:"column:filled_at;not null;autoCreateTime" json:"filled_at"`
	UpdatedAt         time.Time  `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`
	FilledByTeacherID *int64     `gorm:"column:filled_by_teacher_id" json:"filled_by_teacher_id"`
	CorrectedByUserID *int64     `gorm:"column:corrected_by_user_id" json:"corrected_by_user_id"`
	CorrectedAt       *time.Time `gorm:"column:corrected_at" json:"corrected_at"`
	CorrectionReason  *string    `gorm:"column:correction_reason;type:text" json:"correction_reason"`

	Schedule        Schedule `gorm:"foreignKey:ScheduleID;references:ID" json:"schedule,omitempty"`
	FilledByTeacher *Teacher `gorm:"foreignKey:FilledByTeacherID;references:ID" json:"filled_by_teacher,omitempty"`
	CorrectedByUser *User    `gorm:"foreignKey:CorrectedByUserID;references:ID" json:"corrected_by_user,omitempty"`
}

// TableName memetakan TeachingJournal ke tabel "teaching_journals".
func (TeachingJournal) TableName() string {
	return "teaching_journals"
}

// JournalReminderLog merepresentasikan log pengingat otomatis ketika guru
// belum mengisi jurnal setelah jam selesai jadwal (Epic 7 F7.5, migrasi 027).
type JournalReminderLog struct {
	ID              int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	ScheduleID      int64     `gorm:"column:schedule_id;not null" json:"schedule_id"`
	TargetTeacherID int64     `gorm:"column:target_teacher_id;not null" json:"target_teacher_id"`
	TriggeredAt     time.Time `gorm:"column:triggered_at;not null;autoCreateTime" json:"triggered_at"`
}

// TableName memetakan JournalReminderLog ke tabel "journal_reminder_logs".
func (JournalReminderLog) TableName() string {
	return "journal_reminder_logs"
}
