package models

import "time"

// Konstanta source hari libur pada tabel school_holidays.
const (
	SchoolHolidaySourceNational = "nasional"
	SchoolHolidaySourceSchool   = "sekolah"
)

// SchoolHoliday merepresentasikan hari libur nasional/sekolah (Epic 4).
// Tabel aktual memakai source dan tidak memiliki academic_year_id/type.
type SchoolHoliday struct {
	ID        int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Date      time.Time `gorm:"column:date;type:date;not null" json:"date"`
	Name      string    `gorm:"column:name;size:150;not null" json:"name"`
	Source    string    `gorm:"column:source;size:10;not null" json:"source"`
	IsActive  bool      `gorm:"column:is_active;not null;default:true" json:"is_active"`
	CreatedBy *int64    `gorm:"column:created_by" json:"created_by,omitempty"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`
}

// TableName memetakan SchoolHoliday ke tabel "school_holidays".
func (SchoolHoliday) TableName() string {
	return "school_holidays"
}
