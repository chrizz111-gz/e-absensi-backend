package models

import "time"

// TeachingJournal merepresentasikan satu entri jurnal mengajar per jadwal
// (Epic 7, migrasi 026_teaching_journals.sql). Berlaku untuk jadwal bertipe
// pelajaran maupun kegiatan, dan tidak bergantung pada teacher_attendances.
type TeachingJournal struct {
	ID                int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	ScheduleID        int64     `gorm:"column:schedule_id;not null" json:"schedule_id"`
	Materi            string    `gorm:"column:materi;size:255;not null" json:"materi"`
	DeskripsiKegiatan string    `gorm:"column:deskripsi_kegiatan;type:text;not null" json:"deskripsi_kegiatan"`
	FilledAt          time.Time `gorm:"column:filled_at;not null;autoCreateTime" json:"filled_at"`
	UpdatedAt         time.Time `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`

	Schedule Schedule `gorm:"foreignKey:ScheduleID;references:ID" json:"schedule,omitempty"`
}

// TableName memetakan TeachingJournal ke tabel "teaching_journals".
func (TeachingJournal) TableName() string {
	return "teaching_journals"
}

// JournalReminderLog merepresentasikan log pengingat otomatis ketika guru
// belum mengisi jurnal setelah jam selesai jadwal (Epic 7 F7.5, migrasi 027).
type JournalReminderLog struct {
	ID          int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	ScheduleID  int64     `gorm:"column:schedule_id;not null" json:"schedule_id"`
	TriggeredAt time.Time `gorm:"column:triggered_at;not null;autoCreateTime" json:"triggered_at"`
}

// TableName memetakan JournalReminderLog ke tabel "journal_reminder_logs".
func (JournalReminderLog) TableName() string {
	return "journal_reminder_logs"
}
