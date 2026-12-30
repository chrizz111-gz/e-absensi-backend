package models

import "time"

// Semester konstanta nilai semester pada academic_years (1 atau 2).
const (
	Semester1 int16 = 1
	Semester2 int16 = 2
)

// AcademicYear merepresentasikan tahun ajaran dan semester aktif (Epic 3 F3.5).
// Partial unique index uq_academic_years_active menjamin maksimal 1 baris aktif.
type AcademicYear struct {
	ID        int64      `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Name      string     `gorm:"column:name;size:20;not null" json:"name"`
	Semester  int16      `gorm:"column:semester;not null" json:"semester"`
	StartDate          time.Time  `gorm:"column:start_date;type:date;not null" json:"start_date"`
	Semester2StartDate *time.Time `gorm:"column:semester_2_start_date;type:date" json:"semester_2_start_date,omitempty"`
	EndDate            *time.Time `gorm:"column:end_date;type:date" json:"end_date,omitempty"`
	IsActive  bool       `gorm:"column:is_active;not null;default:false" json:"is_active"`
	UpdatedAt time.Time  `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`
}

// TableName memetakan AcademicYear ke tabel "academic_years".
func (AcademicYear) TableName() string {
	return "academic_years"
}
