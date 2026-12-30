package dto

import (
	"encoding/json"
	"time"
)

type MigrationAcademicYearSummary struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Semester int16  `json:"semester"`
}

type MigrationImpactSummary struct {
	PromotedStudentsCount     int `json:"promoted_students_count"`
	GraduatedStudentsCount    int `json:"graduated_students_count"`
	CreatedClassesCount       int `json:"created_classes_count"`
	DeactivatedOldClasses     int `json:"deactivated_old_classes_count"`
	RevokedWaliKelasRoles     int `json:"revoked_wali_kelas_roles_count"`
	ResetSiswaIntiCount       int `json:"reset_siswa_inti_count"`
	UnaffectedClasslessCount  int `json:"unaffected_classless_count"`
}

type MigrationClassMappingItem struct {
	OldClassID   int64  `json:"old_class_id"`
	OldClassName string `json:"old_class_name"`
	GradeLevel   int16  `json:"grade_level"`
	NewClassName string `json:"new_class_name"`
	Status       string `json:"status"` // "auto" | "manual_required" | "existing_target"
	StudentCount int    `json:"student_count"`
}

type MigrationPreviewResponse struct {
	MigrationType          string                       `json:"migration_type"`
	FromAcademicYear       MigrationAcademicYearSummary `json:"from_academic_year"`
	ToSemester             int16                        `json:"to_semester"`
	TargetAcademicYearName *string                      `json:"target_academic_year_name,omitempty"`
	RequiresManualYearName bool                         `json:"requires_manual_year_name"`
	CooldownWarning        bool                         `json:"cooldown_warning"`
	LastMigrationAt        *time.Time                   `json:"last_migration_at,omitempty"`
	DaysSinceLastMigration *int                         `json:"days_since_last_migration,omitempty"`
	Impact                 MigrationImpactSummary       `json:"impact"`
	ClassMappings          []MigrationClassMappingItem  `json:"class_mappings"`
}

type ClassNameOverrideRequest struct {
	OldClassID   int64  `json:"old_class_id" binding:"required"`
	NewClassName string `json:"new_class_name" binding:"required"`
}

type MigrationRunRequest struct {
	MigrationType           string                     `json:"migration_type" binding:"required"`
	FromAcademicYearID      int64                      `json:"from_academic_year_id" binding:"required"`
	NewAcademicYearName     string                     `json:"new_academic_year_name"`
	NewStartDate            string                     `json:"new_start_date"`
	NewSemester2StartDate   string                     `json:"new_semester_2_start_date"`
	NewEndDate              string                     `json:"new_end_date"`
	ClassNameOverrides      []ClassNameOverrideRequest `json:"class_name_overrides"`
	ConfirmCooldownOverride bool                       `json:"confirm_cooldown_override"`
}

type MigrationActorSummary struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type MigrationRecordResponse struct {
	ID                     int64                         `json:"id"`
	Type                   string                        `json:"type"`
	FromAcademicYear       MigrationAcademicYearSummary  `json:"from_academic_year"`
	ToAcademicYear         *MigrationAcademicYearSummary `json:"to_academic_year,omitempty"`
	FromSemester           int16                         `json:"from_semester"`
	ToSemester             int16                         `json:"to_semester"`
	PromotedStudentsCount  int                           `json:"promoted_students_count"`
	GraduatedStudentsCount int                           `json:"graduated_students_count"`
	CreatedClassesCount    int                           `json:"created_classes_count"`
	ExecutedBy             MigrationActorSummary         `json:"executed_by"`
	ExecutedAt             time.Time                     `json:"executed_at"`
	Notes                  json.RawMessage               `json:"notes,omitempty"`
	OperationalReminder    string                        `json:"operational_reminder,omitempty"`
}

type MigrationHistoryListResponse struct {
	Items []MigrationRecordResponse `json:"items"`
	Meta  PaginationResponse        `json:"meta"`
}
