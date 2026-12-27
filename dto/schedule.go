package dto

import "time"

// =============================================================================
// EPIC 4 — Schedule Management
// =============================================================================

// ScheduleListFilter adalah parameter tervalidasi untuk GET /schedules.
type ScheduleListFilter struct {
	Page      int
	Limit     int
	DateFrom  string
	DateTo    string
	ClassID   *int64
	TeacherID *int64
	SubjectID *int64
	Type      string
}

// ScheduleClassSummary adalah ringkasan kelas pada jadwal.
type ScheduleClassSummary struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	GradeLevel int16  `json:"grade_level"`
	IsActive   bool   `json:"is_active"`
}

// ScheduleSubjectSummary adalah ringkasan mata pelajaran pada jadwal.
type ScheduleSubjectSummary struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsActive bool   `json:"is_active"`
}

// ScheduleTeacherSummary adalah ringkasan guru pengampu pada jadwal.
type ScheduleTeacherSummary struct {
	ID       int64  `json:"id"`
	UserID   int64  `json:"user_id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	NIP      string `json:"nip"`
	IsActive bool   `json:"is_active"`
}

// ScheduleHolidaySummary adalah metadata hari libur aktif pada rentang jadwal.
type ScheduleHolidaySummary struct {
	ID     int64  `json:"id"`
	Date   string `json:"date"`
	Name   string `json:"name"`
	Source string `json:"source"`
}

// ScheduleActivitySummary adalah ringkasan kegiatan sekolah pada jadwal.
type ScheduleActivitySummary struct {
	ID        int64  `json:"id"`
	Date      string `json:"date"`
	Name      string `json:"name"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
}

// ScheduleResponse adalah representasi satu baris jadwal.
// subject_id dan teacher_id tetap dikembalikan juga saat type = kegiatan agar
// konversi kegiatan tidak kehilangan data pengampu.
type ScheduleResponse struct {
	ID               int64                    `json:"id"`
	Date             string                   `json:"date"`
	StartTime        string                   `json:"start_time"`
	EndTime          string                   `json:"end_time"`
	ClassID          int64                    `json:"class_id"`
	Class            *ScheduleClassSummary    `json:"class,omitempty"`
	SubjectID        int64                    `json:"subject_id"`
	Subject          *ScheduleSubjectSummary  `json:"subject,omitempty"`
	TeacherID        int64                    `json:"teacher_id"`
	Teacher          *ScheduleTeacherSummary  `json:"teacher,omitempty"`
	Type             string                   `json:"type"`
	TemplateID       *int64                   `json:"template_id,omitempty"`
	SchoolActivityID *int64                   `json:"school_activity_id,omitempty"`
	SchoolActivity   *ScheduleActivitySummary `json:"school_activity,omitempty"`
	ActivityName     *string                  `json:"activity_name,omitempty"`
	CreatedBy        *int64                   `json:"created_by,omitempty"`
	UpdatedAt        time.Time                `json:"updated_at"`
}

// ScheduleListResponse adalah payload daftar jadwal berhalaman.
type ScheduleListResponse struct {
	Items     []ScheduleResponse       `json:"items"`
	DateFrom  string                   `json:"date_from"`
	DateTo    string                   `json:"date_to"`
	IsHoliday bool                     `json:"is_holiday"`
	Holiday   *ScheduleHolidaySummary  `json:"holiday,omitempty"`
	Holidays  []ScheduleHolidaySummary `json:"holidays,omitempty"`
	Meta      PaginationResponse       `json:"meta"`
}

// -----------------------------------------------------------------------------
// Pola jadwal mingguan (schedule_templates)
// -----------------------------------------------------------------------------

// ScheduleTemplateListFilter adalah parameter GET /schedule-templates.
type ScheduleTemplateListFilter struct {
	Page           int
	Limit          int
	AcademicYearID *int64
	Semester       *int16
	ClassID        *int64
	TeacherID      *int64
	DayOfWeek      *int16
	IsActive       *bool
	Q              string
}

