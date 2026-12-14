package models

import "time"

// SchoolActivity merepresentasikan kegiatan sekolah terpusat lintas kelas
// (Epic 4 F4.6). Tabel aktual tidak memiliki is_active.
type SchoolActivity struct {
	ID        int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Date      time.Time `gorm:"column:date;type:date;not null" json:"date"`
	Name      string    `gorm:"column:name;size:150;not null" json:"name"`
	StartTime string    `gorm:"column:start_time;type:time;not null" json:"start_time"`
	EndTime   string    `gorm:"column:end_time;type:time;not null" json:"end_time"`
	CreatedBy *int64    `gorm:"column:created_by" json:"created_by,omitempty"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`

	Classes []Class `gorm:"many2many:school_activity_classes;foreignKey:ID;joinForeignKey:school_activity_id;References:ID;joinReferences:class_id" json:"classes,omitempty"`
}

// TableName memetakan SchoolActivity ke tabel "school_activities".
func (SchoolActivity) TableName() string {
	return "school_activities"
}

// SchoolActivityClass adalah pivot kelas peserta kegiatan sekolah.
type SchoolActivityClass struct {
	SchoolActivityID int64 `gorm:"column:school_activity_id;primaryKey" json:"school_activity_id"`
	ClassID          int64 `gorm:"column:class_id;primaryKey" json:"class_id"`
}

// TableName memetakan SchoolActivityClass ke tabel "school_activity_classes".
func (SchoolActivityClass) TableName() string {
	return "school_activity_classes"
}
