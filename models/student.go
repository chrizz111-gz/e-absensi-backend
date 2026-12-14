package models

import "time"

// Konstanta posisi Siswa Inti yang sah pada tabel students (031_students_siswa_inti_position.sql).
const (
	SiswaIntiKetuaKelas  = "ketua_kelas"
	SiswaIntiWakilKetua  = "wakil_ketua"
	SiswaIntiSekretaris1 = "sekretaris_1"
	SiswaIntiSekretaris2 = "sekretaris_2"
)

// Student merepresentasikan profil akademik siswa (Epic 3 F3.1 & Epic 9).
// NISN berada eksklusif di tabel students (VARCHAR(10) UNIQUE).
type Student struct {
	ID                int64      `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	UserID            int64      `gorm:"column:user_id;not null" json:"user_id"`
	NISN              string     `gorm:"column:nisn;size:10;not null" json:"nisn"`
	ClassID           *int64     `gorm:"column:class_id" json:"class_id"`
	SiswaIntiPosition *string    `gorm:"column:siswa_inti_position;size:30" json:"siswa_inti_position,omitempty"`
	ClassUnassignedAt *time.Time `gorm:"column:class_unassigned_at" json:"class_unassigned_at,omitempty"`
	UpdatedAt         time.Time  `gorm:"column:updated_at;not null;autoUpdateTime" json:"updated_at"`

	User  User   `gorm:"foreignKey:UserID;references:ID" json:"user"`
	Class *Class `gorm:"foreignKey:ClassID;references:ID" json:"class,omitempty"`
}

// TableName memetakan Student ke tabel "students".
func (Student) TableName() string {
	return "students"
}