// ScheduleTemplateResponse adalah representasi satu pola jadwal mingguan.
type ScheduleTemplateResponse struct {
	ID             int64                   `json:"id"`
	AcademicYearID int64                   `json:"academic_year_id"`
	Semester       int16                   `json:"semester"`
	DayOfWeek      int16                   `json:"day_of_week"`
	DayName        string                  `json:"day_name"`
	StartTime      string                  `json:"start_time"`
	EndTime        string                  `json:"end_time"`
	ClassID        int64                   `json:"class_id"`
	Class          *ScheduleClassSummary   `json:"class,omitempty"`
	SubjectID      int64                   `json:"subject_id"`
	Subject        *ScheduleSubjectSummary `json:"subject,omitempty"`
	TeacherID      int64                   `json:"teacher_id"`
	Teacher        *ScheduleTeacherSummary `json:"teacher,omitempty"`
	IsActive       bool                    `json:"is_active"`
	UpdatedAt      time.Time               `json:"updated_at"`
}

// ScheduleTemplateListResponse adalah payload daftar pola mingguan.
type ScheduleTemplateListResponse struct {
	Items []ScheduleTemplateResponse `json:"items"`
	Meta  PaginationResponse         `json:"meta"`
}

// CreateScheduleTemplateRequest adalah payload POST /schedule-templates.
type CreateScheduleTemplateRequest struct {
	AcademicYearID    *int64  `json:"academic_year_id"`
	Semester          *int16  `json:"semester"`
	DayOfWeek         int16   `json:"day_of_week" binding:"required"`
	StartTime         string  `json:"start_time" binding:"required"`
	EndTime           string  `json:"end_time" binding:"required"`
	ClassID           int64   `json:"class_id" binding:"required"`
	SubjectID         int64   `json:"subject_id" binding:"required"`
	TeacherID         int64   `json:"teacher_id" binding:"required"`
	IsActive          *bool   `json:"is_active"`
	EffectiveFromDate *string `json:"effective_from_date"`
}

// UpdateScheduleTemplateRequest adalah payload PATCH /schedule-templates/:id.
type UpdateScheduleTemplateRequest struct {
	AcademicYearID    *int64     `json:"academic_year_id"`
	Semester          *int16     `json:"semester"`
	DayOfWeek         *int16     `json:"day_of_week"`
	StartTime         *string    `json:"start_time"`
	EndTime           *string    `json:"end_time"`
	ClassID           *int64     `json:"class_id"`
	SubjectID         *int64     `json:"subject_id"`
	TeacherID         *int64     `json:"teacher_id"`
	IsActive          *bool      `json:"is_active"`
	EffectiveFromDate *string    `json:"effective_from_date"`
	UpdatedAt         *time.Time `json:"updated_at" binding:"required"`
}

