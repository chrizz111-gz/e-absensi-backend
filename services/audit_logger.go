package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"e-absensi-backend/models"
	"e-absensi-backend/utils"
)

// Kode target_type kanonik (dipakai untuk membentuk epic_source & target_description).
const (
	TargetTypeUser               = "USER"
	TargetTypeStudent            = "STUDENT"
	TargetTypeTeacher            = "TEACHER"
	TargetTypeClass              = "CLASS"
	TargetTypeSubject            = "SUBJECT"
	TargetTypeAcademicYear       = "ACADEMIC_YEAR"
	TargetTypeSchedule           = "SCHEDULE"
	TargetTypeScheduleTemplate   = "SCHEDULE_TEMPLATE"
	TargetTypeSchoolHoliday      = "SCHOOL_HOLIDAY"
	TargetTypeSchoolActivity     = "SCHOOL_ACTIVITY"
	TargetTypeTeacherAttendance  = "TEACHER_ATTENDANCE"
	TargetTypeStudentAttendance  = "STUDENT_ATTENDANCE"
	TargetTypeLeaveRequest       = "LEAVE_REQUEST"
	TargetTypePermissionLetter   = "PERMISSION_LETTER"
	TargetTypeDispensation       = "DISPENSATION"
	TargetTypeAlphaWarning       = "ALPHA_WARNING"
	TargetTypeTeachingJournal    = "TEACHING_JOURNAL"
	TargetTypeJournalReminder    = "JOURNAL_REMINDER"
	TargetTypeActivityAttendance = "ACTIVITY_ATTENDANCE"
)

// Kategori epic_source kanonik pada ck_activity_logs_epic_source (044_epic13_activity_logs.sql).
const (
	EpicSourceAkunRole      = "akun_role"
	EpicSourceDataMaster    = "data_master"
	EpicSourceJadwal        = "jadwal_kegiatan"
	EpicSourceAbsensiSiswa  = "absensi_siswa"
	EpicSourceKehadiranGuru = "kehadiran_guru"
	EpicSourceJurnal        = "jurnal_mengajar"
	EpicSourceAbsensiKeg    = "absensi_kegiatan"
	EpicSourceKelasWali     = "kelas_wali_kelas"
	EpicSourceRekapExport   = "rekap_export"
	EpicSourceNotifikasi    = "notifikasi"
)

