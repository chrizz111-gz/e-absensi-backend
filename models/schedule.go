package models

import (
	"time"

	"gorm.io/gorm"
)

// Konstanta tipe jadwal pada tabel schedules.
const (
	ScheduleTypeLesson   = "pelajaran"
	ScheduleTypeActivity = "kegiatan"
)

// Schedule merepresentasikan satu baris jadwal harian (Epic 4).
//
// Nama field ScheduleDate/ScheduleType dipertahankan demi kompatibilitas kode
// Epic 5-8, tetapi GORM memetakannya ke kolom skema Revisi 6: date dan type.
// ActivityName tidak lagi tersimpan di schedules; nilainya diambil dari relasi
// school_activities agar kontrak JSON lama tetap terbaca oleh modul lain.
type Schedule struct {
	ID               int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	ScheduleDate     time.Time `gorm:"column:date;type:date;not null" json:"date"`
	StartTime        string    `gorm:"column:start_time;type:time;not null" json:"start_time"`
	EndTime          string    `gorm:"column:end_time;type:time;not null" json:"end_time"`
	ClassID          int64     `gorm:"column:class_id;not null" json:"class_id"`
	SubjectID        int64     `gorm:"column:subject_id;not null" json:"subject_id"`
	TeacherID        int64     `gorm:"column:teacher_id;not null" json:"teacher_id"`
	ScheduleType     string    `gorm:"column:type;size:10;not null;default:pelajaran" json:"type"`
	TemplateID       *int64    `gorm:"column:template_id" json:"template_id,omitempty"`
	SchoolActivityID *int64    `gorm:"column:school_activity_id" json:"school_activity_id,omitempty"`
	CreatedBy        *int64    `gorm:"column:created_by" json:"created_by,omitempty"`
	UpdatedAt        time.Time `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`

	Class          *Class            `gorm:"foreignKey:ClassID;references:ID" json:"class,omitempty"`
	Subject        *Subject          `gorm:"foreignKey:SubjectID;references:ID" json:"subject,omitempty"`
	Teacher        *Teacher          `gorm:"foreignKey:TeacherID;references:ID" json:"teacher,omitempty"`
	Template       *ScheduleTemplate `gorm:"foreignKey:TemplateID;references:ID" json:"template,omitempty"`
	SchoolActivity *SchoolActivity   `gorm:"foreignKey:SchoolActivityID;references:ID" json:"school_activity,omitempty"`

	// ActivityName adalah field turunan (bukan kolom DB) untuk kompatibilitas
	// modul Epic 7/8 yang sudah memakai nama kegiatan pada jadwal.
	ActivityName *string `gorm:"-" json:"activity_name,omitempty"`
}

// TableName memetakan Schedule ke tabel "schedules".
func (Schedule) TableName() string {
	return "schedules"
}

// AfterFind mengisi ActivityName dari relasi SchoolActivity bila tersedia.
func (s *Schedule) AfterFind(tx *gorm.DB) error {
	if s.SchoolActivity != nil && s.SchoolActivity.Name != "" {
		name := s.SchoolActivity.Name
		s.ActivityName = &name
	}
	return nil
}