// ScheduleTemplateImportRowPreview adalah hasil validasi satu baris Excel.
type ScheduleTemplateImportRowPreview struct {
	RowNumber    int      `json:"row_number"`
	Day          string   `json:"day"`
	DayOfWeek    int16    `json:"day_of_week,omitempty"`
	Semester     int16    `json:"semester,omitempty"`
	StartTime    string   `json:"start_time"`
	EndTime      string   `json:"end_time"`
	ClassName    string   `json:"class_name"`
	SubjectCode  string   `json:"subject_code"`
	TeacherEmail string   `json:"teacher_email"`
	ClassID      int64    `json:"class_id,omitempty"`
	SubjectID    int64    `json:"subject_id,omitempty"`
	TeacherID    int64    `json:"teacher_id,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	Errors       []string `json:"errors,omitempty"`
}

// ScheduleTemplateImportPreviewResponse adalah hasil POST /schedule-templates/import/preview.
type ScheduleTemplateImportPreviewResponse struct {
	ImportToken      string                             `json:"import_token"`
	ExpiresAt        time.Time                          `json:"expires_at"`
	AcademicYearID   int64                              `json:"academic_year_id"`
	AcademicYearName string                             `json:"academic_year_name"`
	Semester         int16                              `json:"semester"`
	TotalRows        int                                `json:"total_rows"`
	ValidCount       int                                `json:"valid_count"`
	SkippedCount     int                                `json:"skipped_count"`
	ErrorCount       int                                `json:"error_count"`
	ValidRows        []ScheduleTemplateImportRowPreview `json:"valid_rows"`
	SkippedRows      []ScheduleTemplateImportRowPreview `json:"skipped_rows"`
	ErrorRows        []ScheduleTemplateImportRowPreview `json:"error_rows"`
}

// ScheduleTemplateImportConfirmRequest adalah payload POST /schedule-templates/import/confirm.
type ScheduleTemplateImportConfirmRequest struct {
	ImportToken       string  `json:"import_token" binding:"required"`
	EffectiveFromDate *string `json:"effective_from_date"`
}

// ScheduleTemplateImportConfirmResponse adalah hasil confirm import.
type ScheduleTemplateImportConfirmResponse struct {
	ImportedTemplates  int64  `json:"imported_templates"`
	SkippedTemplates   int64  `json:"skipped_templates"`
	GeneratedSchedules int64  `json:"generated_schedules"`
	EffectiveFromDate  string `json:"effective_from_date"`
}

// -----------------------------------------------------------------------------
// Hari libur (school_holidays)
// -----------------------------------------------------------------------------

// SchoolHolidayListFilter adalah parameter GET /school-holidays.
type SchoolHolidayListFilter struct {
	Page     int
	Limit    int
	Year     *int
	Month    *int
	Source   string
	IsActive *bool
	Q        string
	DateFrom string
	DateTo   string
}

// SchoolHolidayResponse adalah representasi satu hari libur.
type SchoolHolidayResponse struct {
	ID        int64     `json:"id"`
	Date      string    `json:"date"`
	Name      string    `json:"name"`
	Source    string    `json:"source"`
	IsActive  bool      `json:"is_active"`
	CreatedBy *int64    `json:"created_by,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SchoolHolidayListResponse adalah payload daftar hari libur.
type SchoolHolidayListResponse struct {
	Items []SchoolHolidayResponse `json:"items"`
	Meta  PaginationResponse      `json:"meta"`
}

// CreateSchoolHolidayRequest adalah payload POST /school-holidays.
type CreateSchoolHolidayRequest struct {
	Date     string `json:"date" binding:"required"`
	Name     string `json:"name" binding:"required"`
	Source   string `json:"source" binding:"required"`
	IsActive *bool  `json:"is_active"`
}

// UpdateSchoolHolidayRequest adalah payload PATCH /school-holidays/:id.
type UpdateSchoolHolidayRequest struct {
	Date      *string    `json:"date"`
	Name      *string    `json:"name"`
	Source    *string    `json:"source"`
	IsActive  *bool      `json:"is_active"`
	UpdatedAt *time.Time `json:"updated_at" binding:"required"`
}

// NationalHolidayItem adalah satu item kalender libur nasional.
type NationalHolidayItem struct {
	Date string `json:"date"`
	Name string `json:"name"`
}

// SyncNationalHolidaysRequest adalah payload POST /school-holidays/sync-national.
// Items boleh diisi untuk mode offline/manual; jika kosong service mengambil
// kalender nasional dari URL yang dikonfigurasi.
type SyncNationalHolidaysRequest struct {
	Year  *int                  `json:"year"`
	Items []NationalHolidayItem `json:"items"`
}

// SyncNationalHolidaysResponse adalah hasil sinkronisasi libur nasional.
type SyncNationalHolidaysResponse struct {
	Year             int   `json:"year"`
	FetchedCount     int   `json:"fetched_count"`
	CreatedCount     int   `json:"created_count"`
	UpdatedCount     int   `json:"updated_count"`
	SchedulesRemoved int64 `json:"schedules_removed"`
}

// -----------------------------------------------------------------------------
// Kegiatan sekolah (school_activities)
// -----------------------------------------------------------------------------

// SchoolActivityListFilter adalah parameter GET /school-activities.
type SchoolActivityListFilter struct {
	Page     int
	Limit    int
	DateFrom string
	DateTo   string
	ClassID  *int64
	Q        string
}

// SchoolActivityResponse adalah representasi satu kegiatan sekolah.
type SchoolActivityResponse struct {
	ID               int64                  `json:"id"`
	Date             string                 `json:"date"`
	Name             string                 `json:"name"`
	StartTime        string                 `json:"start_time"`
	EndTime          string                 `json:"end_time"`
	Source           string                 `json:"source,omitempty"`
	AttendanceStatus string                 `json:"attendance_status,omitempty"`
	CreatedBy        *int64                 `json:"created_by,omitempty"`
	UpdatedAt        time.Time              `json:"updated_at"`
	ClassIDs         []int64                `json:"class_ids"`
	Classes          []ScheduleClassSummary `json:"classes"`
}

// SchoolActivityListResponse adalah payload daftar kegiatan sekolah.
type SchoolActivityListResponse struct {
	Items    []SchoolActivityResponse `json:"items"`
	DateFrom string                   `json:"date_from"`
	DateTo   string                   `json:"date_to"`
	Meta     PaginationResponse       `json:"meta"`
}

// CreateSchoolActivityRequest adalah payload POST /school-activities.
type CreateSchoolActivityRequest struct {
	Date             string  `json:"date" binding:"required"`
	Name             string  `json:"name" binding:"required"`
	StartTime        string  `json:"start_time" binding:"required"`
	EndTime          string  `json:"end_time" binding:"required"`
	ClassIDs         []int64 `json:"class_ids"`
	AllActiveClasses bool    `json:"all_active_classes"`
}

// CreateSchoolActivityResponse adalah hasil pembuatan kegiatan sekolah.
type CreateSchoolActivityResponse struct {
	Activity           SchoolActivityResponse `json:"activity"`
	ConvertedSchedules int64                  `json:"converted_schedules"`
}

// DeleteSchoolActivityResponse adalah hasil pembatalan kegiatan sekolah.
type DeleteSchoolActivityResponse struct {
	ID                int64 `json:"id"`
	RevertedSchedules int64 `json:"reverted_schedules"`
}

// CreateSchoolActivityFromSchedulesRequest adalah payload POST /school-activities/from-schedules (F4.6 Jalur A).
type CreateSchoolActivityFromSchedulesRequest struct {
	ScheduleIDs []int64 `json:"schedule_ids" binding:"required,min=1"`
	Name        string  `json:"name" binding:"required"`
}

// UpdateSchoolActivityRequest adalah payload PATCH /school-activities/{id} (F4.6).
type UpdateSchoolActivityRequest struct {
	Name      *string    `json:"name"`
	StartTime *string    `json:"start_time"`
	EndTime   *string    `json:"end_time"`
	UpdatedAt *time.Time `json:"updated_at" binding:"required"`
}

// -----------------------------------------------------------------------------
// Jadwal harian
// -----------------------------------------------------------------------------

// ScheduleImportConfirmRequest lama dipertahankan agar referensi paket lain
// tidak rusak; endpoint baru memakai ScheduleTemplateImportConfirmRequest.
type ScheduleImportConfirmRequest struct {
	ImportToken string `json:"import_token" binding:"required"`
}

// UpdateScheduleRequest adalah payload PATCH /schedules/{id}.
type UpdateScheduleRequest struct {
	Date      *string    `json:"date"`
	StartTime *string    `json:"start_time"`
	EndTime   *string    `json:"end_time"`
	ClassID   *int64     `json:"class_id"`
	SubjectID *int64     `json:"subject_id"`
	TeacherID *int64     `json:"teacher_id"`
	UpdatedAt *time.Time `json:"updated_at" binding:"required"`
}

// BulkDeleteSchedulesByDateResponse adalah hasil DELETE /schedules/bulk-by-date.
type BulkDeleteSchedulesByDateResponse struct {
	Date         string `json:"date"`
	DeletedCount int64  `json:"deleted_count"`
	SkippedCount int64  `json:"skipped_count"`
}