// Kode event kanonik Epic 2 hingga Epic 9 pada tabel activity_logs.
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
	ActionScheduleBulkDeleted         = "SCHEDULE_BULK_DELETED"
	ActionScheduleTemplateImported    = "SCHEDULE_TEMPLATE_IMPORTED"
	ActionScheduleTemplateCreated     = "SCHEDULE_TEMPLATE_CREATED"
	ActionScheduleTemplateUpdated     = "SCHEDULE_TEMPLATE_UPDATED"
	ActionScheduleTemplateDeleted     = "SCHEDULE_TEMPLATE_DELETED"
	ActionSchoolHolidayCreated        = "SCHOOL_HOLIDAY_CREATED"
	ActionSchoolHolidayUpdated        = "SCHOOL_HOLIDAY_UPDATED"
	ActionSchoolHolidayDeleted        = "SCHOOL_HOLIDAY_DELETED"
	ActionSchoolHolidaySynced         = "SCHOOL_HOLIDAY_SYNCED"
	ActionSchoolActivityCreated       = "SCHOOL_ACTIVITY_CREATED"
	ActionSchoolActivityUpdated       = "SCHOOL_ACTIVITY_UPDATED"
	ActionSchoolActivityDeleted       = "SCHOOL_ACTIVITY_DELETED"

	// Epic 5
	ActionAttendanceRecorded       = "ATTENDANCE_RECORDED"
	ActionAttendanceUpdated        = "ATTENDANCE_UPDATED"
	ActionAttendanceExported       = "ATTENDANCE_EXPORTED"
	ActionLeaveRequestSubmitted    = "LEAVE_REQUEST_SUBMITTED"
	ActionLeaveRequestApproved     = "LEAVE_REQUEST_APPROVED"
	ActionLeaveRequestRejected     = "LEAVE_REQUEST_REJECTED"
	ActionDispensationSubmitted    = "DISPENSATION_SUBMITTED"
	ActionDispensationApproved     = "DISPENSATION_APPROVED"
	ActionDispensationRejected     = "DISPENSATION_REJECTED"
	ActionPermissionLetterUploaded = "PERMISSION_LETTER_UPLOADED"
	ActionAlphaWarningTriggered    = "ALPHA_WARNING_TRIGGERED"

	// Epic 6
	ActionTeacherAttendanceQRGenerated  = "TEACHER_QR_GENERATED"
	ActionTeacherAttendanceConfirmed    = "TEACHER_ATTENDANCE_CONFIRMED"
	ActionTeacherAttendanceMarkedAbsent = "TEACHER_ATTENDANCE_MARKED_ABSENT"
	ActionTeacherAttendanceAnnotated    = "TEACHER_ATTENDANCE_ANNOTATED"
	ActionTeacherAttendanceCorrected    = "TEACHER_ATTENDANCE_CORRECTED"

	// Epic 7
	ActionJournalCreated           = "JOURNAL_CREATED"
	ActionJournalFilled            = "JOURNAL_FILLED"
	ActionJournalUpdated           = "JOURNAL_UPDATED"
	ActionJournalCorrected         = "JOURNAL_CORRECTED"
	ActionJournalAdminFilled       = "JOURNAL_ADMIN_FILLED"
	ActionJournalExported          = "JOURNAL_EXPORTED"
	ActionJournalReminderTriggered = "JOURNAL_REMINDER_TRIGGERED"

	// Epic 8
	ActionActivityAttendanceFilled     = "ACTIVITY_ATTENDANCE_FILLED"
	ActionActivityAttendanceUpdated    = "ACTIVITY_ATTENDANCE_UPDATED"
	ActionActivityAttendanceAutoFilled = "ACTIVITY_ATTENDANCE_AUTO_FILLED"
	ActionActivityAttendanceCorrected  = "ACTIVITY_ATTENDANCE_CORRECTED"
	ActionActivityAttendanceExported   = "ACTIVITY_ATTENDANCE_EXPORTED"

	// Epic 9
	ActionWaliKelasAssigned  = "WALI_KELAS_ASSIGNED"
	ActionWaliKelasChanged   = "WALI_KELAS_CHANGED"
	ActionWaliKelasRemoved   = "WALI_KELAS_REMOVED"
	ActionClassMemberInvited = "STUDENT_INVITED_TO_CLASS"
	ActionSiswaIntiAssigned  = "SISWA_INTI_ASSIGNED"
	ActionSiswaIntiRevoked   = "SISWA_INTI_REVOKED"

	// Epic 10
	ActionAcademicYearMigrated     = "ACADEMIC_YEAR_MIGRATED"
	ActionStudentDeactivatedNoCls  = "STUDENT_DEACTIVATED_NO_CLASS"
	ActionStudentArchived          = "STUDENT_ARCHIVED"

	// Epic 11 & 12
	ActionReportExportRequested = "REPORT_EXPORT_REQUESTED"
	ActionReportExportCompleted = "REPORT_EXPORT_COMPLETED"
	ActionReportExportFailed    = "REPORT_EXPORT_FAILED"
	ActionNotificationBatchSent = "NOTIFICATION_BATCH_SENT"
)

// AuditEvent adalah satu baris log aktivitas yang ditulis di transaksi yang
// sama dengan operasi CUD pada tabel activity_logs (Revisi 6).
type AuditEvent struct {
	ActorID           int64
	IsSystemActor     bool
	ActorNameSnapshot string
	ActorRoleSnapshot string
	TargetType        string
	TargetID          int64
	TargetDescription string
	Action            string
	EpicSource        string
	Snapshot          []byte
	IdempotencyKey    string
}

// ActivityLogRecord adalah representasi baris activity_logs untuk endpoint GET /activity-logs.
type ActivityLogRecord struct {
	ID                int64           `gorm:"column:id" json:"id"`
	ActorUserID       *int64          `gorm:"column:actor_user_id" json:"actor_user_id"`
	CreatedAt         time.Time       `gorm:"column:created_at" json:"created_at"`
	EventCode         string          `gorm:"column:event_code" json:"event_code"`
	EpicSource        string          `gorm:"column:epic_source" json:"epic_source"`
	IsSystemActor     bool            `gorm:"column:is_system_actor" json:"is_system_actor"`
	ActorNameSnapshot string          `gorm:"column:actor_name_snapshot" json:"actor_name_snapshot"`
	ActorRoleSnapshot *string         `gorm:"column:actor_role_snapshot" json:"actor_role_snapshot"`
	TargetDescription string          `gorm:"column:target_description" json:"target_description"`
	Payload           json.RawMessage `gorm:"column:payload" json:"payload,omitempty"`
	IdempotencyKey    string          `gorm:"column:idempotency_key" json:"idempotency_key"`
}

