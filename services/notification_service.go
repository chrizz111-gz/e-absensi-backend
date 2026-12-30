package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/utils"
)

// NotificationDispatchItem adalah satu item notifikasi yang akan disisipkan secara idempoten.
type NotificationDispatchItem struct {
	UserID         int64
	Title          string
	Message        string
	LinkURL        *string
	Metadata       map[string]interface{}
	IdempotencyKey string
}

// NotificationService menangani Epic 12 (In-App Notification & Async Batch Dispatch).
type NotificationService struct {
	db    *gorm.DB
	audit AuditLogger
	now   func() time.Time
}

func NewNotificationService(db *gorm.DB, audit AuditLogger) *NotificationService {
	if audit == nil {
		audit = NewNoopAuditLogger()
	}
	return &NotificationService{
		db:    db,
		audit: audit,
		now:   time.Now,
	}
}

// List mengembalikan daftar notifikasi milik user login (F12.1).
func (s *NotificationService) List(ctx context.Context, userID int64, page, perPage int, unreadOnly bool) (*dto.NotificationListResponse, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 || perPage > 100 {
		perPage = 25
	}

	q := s.db.WithContext(ctx).Model(&models.Notification{}).Where("user_id = ?", userID)
	if unreadOnly {
		q = q.Where("is_read = false")
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, utils.ErrInternal
	}

	var rows []models.Notification
	if err := q.Order("created_at DESC").
		Offset((page - 1) * perPage).
		Limit(perPage).
		Find(&rows).Error; err != nil {
		return nil, utils.ErrInternal
	}

	items := make([]dto.NotificationItemResponse, 0, len(rows))
	for _, r := range rows {
		items = append(items, dto.NotificationItemResponse{
			ID:        r.ID,
			Type:      r.Type,
			Title:     r.Title,
			Message:   r.Message,
			LinkURL:   r.LinkURL,
			Metadata:  r.Metadata,
			IsRead:    r.IsRead,
			ReadAt:    r.ReadAt,
			CreatedAt: r.CreatedAt,
		})
	}
	return &dto.NotificationListResponse{
		Items: items,
		Pagination: dto.NotificationPagination{
			Page:    page,
			PerPage: perPage,
			Total:   total,
		},
	}, nil
}

// UnreadCount menghitung notifikasi yang belum dibaca milik user login (F12.1).
func (s *NotificationService) UnreadCount(ctx context.Context, userID int64) (*dto.NotificationUnreadCountResponse, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&models.Notification{}).
		Where("user_id = ? AND is_read = false", userID).
		Count(&count).Error; err != nil {
		return nil, utils.ErrInternal
	}
	return &dto.NotificationUnreadCountResponse{UnreadCount: count}, nil
}

// MarkRead menandai satu notifikasi sebagai sudah dibaca (F12.1).
func (s *NotificationService) MarkRead(ctx context.Context, userID int64, id string) (*dto.NotificationItemResponse, error) {
	var row models.Notification
	if err := s.db.WithContext(ctx).First(&row, "id = ?", strings.TrimSpace(id)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, utils.ErrNotificationNotFound
		}
		return nil, utils.ErrInternal
	}
	if row.UserID != userID {
		return nil, utils.ErrForbidden
	}

	now := s.now()
	if !row.IsRead {
		if err := s.db.WithContext(ctx).Model(&models.Notification{}).
			Where("id = ? AND user_id = ? AND is_read = false", row.ID, userID).
			Updates(map[string]interface{}{
				"is_read": true,
				"read_at": now,
			}).Error; err != nil {
			return nil, utils.ErrInternal
		}
		row.IsRead = true
		row.ReadAt = &now
	}

	return &dto.NotificationItemResponse{
		ID:        row.ID,
		Type:      row.Type,
		Title:     row.Title,
		Message:   row.Message,
		LinkURL:   row.LinkURL,
		Metadata:  row.Metadata,
		IsRead:    row.IsRead,
		ReadAt:    row.ReadAt,
		CreatedAt: row.CreatedAt,
	}, nil
}

