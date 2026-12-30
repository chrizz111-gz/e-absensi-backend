package models

import "time"

const (
	DispensationStatusDraft     = "draft"
	DispensationStatusDisetujui = "disetujui"
	DispensationStatusDitolak   = "ditolak"
)

// Dispensation merepresentasikan pengajuan dispensasi siswa satu hari per baris (migrasi 051).
type Dispensation struct {
	ID              int64      `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	StudentID       int64      `gorm:"column:student_id;not null" json:"student_id"`
	ClassID         int64      `gorm:"column:class_id;not null" json:"class_id"`
	Date            time.Time  `gorm:"column:date;type:date;not null" json:"date"`
	Reason          string     `gorm:"column:reason;type:varchar(500);not null" json:"reason"`
	EvidenceFileURL string     `gorm:"column:evidence_file_url;type:varchar(1000);not null" json:"evidence_file_url"`
	Status          string     `gorm:"column:status;type:varchar(12);not null;default:'draft'" json:"status"`
	ReviewedBy      *int64     `gorm:"column:reviewed_by" json:"reviewed_by"`
	ReviewedAt      *time.Time `gorm:"column:reviewed_at" json:"reviewed_at"`
	CreatedAt       time.Time  `gorm:"column:created_at;not null;autoCreateTime" json:"created_at"`
	UpdatedAt       time.Time  `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`

	Student  Student `gorm:"foreignKey:StudentID;references:ID" json:"student,omitempty"`
	Class    Class   `gorm:"foreignKey:ClassID;references:ID" json:"class,omitempty"`
	Reviewer *User   `gorm:"foreignKey:ReviewedBy;references:ID" json:"reviewer,omitempty"`
}

func (Dispensation) TableName() string {
	return "dispensations"
}
