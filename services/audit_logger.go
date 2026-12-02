package services

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/gorm"

	"e-absensi-backend/models"
)

// Kode target_type kanonik pada tabel activity_logs (009_activity_logs_target.sql).
const (
	TargetTypeUser              = "USER"
	TargetTypeStudent           = "STUDENT"
	TargetTypeTeacher           = "TEACHER"
	TargetTypeClass             = "CLASS"
	TargetTypeSubject           = "SUBJECT"
	TargetTypeAcademicYear      = "ACADEMIC_YEAR"
	TargetTypeSchedule          = "SCHEDULE"
	TargetTypeTeacherAttendance = "TEACHER_ATTENDANCE"
	TargetTypeStudentAttendance = "STUDENT_ATTENDANCE"
	TargetTypeLeaveRequest      = "LEAVE_REQUEST"
	TargetTypePermissionLetter  = "PERMISSION_LETTER"
	TargetTypeAlphaWarning      = "ALPHA_WARNING"
	TargetTypeTeachingJournal    = "TEACHING_JOURNAL"
	TargetTypeJournalReminder    = "JOURNAL_REMINDER"
	TargetTypeActivityAttendance = "ACTIVITY_ATTENDANCE"
)

// Kode event kanonik Epic 2 hingga Epic 6 pada tabel activity_logs.
const (
	// Epic 2
	ActionAccountCreated     = "ACCOUNT_CREATED"
	ActionAccountUpdated     = "ACCOUNT_UPDATED"
	ActionAccountDeactivated = "ACCOUNT_DEACTIVATED"
	ActionAccountActivated   = "ACCOUNT_ACTIVATED"
	ActionRoleAssigned       = "ROLE_ASSIGNED"
	ActionRoleRevoked        = "ROLE_REVOKED"
	ActionAccountDeleted     = "ACCOUNT_DELETED"
	ActionAccountArchived    = "ACCOUNT_ARCHIVED"

	// Epic 3
	ActionAcademicYearCreated = "ACADEMIC_YEAR_CREATED"
	ActionAcademicYearUpdated = "ACADEMIC_YEAR_UPDATED"
	ActionAcademicYearDeleted = "ACADEMIC_YEAR_DELETED"
	ActionSubjectCreated      = "SUBJECT_CREATED"
	ActionSubjectUpdated      = "SUBJECT_UPDATED"
	ActionSubjectDeleted      = "SUBJECT_DELETED"
	ActionClassCreated        = "CLASS_CREATED"
	ActionClassUpdated        = "CLASS_UPDATED"
	ActionClassDeleted        = "CLASS_DELETED"
	ActionTeacherCreated      = "TEACHER_CREATED"
	ActionTeacherUpdated      = "TEACHER_UPDATED"
	ActionStudentUpdated      = "STUDENT_UPDATED"

	// Epic 4
	ActionScheduleImported            = "SCHEDULE_IMPORTED"
	ActionScheduleUpdated             = "SCHEDULE_UPDATED"
	ActionScheduleConvertedToActivity = "SCHEDULE_CONVERTED_TO_ACTIVITY"
	ActionScheduleRevertedToLesson    = "SCHEDULE_REVERTED_TO_LESSON"
	ActionScheduleDeleted             = "SCHEDULE_DELETED"

	// Epic 5
	ActionAttendanceRecorded       = "ATTENDANCE_RECORDED"
	ActionAttendanceUpdated        = "ATTENDANCE_UPDATED"
	ActionAttendanceExported       = "ATTENDANCE_EXPORTED"
	ActionLeaveRequestSubmitted    = "LEAVE_REQUEST_SUBMITTED"
	ActionLeaveRequestApproved     = "LEAVE_REQUEST_APPROVED"
	ActionLeaveRequestRejected     = "LEAVE_REQUEST_REJECTED"
	ActionPermissionLetterUploaded = "PERMISSION_LETTER_UPLOADED"
	ActionAlphaWarningTriggered    = "ALPHA_WARNING_TRIGGERED"

	// Epic 6
	ActionTeacherAttendanceQRGenerated  = "TEACHER_ATTENDANCE_QR_GENERATED"
	ActionTeacherAttendanceConfirmed    = "TEACHER_ATTENDANCE_CONFIRMED"
	ActionTeacherAttendanceMarkedAbsent = "TEACHER_ATTENDANCE_MARKED_ABSENT"
	ActionTeacherAttendanceAnnotated    = "TEACHER_ATTENDANCE_ANNOTATED"
	ActionTeacherAttendanceCorrected    = "TEACHER_ATTENDANCE_CORRECTED"

	// Epic 7
	ActionJournalFilled            = "JOURNAL_FILLED"
	ActionJournalUpdated           = "JOURNAL_UPDATED"
	ActionJournalCorrected         = "JOURNAL_CORRECTED"
	ActionJournalExported          = "JOURNAL_EXPORTED"
	ActionJournalReminderTriggered = "JOURNAL_REMINDER_TRIGGERED"

	// Epic 8
	ActionActivityAttendanceFilled     = "ACTIVITY_ATTENDANCE_FILLED"
	ActionActivityAttendanceUpdated    = "ACTIVITY_ATTENDANCE_UPDATED"
	ActionActivityAttendanceAutoFilled = "ACTIVITY_ATTENDANCE_AUTO_FILLED"
	ActionActivityAttendanceCorrected  = "ACTIVITY_ATTENDANCE_CORRECTED"
	ActionActivityAttendanceExported   = "ACTIVITY_ATTENDANCE_EXPORTED"
)