// MarkAllRead menandai seluruh notifikasi user login sebagai sudah dibaca (F12.1).
func (s *NotificationService) MarkAllRead(ctx context.Context, userID int64) (int64, error) {
	now := s.now()
	res := s.db.WithContext(ctx).Model(&models.Notification{}).
		Where("user_id = ? AND is_read = false", userID).
		Updates(map[string]interface{}{
			"is_read": true,
			"read_at": now,
		})
	if res.Error != nil {
		return 0, utils.ErrInternal
	}
	return res.RowsAffected, nil
}

// DispatchBatchAsync mengirim batch notifikasi secara asinkron di background,
// menyisipkan secara idempoten, lalu mencatat 1 baris NOTIFICATION_BATCH_SENT.
func (s *NotificationService) DispatchBatchAsync(triggerEvent, notifType, targetScope string, items []NotificationDispatchItem) {
	if len(items) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = s.dispatchBatchSync(ctx, triggerEvent, notifType, targetScope, items)
	}()
}

func (s *NotificationService) dispatchBatchSync(ctx context.Context, triggerEvent, notifType, targetScope string, items []NotificationDispatchItem) error {
	now := s.now()
	records := make([]models.Notification, 0, len(items))
	seenKey := make(map[string]bool, len(items))

	for _, it := range items {
		if it.UserID <= 0 || it.IdempotencyKey == "" || seenKey[it.IdempotencyKey] {
			continue
		}
		seenKey[it.IdempotencyKey] = true
		var metaRaw json.RawMessage
		if it.Metadata != nil {
			b, _ := json.Marshal(it.Metadata)
			metaRaw = b
		}
		records = append(records, models.Notification{
			UserID:         it.UserID,
			Type:           notifType,
			Title:          it.Title,
			Message:        it.Message,
			LinkURL:        it.LinkURL,
			Metadata:       metaRaw,
			IdempotencyKey: it.IdempotencyKey,
			IsRead:         false,
			CreatedAt:      now,
		})
	}
	if len(records) == 0 {
		return nil
	}

	res := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "idempotency_key"}},
			DoNothing: true,
		}).
		CreateInBatches(&records, 200)
	if res.Error != nil {
		return res.Error
	}

	snap, _ := marshalAuditSnapshot(map[string]interface{}{
		"trigger_event":     triggerEvent,
		"notification_type": notifType,
		"recipient_count":   res.RowsAffected,
		"target_scope":      targetScope,
	})
	return s.audit.LogTx(ctx, s.db, AuditEvent{
		IsSystemActor:     true,
		TargetType:        "NOTIFICATION_BATCH",
		TargetDescription: targetScope,
		Action:            ActionNotificationBatchSent,
		EpicSource:        EpicSourceNotifikasi,
		Snapshot:          snap,
	})
}

// DeleteSchoolActivityNotificationsTx menghapus notifikasi SCHEDULE_TO_ACTIVITY terkait
// kegiatan yang dibatalkan/dihapus agar siswa tidak melihat notifikasi jadwal yang sudah hilang.
func (s *NotificationService) DeleteSchoolActivityNotificationsTx(tx *gorm.DB, activityID int64) error {
	prefix := fmt.Sprintf("schedule_to_activity:%d:%%", activityID)
	return tx.Where("type = ? AND idempotency_key LIKE ?", models.NotificationTypeScheduleToActivity, prefix).
		Delete(&models.Notification{}).Error
}

// NotifyJournalReminder memicu notifikasi F12.2 (pengingat jurnal).
func (s *NotificationService) NotifyJournalReminder(scheduleID, classID, subjectID, targetTeacherID, targetUserID int64, isSubstitute bool, subjectName, className string) {
	if targetUserID <= 0 {
		return
	}
	link := fmt.Sprintf("/teaching-journals/fill?schedule_id=%d", scheduleID)
	s.DispatchBatchAsync("JOURNAL_REMINDER_TRIGGERED", models.NotificationTypeJournalReminder, fmt.Sprintf("schedule:%d", scheduleID), []NotificationDispatchItem{{
		UserID:  targetUserID,
		Title:   "Pengingat Pengisian Jurnal Mengajar",
		Message: fmt.Sprintf("Jurnal mengajar %s (%s) belum diisi.", subjectName, className),
		LinkURL: &link,
		Metadata: map[string]interface{}{
			"schedule_id":       scheduleID,
			"class_id":          classID,
			"subject_id":        subjectID,
			"target_teacher_id": targetTeacherID,
			"is_substitute":     isSubstitute,
		},
		IdempotencyKey: fmt.Sprintf("journal_reminder:%d:%d", scheduleID, targetTeacherID),
	}})
}

