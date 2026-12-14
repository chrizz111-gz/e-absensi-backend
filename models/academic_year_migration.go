package models

import (
	"encoding/json"
	"time"
)

const (
	MigrationTypeNextSemester   = "next_semester"
	MigrationTypeGradePromotion = "grade_promotion"
)

// AcademicYearMigration merepresentasikan log historis eksekusi migrasi
// semester atau kenaikan kelas (Epic 10 F10.1 & F10.4).
type AcademicYearMigration struct {
	ID                     int64           `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Type                   string          `gorm:"column:type;type:varchar(24);not null" json:"type"`
	FromAcademicYearID     int64           `gorm:"column:from_academic_year_id;not null" json:"from_academic_year_id"`
	ToAcademicYearID       *int64          `gorm:"column:to_academic_year_id" json:"to_academic_year_id"`
	PromotedStudentsCount  int             `gorm:"column:promoted_students_count;not null;default:0" json:"promoted_students_count"`
	GraduatedStudentsCount int             `gorm:"column:graduated_students_count;not null;default:0" json:"graduated_students_count"`
	CreatedClassesCount    int             `gorm:"column:created_classes_count;not null;default:0" json:"created_classes_count"`
	ExecutedByUserID       int64           `gorm:"column:executed_by_user_id;not null" json:"executed_by_user_id"`
	ExecutedAt             time.Time       `gorm:"column:executed_at;not null;autoCreateTime" json:"executed_at"`
	FromSemester           int16           `gorm:"column:from_semester;not null" json:"from_semester"`
	ToSemester             int16           `gorm:"column:to_semester;not null" json:"to_semester"`
	Notes                  json.RawMessage `gorm:"column:notes;type:jsonb" json:"notes,omitempty"`

	FromAcademicYear *AcademicYear `gorm:"foreignKey:FromAcademicYearID" json:"-"`
	ToAcademicYear   *AcademicYear `gorm:"foreignKey:ToAcademicYearID" json:"-"`
	ExecutedBy       *User         `gorm:"foreignKey:ExecutedByUserID" json:"-"`
}

func (AcademicYearMigration) TableName() string {
	return "academic_year_migrations"
}
