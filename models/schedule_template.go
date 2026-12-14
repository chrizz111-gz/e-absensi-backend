package models

import "time"

// ScheduleTemplate merepresentasikan pola jadwal mingguan per semester
// (Epic 4 F4.2). Tabel aktual tidak memiliki created_by/created_at.
type ScheduleTemplate struct {
	ID             int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	AcademicYearID int64     `gorm:"column:academic_year_id;not null" json:"academic_year_id"`
	Semester       int16     `gorm:"column:semester;not null" json:"semester"`
	DayOfWeek      int16     `gorm:"column:day_of_week;not null" json:"day_of_week"`
	StartTime      string    `gorm:"column:start_time;type:time;not null" json:"start_time"`
	EndTime        string    `gorm:"column:end_time;type:time;not null" json:"end_time"`
	ClassID        int64     `gorm:"column:class_id;not null" json:"class_id"`
	SubjectID      int64     `gorm:"column:subject_id;not null" json:"subject_id"`
	TeacherID      int64     `gorm:"column:teacher_id;not null" json:"teacher_id"`
	IsActive       bool      `gorm:"column:is_active;not null;default:true" json:"is_active"`
	UpdatedAt      time.Time `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`

	AcademicYear *AcademicYear `gorm:"foreignKey:AcademicYearID;references:ID" json:"academic_year,omitempty"`
	Class        *Class        `gorm:"foreignKey:ClassID;references:ID" json:"class,omitempty"`
	Subject      *Subject      `gorm:"foreignKey:SubjectID;references:ID" json:"subject,omitempty"`
	Teacher      *Teacher      `gorm:"foreignKey:TeacherID;references:ID" json:"teacher,omitempty"`
}

// TableName memetakan ScheduleTemplate ke tabel "schedule_templates".
func (ScheduleTemplate) TableName() string {
	return "schedule_templates"
}