// NotifyAlphaWarning memicu notifikasi F12.3 ke Wali Kelas saat siswa mencapai ambang Alpha 3/5/9.
func (s *NotificationService) NotifyAlphaWarning(studentID int64, studentName string, classID, waliKelasUserID, academicYearID int64, threshold int) {
	if waliKelasUserID <= 0 {
		return
	}
	link := fmt.Sprintf("/attendance/class/%d?student_id=%d", classID, studentID)
	s.DispatchBatchAsync("ALPHA_WARNING_TRIGGERED", models.NotificationTypeAlphaWarning, fmt.Sprintf("student:%d:threshold:%d", studentID, threshold), []NotificationDispatchItem{{
		UserID:  waliKelasUserID,
		Title:   fmt.Sprintf("Peringatan Dini Alpha (%d Hari)", threshold),
		Message: fmt.Sprintf("Siswa %s telah mencapai %d hari Alpha pada tahun ajaran aktif.", studentName, threshold),
		LinkURL: &link,
		Metadata: map[string]interface{}{
			"student_id":       studentID,
			"class_id":         classID,
			"academic_year_id": academicYearID,
			"threshold":        threshold,
		},
		IdempotencyKey: fmt.Sprintf("alpha_warning:%d:%d:%d", studentID, academicYearID, threshold),
	}})
}

// NotifyLeaveReviewed memicu notifikasi F12.7 ke siswa pengaju izin/sakit.
func (s *NotificationService) NotifyLeaveReviewed(leaveRequestID, studentUserID int64, dateStr, leaveType, decision string) {
	if studentUserID <= 0 {
		return
	}
	notifType := models.NotificationTypeLeaveRequestApproved
	title := "Pengajuan Izin/Sakit Disetujui"
	msg := fmt.Sprintf("Pengajuan %s Anda untuk tanggal %s telah disetujui Wali Kelas.", leaveType, dateStr)
	trigger := "LEAVE_REQUEST_APPROVED"
	key := fmt.Sprintf("leave_request_approved:%d", leaveRequestID)

	if decision == models.LeaveRequestStatusDitolak {
		notifType = models.NotificationTypeLeaveRequestRejected
		title = "Pengajuan Izin/Sakit Ditolak"
		msg = fmt.Sprintf("Pengajuan %s Anda untuk tanggal %s ditolak oleh Wali Kelas.", leaveType, dateStr)
		trigger = "LEAVE_REQUEST_REJECTED"
		key = fmt.Sprintf("leave_request_rejected:%d", leaveRequestID)
	}
	link := fmt.Sprintf("/leave-requests/my?leave_request_id=%d", leaveRequestID)
	s.DispatchBatchAsync(trigger, notifType, fmt.Sprintf("leave_request:%d", leaveRequestID), []NotificationDispatchItem{{
		UserID:  studentUserID,
		Title:   title,
		Message: msg,
		LinkURL: &link,
		Metadata: map[string]interface{}{
			"leave_request_id": leaveRequestID,
			"date":             dateStr,
			"leave_type":       leaveType,
			"decision":         decision,
		},
		IdempotencyKey: key,
	}})
}

// NotifyDispensationReviewed memicu notifikasi FP-11 (DISPENSATION_APPROVED / DISPENSATION_REJECTED).
func (s *NotificationService) NotifyDispensationReviewed(dispensationID, studentUserID int64, dateStr, reason, decision, note string) {
	if studentUserID <= 0 {
		return
	}
	notifType := models.NotificationTypeDispensationApproved
	title := "Pengajuan Dispensasi Disetujui"
	msg := fmt.Sprintf("Pengajuan dispensasi Anda pada tanggal %s (%s) telah disetujui Wali Kelas.", dateStr, reason)
	trigger := ActionDispensationApproved
	key := fmt.Sprintf("dispensation_approved:%d", dispensationID)

	if decision == models.DispensationStatusDitolak {
		notifType = models.NotificationTypeDispensationRejected
		title = "Pengajuan Dispensasi Ditolak"
		msg = fmt.Sprintf("Pengajuan dispensasi Anda pada tanggal %s (%s) ditolak oleh Wali Kelas.", dateStr, reason)
		if strings.TrimSpace(note) != "" {
			msg += fmt.Sprintf(" Catatan: %s", strings.TrimSpace(note))
		}
		trigger = ActionDispensationRejected
		key = fmt.Sprintf("dispensation_rejected:%d", dispensationID)
	}
	link := fmt.Sprintf("/dispensations/my?dispensation_id=%d", dispensationID)
	s.DispatchBatchAsync(trigger, notifType, fmt.Sprintf("dispensation:%d", dispensationID), []NotificationDispatchItem{{
		UserID:  studentUserID,
		Title:   title,
		Message: msg,
		LinkURL: &link,
		Metadata: map[string]interface{}{
			"dispensation_id": dispensationID,
			"date":            dateStr,
			"reason":          reason,
			"decision":        decision,
			"note":            strings.TrimSpace(note),
		},
		IdempotencyKey: key,
	}})
}