// AuditLogger menulis event audit. Implementasi menerima transaksi supaya
// operasi CUD dan log-nya commit/rollback bersama.
type AuditLogger interface {
	LogTx(ctx context.Context, tx *gorm.DB, event AuditEvent) error
}

type gormAuditLogger struct{}

// NewAuditLogger membuat logger activity_logs berbasis GORM (skema Revisi 6).
func NewAuditLogger() AuditLogger {
	return gormAuditLogger{}
}

// LogTx menulis event ke activity_logs memakai transaksi yang diberikan.
func (gormAuditLogger) LogTx(ctx context.Context, tx *gorm.DB, event AuditEvent) error {
	if tx == nil {
		return errors.New("audit logger: transaksi nil")
	}

	isSystem := event.IsSystemActor || event.ActorID <= 0
	var actorUserID interface{}
	var actorName string
	var actorRole interface{}

	if isSystem {
		actorUserID = nil
		actorName = "Sistem"
		actorRole = nil
	} else {
		actorUserID = event.ActorID
		actorName = strings.TrimSpace(event.ActorNameSnapshot)
		roleSnap := strings.TrimSpace(event.ActorRoleSnapshot)
		if actorName == "" {
			var uName string
			_ = tx.WithContext(ctx).Raw("SELECT name FROM users WHERE id = ?", event.ActorID).Scan(&uName).Error
			actorName = strings.TrimSpace(uName)
			if actorName == "" {
				actorName = fmt.Sprintf("User#%d", event.ActorID)
			}
		}
		if roleSnap == "" {
			var roleNames []string
			_ = tx.WithContext(ctx).Raw(`
				SELECT r.name
				FROM user_roles ur
				JOIN roles r ON r.id = ur.role_id
				WHERE ur.user_id = ?
				ORDER BY r.id
			`, event.ActorID).Scan(&roleNames).Error
			if len(roleNames) > 0 {
				roleSnap = strings.Join(roleNames, ", ")
			}
		}
		if roleSnap != "" {
			if len(roleSnap) > 150 {
				roleSnap = roleSnap[:150]
			}
			actorRole = roleSnap
		}
	}

	if len(actorName) > 150 {
		actorName = actorName[:150]
	}

	epicSource := strings.TrimSpace(event.EpicSource)
	if epicSource == "" {
		epicSource = inferEpicSource(event.Action, event.TargetType)
	}

	targetDesc := strings.TrimSpace(event.TargetDescription)
	if targetDesc == "" {
		if event.TargetType != "" && event.TargetID > 0 {
			targetDesc = fmt.Sprintf("%s#%d", event.TargetType, event.TargetID)
		} else if event.TargetType != "" {
			targetDesc = event.TargetType
		} else {
			targetDesc = event.Action
		}
	}
	if len(targetDesc) > 255 {
		targetDesc = targetDesc[:255]
	}

	idempotencyKey := strings.TrimSpace(event.IdempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey = fmt.Sprintf("%s:%d:%s", event.Action, event.TargetID, uuid.NewString())
	}
	if len(idempotencyKey) > 200 {
		idempotencyKey = idempotencyKey[:200]
	}

	var payload interface{}
	if len(event.Snapshot) > 0 {
		payload = string(event.Snapshot)
	}

	return tx.WithContext(ctx).Exec(`
		INSERT INTO activity_logs (
			actor_user_id, event_code, epic_source, is_system_actor,
			actor_name_snapshot, actor_role_snapshot, target_description,
			payload, idempotency_key
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?)
		ON CONFLICT (idempotency_key) DO NOTHING
	`, actorUserID, event.Action, epicSource, isSystem, actorName, actorRole, targetDesc, payload, idempotencyKey).Error
}