// AuditEvent adalah satu baris log aktivitas yang ditulis di transaksi yang
// sama dengan operasi CUD. Snapshot wajib tidak memuat password_hash,
// google_id, token, atau OTP.
type AuditEvent struct {
	ActorID    int64
	TargetType string
	TargetID   int64
	Action     string
	Snapshot   []byte
}

// AuditLogger menulis event audit. Implementasi menerima transaksi supaya
// operasi CUD dan log-nya commit/rollback bersama.
type AuditLogger interface {
	LogTx(ctx context.Context, tx *gorm.DB, event AuditEvent) error
}

type gormAuditLogger struct{}

// NewAuditLogger membuat logger activity_logs berbasis GORM.
func NewAuditLogger() AuditLogger {
	return gormAuditLogger{}
}

// LogTx menulis event ke activity_logs memakai transaksi yang diberikan.
func (gormAuditLogger) LogTx(ctx context.Context, tx *gorm.DB, event AuditEvent) error {
	if tx == nil {
		return errors.New("audit logger: transaksi nil")
	}

	targetType := event.TargetType
	if targetType == "" {
		targetType = TargetTypeUser
	}

	var actorUserID interface{}
	if event.ActorID > 0 {
		actorUserID = event.ActorID
	}

	var targetUserID interface{}
	if targetType == TargetTypeUser && event.TargetID > 0 {
		targetUserID = event.TargetID
	}

	var targetID interface{}
	if event.TargetID > 0 {
		targetID = event.TargetID
	}

	var snapshot interface{}
	if len(event.Snapshot) > 0 {
		snapshot = string(event.Snapshot)
	}

	return tx.WithContext(ctx).Exec(`
		INSERT INTO activity_logs (actor_user_id, target_user_id, target_type, target_id, action, snapshot)
		VALUES (?, ?, ?, ?, ?, ?::jsonb)
	`, actorUserID, targetUserID, targetType, targetID, event.Action, snapshot).Error
}

type noopAuditLogger struct{}

// NewNoopAuditLogger membuat logger yang tidak menulis apa pun. Dipakai untuk
// unit test atau service yang tidak membutuhkan audit.
func NewNoopAuditLogger() AuditLogger {
	return noopAuditLogger{}
}

func (noopAuditLogger) LogTx(context.Context, *gorm.DB, AuditEvent) error {
	return nil
}

// marshalAuditSnapshot membungkus nilai apa pun menjadi JSON untuk snapshot log.
func marshalAuditSnapshot(v interface{}) ([]byte, error) {
	return json.Marshal(v)
}

// auditUserSnapshotData membentuk data akun + role yang aman untuk audit.
// Field sensitif (password_hash, google_id, token, OTP) sengaja tidak pernah
// dimasukkan.
func auditUserSnapshotData(user *models.User, roles []models.Role) map[string]interface{} {
	return map[string]interface{}{
		"id":              user.ID,
		"name":            user.Name,
		"email":           user.Email,
		"nisn":            user.NISN,
		"is_active":       user.IsActive,
		"inactive_reason": user.InactiveReason,
		"deactivated_at":  user.DeactivatedAt,
		"archived_at":     user.ArchivedAt,
		"roles":           roleNameList(roles),
	}
}

// auditUserSnapshot membentuk snapshot aman akun + role. Field sensitif
// (password_hash, google_id) sengaja tidak pernah dimasukkan.
func auditUserSnapshot(user *models.User, roles []models.Role) ([]byte, error) {
	return json.Marshal(auditUserSnapshotData(user, roles))
}

// auditUserUpdateSnapshot menyimpan nilai lama dan baru saat akun diperbarui.
func auditUserUpdateSnapshot(before, after map[string]interface{}) ([]byte, error) {
	return json.Marshal(map[string]interface{}{
		"before": before,
		"after":  after,
	})
}

// auditRolesSnapshot menyimpan role sebelum/sesudah penggantian role.
func auditRolesSnapshot(user *models.User, before, after []models.Role) ([]byte, error) {
	return json.Marshal(map[string]interface{}{
		"id":            user.ID,
		"name":          user.Name,
		"email":         user.Email,
		"roles_before":  roleNameList(before),
		"roles_after":   roleNameList(after),
		"roles_added":   diffAddedRoleNames(before, after),
		"roles_removed": diffRemovedRoleNames(before, after),
	})
}

// diffAddedRoleNames mengembalikan role yang ditambahkan.
func diffAddedRoleNames(before, after []models.Role) []string {
	added, _ := diffRoleNames(before, after)
	return added
}

// diffRemovedRoleNames mengembalikan role yang dicabut.
func diffRemovedRoleNames(before, after []models.Role) []string {
	_, removed := diffRoleNames(before, after)
	return removed
}