// NotifySchoolActivity memicu notifikasi F12.4 ke Siswa & Wali Kelas pada kelas peserta kegiatan.
func (s *NotificationService) NotifySchoolActivity(activityID int64, dateStr, activityName string, classIDs []int64, cancelled bool) {
	if len(classIDs) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		type recipient struct {
			UserID  int64
			ClassID int64
			RoleCtx string
		}
		var studentRows []struct {
			UserID  int64 `gorm:"column:user_id"`
			ClassID int64 `gorm:"column:class_id"`
		}
		_ = s.db.WithContext(ctx).Table("students s").
			Select("s.user_id, s.class_id").
			Joins("JOIN users u ON u.id = s.user_id").
			Where("s.class_id IN ? AND u.is_active = true", classIDs).
			Scan(&studentRows).Error

		var waliRows []struct {
			UserID  int64 `gorm:"column:wali_kelas_user_id"`
			ClassID int64 `gorm:"column:id"`
		}
		_ = s.db.WithContext(ctx).Table("classes").
			Select("id, wali_kelas_user_id").
			Where("id IN ? AND wali_kelas_user_id IS NOT NULL AND is_active = true", classIDs).
			Scan(&waliRows).Error

		seenUser := make(map[int64]bool)
		recips := make([]recipient, 0, len(studentRows)+len(waliRows))
		for _, w := range waliRows {
			if w.UserID > 0 && !seenUser[w.UserID] {
				seenUser[w.UserID] = true
				recips = append(recips, recipient{UserID: w.UserID, ClassID: w.ClassID, RoleCtx: "wali_kelas"})
			}
		}
		for _, st := range studentRows {
			if st.UserID > 0 && !seenUser[st.UserID] {
				seenUser[st.UserID] = true
				recips = append(recips, recipient{UserID: st.UserID, ClassID: st.ClassID, RoleCtx: "student"})
			}
		}
		if len(recips) == 0 {
			return
		}

		notifType := models.NotificationTypeScheduleToActivity
		trigger := "SCHOOL_ACTIVITY_CREATED"
		title := "Jadwal Kegiatan Sekolah"
		msg := fmt.Sprintf("Kegiatan sekolah \"%s\" dijadwalkan pada %s.", activityName, dateStr)
		link := fmt.Sprintf("/schedules?date=%s&activity_id=%d", dateStr, activityID)
		keyPrefix := "schedule_to_activity"
		if cancelled {
			notifType = models.NotificationTypeActivityCancelled
			trigger = "SCHOOL_ACTIVITY_CANCELLED"
			title = "Kegiatan Sekolah Dibatalkan"
			msg = fmt.Sprintf("Kegiatan sekolah \"%s\" pada %s telah dibatalkan.", activityName, dateStr)
			link = fmt.Sprintf("/schedules?date=%s", dateStr)
			keyPrefix = "activity_cancelled"
		}

		items := make([]NotificationDispatchItem, 0, len(recips))
		for _, r := range recips {
			l := link
			items = append(items, NotificationDispatchItem{
				UserID:  r.UserID,
				Title:   title,
				Message: msg,
				LinkURL: &l,
				Metadata: map[string]interface{}{
					"school_activity_id":     activityID,
					"date":                   dateStr,
					"class_id":               r.ClassID,
					"recipient_role_context": r.RoleCtx,
				},
				IdempotencyKey: fmt.Sprintf("%s:%d:%d", keyPrefix, activityID, r.UserID),
			})
		}
		scope := fmt.Sprintf("school_activity:%d (%d kelas: siswa + wali kelas)", activityID, len(classIDs))
		_ = s.dispatchBatchSync(ctx, trigger, notifType, scope, items)
	}()
}

