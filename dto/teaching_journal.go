package dto

import "time"

// =============================================================================
// EPIC 7 — Teaching Journal (Jurnal Mengajar)
// =============================================================================

// FillJournalRequest adalah payload POST /api/v1/schedules/:id/journal (F7.1).
type FillJournalRequest struct {
	Materi            string `json:"materi" binding:"required"`
	DeskripsiKegiatan string `json:"deskripsi_kegiatan" binding:"required"`
}

// UpdateJournalRequest adalah payload PATCH /api/v1/journals/:id (F7.1).
type UpdateJournalRequest struct {
	Materi            *string    `json:"materi"`
	DeskripsiKegiatan *string    `json:"deskripsi_kegiatan"`
	UpdatedAt         *time.Time `json:"updated_at" binding:"required"`
}

// CorrectJournalRequest adalah payload PATCH /api/v1/journals/:id/correct (F7.4 - khusus Admin).
type CorrectJournalRequest struct {
	Materi            string     `json:"materi" binding:"required"`
	DeskripsiKegiatan string     `json:"deskripsi_kegiatan" binding:"required"`
	CorrectionReason  string     `json:"correction_reason" binding:"required"`
	UpdatedAt         *time.Time `json:"updated_at" binding:"required"`
}

// AdminFillJournalRequest adalah payload POST /api/v1/schedules/:id/journal/admin-fill (F7.4).
type AdminFillJournalRequest struct {
	Materi            string `json:"materi" binding:"required"`
	DeskripsiKegiatan string `json:"deskripsi_kegiatan" binding:"required"`
	CorrectionReason  string `json:"correction_reason" binding:"required"`
}

// JournalResponse adalah representasi satu entri jurnal mengajar.
type JournalResponse struct {
	ID                int64             `json:"id"`
	ScheduleID        int64             `json:"schedule_id"`
	Materi            string            `json:"materi"`
	DeskripsiKegiatan string            `json:"deskripsi_kegiatan"`
	FilledAt          time.Time         `json:"filled_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
	FilledByTeacherID *int64            `json:"filled_by_teacher_id"`
	CorrectedByUserID *int64            `json:"corrected_by_user_id"`
	CorrectedAt       *time.Time        `json:"corrected_at"`
	CorrectionReason  *string           `json:"correction_reason"`
	StatusLabel       string            `json:"status_label,omitempty"`
	Schedule          *ScheduleResponse `json:"schedule,omitempty"`
}

// JournalRecapItem merepresentasikan satu baris jadwal (LEFT JOIN teaching_journals)
// pada rekap F7.2 & F7.3. StatusLabel diisi virtual: "Belum Diisi" (hari ini) atau
// "Tidak Mengisi Jurnal" (hari lampau tanpa jurnal); jurnal terisi memakai "Terisi"
// melalui Journal.StatusLabel.
type JournalRecapItem struct {
	ScheduleID        int64                   `json:"schedule_id"`
	Date              string                  `json:"date"`
	StartTime         string                  `json:"start_time"`
	EndTime           string                  `json:"end_time"`
	Type              string                  `json:"type"`
	ActivityName      *string                 `json:"activity_name"`
	Class             *ScheduleClassSummary   `json:"class,omitempty"`
	Subject           *ScheduleSubjectSummary `json:"subject,omitempty"`
	Teacher           *ScheduleTeacherSummary `json:"teacher,omitempty"`
	SubstituteTeacher *ScheduleTeacherSummary `json:"substitute_teacher,omitempty"`
	IsSubstitute      bool                    `json:"is_substitute"`
	IsReadOnly        bool                    `json:"is_read_only"`
	IsFilled          bool                    `json:"is_filled"`
	StatusLabel       *string                 `json:"status_label,omitempty"`
	Journal           *JournalResponse        `json:"journal"`
}

// JournalListFilter adalah parameter query untuk GET /journals & GET /journals/export (F7.2-F7.3).
type JournalListFilter struct {
	Page      int
	Limit     int
	DateFrom  string
	DateTo    string
	TeacherID *int64
	ClassID   *int64
	SubjectID *int64
	IsFilled  *bool
}

// JournalSummaryStats adalah statistik kelengkapan pengisian jurnal (F7.3).
type JournalSummaryStats struct {
	TotalSchedules        int64   `json:"total_schedules"`
	TotalFilled           int64   `json:"total_filled"`
	TotalUnfilled         int64   `json:"total_unfilled"`
	CompletionRatePercent float64 `json:"completion_rate_percent"`
}

// JournalListResponse adalah hasil berhalaman GET /api/v1/journals (F7.2-F7.3).
type JournalListResponse struct {
	Items    []JournalRecapItem  `json:"items"`
	Summary  JournalSummaryStats `json:"summary"`
	DateFrom string              `json:"date_from"`
	DateTo   string              `json:"date_to"`
	Meta     PaginationResponse  `json:"meta"`
}
