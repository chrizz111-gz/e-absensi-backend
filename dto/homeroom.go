package dto

import "time"

// =============================================================================
// EPIC 9 — Homeroom Management (Wali Kelas, Anggota Kelas, & Siswa Inti)
// =============================================================================

// AssignWaliKelasRequest adalah payload PATCH /api/v1/classes/:id/wali-kelas (F9.1).
// Kirim wali_kelas_user_id = null untuk melepas Wali Kelas dari kelas tersebut.
type AssignWaliKelasRequest struct {
	WaliKelasUserID *int64     `json:"wali_kelas_user_id"`
	UpdatedAt       *time.Time `json:"updated_at" binding:"required"`
}

// HomeroomOverviewItem adalah satu baris monitoring Wali Kelas pada GET /api/v1/classes/wali-kelas (F9.2).
type HomeroomOverviewItem struct {
	ClassID         int64                  `json:"class_id"`
	ClassName       string                 `json:"class_name"`
	GradeLevel      int16                  `json:"grade_level"`
	AcademicYearID  int64                  `json:"academic_year_id"`
	IsActive        bool                   `json:"is_active"`
	WaliKelasUserID *int64                 `json:"wali_kelas_user_id"`
	WaliKelas       *ClassWaliKelasSummary `json:"wali_kelas"`
	StudentCount    int64                  `json:"student_count"`
	SiswaIntiCount  int64                  `json:"siswa_inti_count"`
	UpdatedAt       time.Time              `json:"updated_at"`
}

// InviteStudentRequest adalah payload POST /api/v1/classes/:id/invite-student (F9.3).
type InviteStudentRequest struct {
	StudentID int64 `json:"student_id" binding:"required"`
}

// AssignSiswaIntiRequest adalah payload PATCH /api/v1/classes/:id/siswa-inti/:position (F9.4).
// Kirim student_id = null untuk mencabut jabatan Siswa Inti pada posisi tersebut.
type AssignSiswaIntiRequest struct {
	StudentID *int64 `json:"student_id"`
}

// ClassMemberItem adalah satu baris anggota kelas pada GET /api/v1/classes/:id/members (F9.5).
type ClassMemberItem struct {
	StudentID         int64   `json:"student_id"`
	UserID            int64   `json:"user_id"`
	Name              string  `json:"name"`
	Email             *string `json:"email,omitempty"`
	NISN              *string `json:"nisn,omitempty"`
	SiswaIntiPosition *string `json:"siswa_inti_position"`
	IsActive          bool    `json:"is_active"`
}

// ClassMembersResponse adalah payload GET /api/v1/classes/:id/members (F9.5).
type ClassMembersResponse struct {
	ClassID   int64                  `json:"class_id"`
	ClassName string                 `json:"class_name"`
	WaliKelas *ClassWaliKelasSummary `json:"wali_kelas"`
	Members   []ClassMemberItem      `json:"members"`
}