// NotifyHomeroomEvent memicu notifikasi F12.5 (CLASS_INVITE, SISWA_INTI_ASSIGNED, SISWA_INTI_REVOKED).
func (s *NotificationService) NotifyHomeroomEvent(notifType string, classID int64, className string, studentID, studentUserID int64, position string) {
	if studentUserID <= 0 {
		return
	}
	link := "/my-class"
	ts := s.now().UnixNano()
	var title, msg, trigger, key string
	meta := map[string]interface{}{
		"class_id":   classID,
		"class_name": className,
	}

	switch notifType {
	case models.NotificationTypeClassInvite:
		trigger = ActionClassMemberInvited
		title = "Anda Ditambahkan ke Kelas"
		msg = fmt.Sprintf("Wali Kelas telah menambahkan Anda ke kelas %s.", className)
		key = fmt.Sprintf("class_invite:%d:%d:%d", classID, studentID, ts)
	case models.NotificationTypeSiswaIntiAssigned:
		trigger = ActionSiswaIntiAssigned
		title = "Penetapan Siswa Inti (Pengurus Kelas)"
		msg = fmt.Sprintf("Anda ditetapkan sebagai %s di kelas %s.", position, className)
		meta["position"] = position
		key = fmt.Sprintf("siswa_inti_assigned:%d:%d:%s:%d", classID, studentID, position, ts)
	case models.NotificationTypeSiswaIntiRevoked:
		trigger = ActionSiswaIntiRevoked
		title = "Pencabutan Posisi Siswa Inti"
		msg = fmt.Sprintf("Posisi %s Anda di kelas %s telah dicabut.", position, className)
		meta["previous_position"] = position
		key = fmt.Sprintf("siswa_inti_revoked:%d:%d:%d", classID, studentID, ts)
	default:
		return
	}

	s.DispatchBatchAsync(trigger, notifType, fmt.Sprintf("class:%d:student:%d", classID, studentID), []NotificationDispatchItem{{
		UserID:         studentUserID,
		Title:          title,
		Message:        msg,
		LinkURL:        &link,
		Metadata:       meta,
		IdempotencyKey: key,
	}})
}

// NotifyExportResult memicu notifikasi F12.6 (EXPORT_COMPLETED / EXPORT_FAILED).
func (s *NotificationService) NotifyExportResult(jobID, userID int64, scope, platformScope string, expiresAt *time.Time, errorCode string) {
	if userID <= 0 {
		return
	}
	if errorCode == "" {
		link := fmt.Sprintf("/api/v1/reports/export/%d/download", jobID)
		meta := map[string]interface{}{
			"job_id":         jobID,
			"scope":          scope,
			"platform_scope": platformScope,
		}
		if expiresAt != nil {
			meta["expires_at"] = expiresAt.UTC().Format(time.RFC3339)
		}
		s.DispatchBatchAsync(ActionReportExportCompleted, models.NotificationTypeExportCompleted, fmt.Sprintf("export_job:%d", jobID), []NotificationDispatchItem{{
			UserID:         userID,
			Title:          "File Export Siap Diunduh",
			Message:        fmt.Sprintf("Export laporan (%s) telah selesai diproses dan siap diunduh.", scope),
			LinkURL:        &link,
			Metadata:       meta,
			IdempotencyKey: fmt.Sprintf("export_completed:%d", jobID),
		}})
		return
	}

	s.DispatchBatchAsync(ActionReportExportFailed, models.NotificationTypeExportFailed, fmt.Sprintf("export_job:%d", jobID), []NotificationDispatchItem{{
		UserID:  userID,
		Title:   "Proses Export Gagal",
		Message: fmt.Sprintf("Export laporan (%s) gagal diproses (%s).", scope, errorCode),
		LinkURL: nil,
		Metadata: map[string]interface{}{
			"job_id":         jobID,
			"scope":          scope,
			"platform_scope": platformScope,
			"error_code":     errorCode,
		},
		IdempotencyKey: fmt.Sprintf("export_failed:%d", jobID),
	}})
}