func inferEpicSource(action, targetType string) string {
	switch {
	case strings.Contains(action, "EXPORT"):
		return EpicSourceRekapExport
	case strings.HasPrefix(action, "ACCOUNT_") || strings.HasPrefix(action, "ROLE_"):
		return EpicSourceAkunRole
	case strings.HasPrefix(action, "ACADEMIC_YEAR_") || strings.HasPrefix(action, "SUBJECT_") ||
		strings.HasPrefix(action, "CLASS_CREATED") || strings.HasPrefix(action, "CLASS_UPDATED") || strings.HasPrefix(action, "CLASS_DELETED") ||
		strings.HasPrefix(action, "TEACHER_CREATED") || strings.HasPrefix(action, "TEACHER_UPDATED") ||
		strings.HasPrefix(action, "STUDENT_"):
		return EpicSourceDataMaster
	case strings.HasPrefix(action, "SCHEDULE_") || strings.HasPrefix(action, "SCHOOL_HOLIDAY_") || strings.HasPrefix(action, "SCHOOL_ACTIVITY_"):
		return EpicSourceJadwal
	case strings.HasPrefix(action, "TEACHER_ATTENDANCE_"):
		return EpicSourceKehadiranGuru
	case strings.HasPrefix(action, "JOURNAL_"):
		return EpicSourceJurnal
	case strings.HasPrefix(action, "ACTIVITY_ATTENDANCE_"):
		return EpicSourceAbsensiKeg
	case strings.HasPrefix(action, "WALI_KELAS_") || strings.HasPrefix(action, "CLASS_MEMBER_") || strings.HasPrefix(action, "SISWA_INTI_"):
		return EpicSourceKelasWali
	case strings.HasPrefix(action, "ATTENDANCE_") || strings.HasPrefix(action, "LEAVE_REQUEST_") ||
		strings.HasPrefix(action, "PERMISSION_LETTER_") || strings.HasPrefix(action, "ALPHA_"):
		return EpicSourceAbsensiSiswa
	}
	switch targetType {
	case TargetTypeUser:
		return EpicSourceAkunRole
	case TargetTypeSchedule, TargetTypeScheduleTemplate, TargetTypeSchoolHoliday, TargetTypeSchoolActivity:
		return EpicSourceJadwal
	case TargetTypeTeacherAttendance:
		return EpicSourceKehadiranGuru
	case TargetTypeTeachingJournal, TargetTypeJournalReminder:
		return EpicSourceJurnal
	case TargetTypeActivityAttendance:
		return EpicSourceAbsensiKeg
	case TargetTypeStudentAttendance, TargetTypeLeaveRequest, TargetTypePermissionLetter, TargetTypeAlphaWarning:
		return EpicSourceAbsensiSiswa
	default:
		return EpicSourceDataMaster
	}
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

// GetActivityLogByID mengambil satu detail log aktivitas atau mengembalikan 404 LOG_NOT_FOUND.
func GetActivityLogByID(ctx context.Context, db *gorm.DB, id int64) (*ActivityLogRecord, error) {
	var rec ActivityLogRecord
	err := db.WithContext(ctx).Table("activity_logs").Where("id = ?", id).First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, utils.ErrLogNotFound
	}
	if err != nil {
		return nil, utils.ErrInternal
	}
	return &rec, nil
}

// ListActivityLogs mengambil daftar log aktivitas berhalaman untuk endpoint GET /activity-logs.
func ListActivityLogs(ctx context.Context, db *gorm.DB, page, limit int, epicSource, eventCode string) ([]ActivityLogRecord, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 25
	}
	q := db.WithContext(ctx).Table("activity_logs")
	if strings.TrimSpace(epicSource) != "" {
		q = q.Where("epic_source = ?", strings.TrimSpace(epicSource))
	}
	if strings.TrimSpace(eventCode) != "" {
		q = q.Where("event_code = ?", strings.TrimSpace(eventCode))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, utils.ErrInternal
	}
	var items []ActivityLogRecord
	offset := (page - 1) * limit
	if err := q.Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&items).Error; err != nil {
		return nil, 0, utils.ErrInternal
	}
	return items, total, nil
}

// marshalAuditSnapshot membungkus nilai apa pun menjadi JSON untuk snapshot log.
func marshalAuditSnapshot(v interface{}) ([]byte, error) {
	return json.Marshal(v)
}

// auditUserSnapshotData membentuk data akun + role yang aman untuk audit.
func auditUserSnapshotData(user *models.User, roles []models.Role) map[string]interface{} {
	return map[string]interface{}{
		"id":                  user.ID,
		"name":                user.Name,
		"email":               user.Email,
		"is_active":           user.IsActive,
		"deactivation_reason": user.InactiveReason,
		"deactivated_at":      user.DeactivatedAt,
		"archived":            user.Archived,
		"archived_at":         user.ArchivedAt,
		"roles":               roleNameList(roles),
	}
}

func auditUserSnapshot(user *models.User, roles []models.Role) ([]byte, error) {
	return json.Marshal(auditUserSnapshotData(user, roles))
}

func auditUserUpdateSnapshot(before, after map[string]interface{}) ([]byte, error) {
	return json.Marshal(map[string]interface{}{
		"before": before,
		"after":  after,
	})
}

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

func diffAddedRoleNames(before, after []models.Role) []string {
	added, _ := diffRoleNames(before, after)
	return added
}

func diffRemovedRoleNames(before, after []models.Role) []string {
	_, removed := diffRoleNames(before, after)
	return removed
}
