package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/repositories"
	"e-absensi-backend/utils"
)

const (
	virtualUnfilledTodayLabel = "Belum Diisi"
	virtualUnfilledPastLabel  = "Tidak Mengisi Jurnal"
)

// TeachingJournalService mengelola seluruh logika bisnis EPIC 7 — Teaching Journal.
// Epic 7 hanya berlaku untuk jadwal pelajaran pada hari efektif (bukan hari libur);
// status kehadiran guru dibaca read-only untuk menentukan Guru Pengganti aktif.
type TeachingJournalService struct {
	db          *gorm.DB
	journals    *repositories.TeachingJournalRepository
	schedules   *repositories.ScheduleRepository
	teachers    *repositories.TeacherRepository
	attendances *repositories.TeacherAttendanceRepository
	holidays    *repositories.SchoolHolidayRepository
	permissions *repositories.PermissionRepository
	audit       AuditLogger
	notifier    *NotificationService
	now         func() time.Time
}

// SetNotifier menyambungkan NotificationService (Epic 12).
func (s *TeachingJournalService) SetNotifier(n *NotificationService) {
	s.notifier = n
}

// NewTeachingJournalService membuat instance TeachingJournalService.
func NewTeachingJournalService(db *gorm.DB, audit AuditLogger) *TeachingJournalService {
	if audit == nil {
		audit = NewNoopAuditLogger()
	}
	return &TeachingJournalService{
		db:          db,
		journals:    repositories.NewTeachingJournalRepository(db),
		schedules:   repositories.NewScheduleRepository(db),
		teachers:    repositories.NewTeacherRepository(db),
		attendances: repositories.NewTeacherAttendanceRepository(db),
		holidays:    repositories.NewSchoolHolidayRepository(db),
		permissions: repositories.NewPermissionRepository(db),
		audit:       audit,
		now:         time.Now,
	}
}

// StartReminderWorker menjalankan pengecekan periodik di background (F7.5)
// untuk jadwal hari ini yang jam selesainya sudah terlewati tetapi belum memiliki jurnal.
func (s *TeachingJournalService) StartReminderWorker(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = s.SyncExpiredUnfilledSchedules(ctx)
			}
		}
	}()
}

// SyncExpiredUnfilledSchedules mencatat reminder ke journal_reminder_logs secara
// idempoten dan menulis event JOURNAL_REMINDER_TRIGGERED ke activity_logs (F7.5).
func (s *TeachingJournalService) SyncExpiredUnfilledSchedules(ctx context.Context) error {
	now := s.now().In(jakartaLocation())
	todayStr := now.Format(dateFormatYYYYMMDD)
	nowTimeStr := now.Format("15:04:05")

	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txJournals := s.journals.WithTx(tx)
		inserted, err := txJournals.InsertRemindersForExpiredSchedules(todayStr, nowTimeStr)
		if err != nil {
			return err
		}
		for _, item := range inserted {
			snapshot, err := marshalAuditSnapshot(map[string]interface{}{
				"reminder_id":       item.ID,
				"schedule_id":       item.ScheduleID,
				"target_teacher_id": item.TargetTeacherID,
				"triggered_at":      now,
			})
			if err != nil {
				return err
			}
			if err := s.audit.LogTx(ctx, tx, AuditEvent{
				ActorID:    0, // NULL = proses otomatis sistem
				TargetType: TargetTypeJournalReminder,
				TargetID:   item.ID,
				Action:     ActionJournalReminderTriggered,
				Snapshot:   snapshot,
			}); err != nil {
				return err
			}
			if s.notifier != nil {
				var info struct {
					ClassID     int64  `gorm:"column:class_id"`
					SubjectID   int64  `gorm:"column:subject_id"`
					TeacherID   int64  `gorm:"column:teacher_id"`
					UserID      int64  `gorm:"column:user_id"`
					SubjectName string `gorm:"column:subject_name"`
					ClassName   string `gorm:"column:class_name"`
				}
				_ = tx.Table("schedules sc").
					Select("sc.class_id, sc.subject_id, sc.teacher_id, t.user_id, sub.name AS subject_name, cl.name AS class_name").
					Joins("JOIN teachers t ON t.id = ?", item.TargetTeacherID).
					Joins("JOIN subjects sub ON sub.id = sc.subject_id").
					Joins("JOIN classes cl ON cl.id = sc.class_id").
					Where("sc.id = ?", item.ScheduleID).
					Scan(&info).Error
				if info.UserID > 0 {
					s.notifier.NotifyJournalReminder(item.ScheduleID, info.ClassID, info.SubjectID, item.TargetTeacherID, info.UserID, item.TargetTeacherID != info.TeacherID, info.SubjectName, info.ClassName)
				}
			}
		}
		return nil
	})
}

// FillJournal mengisi jurnal mengajar pertama kali untuk suatu jadwal (POST /schedules/:id/journal - F7.1).
// Hanya boleh diisi oleh guru terjadwal (schedules.teacher_id) pada hari yang sama.
func (s *TeachingJournalService) FillJournal(ctx context.Context, actorID, scheduleID int64, req dto.FillJournalRequest) (*dto.JournalResponse, error) {
	materi := strings.TrimSpace(req.Materi)
	deskripsi := strings.TrimSpace(req.DeskripsiKegiatan)

	var errs []utils.FieldError
	if materi == "" {
		errs = append(errs, utils.FieldError{Field: "materi", Code: utils.FieldRequired, Message: "materi wajib diisi"})
	} else if len([]rune(materi)) > 255 {
		errs = append(errs, utils.FieldError{Field: "materi", Code: utils.FieldTooLong, Message: "materi maksimal 255 karakter"})
	}
	if deskripsi == "" {
		errs = append(errs, utils.FieldError{Field: "deskripsi_kegiatan", Code: utils.FieldRequired, Message: "deskripsi_kegiatan wajib diisi"})
	}
	if len(errs) > 0 {
		return nil, utils.NewValidationError(errs)
	}

	teacher, err := s.teachers.FindByUserID(actorID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrForbidden.WithMessage("Akun Anda belum memiliki profil guru aktif")
		}
		return nil, utils.ErrInternal
	}

	schedule, err := s.schedules.FindByID(scheduleID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrScheduleNotFound
		}
		return nil, utils.ErrInternal
	}

	// Validasi jenis jadwal, hari libur, dan batas waktu pengisian guru.
	now := s.now().In(jakartaLocation())
	if err := s.validateTeacherJournalSchedule(schedule, now); err != nil {
		return nil, err
	}

	responsibleTeacherID, err := s.resolveResponsibleTeacher(scheduleID, schedule)
	if err != nil {
		return nil, err
	}
	if responsibleTeacherID != teacher.ID {
		return nil, utils.ErrForbidden.WithMessage("Hanya guru penanggung jawab aktif yang dapat mengisi jurnal untuk jadwal ini")
	}

	existing, err := s.journals.FindByScheduleID(scheduleID)
	if err != nil && !errors.Is(err, repositories.ErrNotFound) {
		return nil, utils.ErrInternal
	}
	if existing != nil {
		return nil, utils.ErrJournalAlreadyExists
	}

	filledBy := teacher.ID
	journal := &models.TeachingJournal{
		ScheduleID:        scheduleID,
		Materi:            materi,
		DeskripsiKegiatan: deskripsi,
		FilledAt:          now,
		UpdatedAt:         now,
		FilledByTeacherID: &filledBy,
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txJournals := s.journals.WithTx(tx)
		if err := txJournals.Create(journal); err != nil {
			return err
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"id":                   journal.ID,
			"schedule_id":          journal.ScheduleID,
			"filled_by_teacher_id": filledBy,
			"is_substitute":        teacher.ID != schedule.TeacherID,
			"materi":               journal.Materi,
			"deskripsi_kegiatan":   journal.DeskripsiKegiatan,
			"filled_at":            journal.FilledAt,
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeTeachingJournal,
			TargetID:   journal.ID,
			Action:     ActionJournalCreated,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		if isUniqueViolation(err) {
			return nil, utils.ErrJournalAlreadyExists
		}
		return nil, utils.ErrInternal
	}

	full, err := s.journals.FindByID(journal.ID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	resp := toJournalResponse(full)
	return &resp, nil
}

// UpdateJournal mengubah isi jurnal oleh guru terjadwal pada hari yang sama
// dengan optimistic locking updated_at (PATCH /journals/:id - F7.1).
func (s *TeachingJournalService) UpdateJournal(ctx context.Context, actorID, id int64, req dto.UpdateJournalRequest) (*dto.JournalResponse, error) {
	if req.UpdatedAt == nil {
		return nil, validationError("updated_at", utils.FieldRequired, "updated_at wajib diisi")
	}

	teacher, err := s.teachers.FindByUserID(actorID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrForbidden.WithMessage("Akun Anda belum memiliki profil guru aktif")
		}
		return nil, utils.ErrInternal
	}

	now := s.now().In(jakartaLocation())

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txJournals := s.journals.WithTx(tx)
		txSchedules := s.schedules.WithTx(tx)

		locked, err := txJournals.FindByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrJournalNotFound
			}
			return utils.ErrInternal
		}

		if !sameTimestamp(*req.UpdatedAt, locked.UpdatedAt) {
			return utils.ErrStaleData
		}

		schedule, err := txSchedules.FindByID(locked.ScheduleID)
		if err != nil {
			return utils.ErrInternal
		}

		if err := s.validateTeacherJournalSchedule(schedule, now); err != nil {
			return err
		}

		responsibleTeacherID, err := s.resolveResponsibleTeacher(locked.ScheduleID, schedule)
		if err != nil {
			return err
		}
		if responsibleTeacherID != teacher.ID {
			return utils.ErrForbidden.WithMessage("Hanya guru penanggung jawab aktif yang dapat mengubah jurnal ini")
		}

		updates := make(map[string]interface{})
		if req.Materi != nil {
			materi := strings.TrimSpace(*req.Materi)
			if materi == "" {
				return validationError("materi", utils.FieldRequired, "materi wajib diisi")
			}
			if len([]rune(materi)) > 255 {
				return validationError("materi", utils.FieldTooLong, "materi maksimal 255 karakter")
			}
			if materi != locked.Materi {
				updates["materi"] = materi
			}
		}
		if req.DeskripsiKegiatan != nil {
			desk := strings.TrimSpace(*req.DeskripsiKegiatan)
			if desk == "" {
				return validationError("deskripsi_kegiatan", utils.FieldRequired, "deskripsi_kegiatan wajib diisi")
			}
			if desk != locked.DeskripsiKegiatan {
				updates["deskripsi_kegiatan"] = desk
			}
		}

		if len(updates) == 0 {
			return nil
		}
		updates["filled_by_teacher_id"] = teacher.ID
		updates["updated_at"] = now

		rows, err := txJournals.Update(id, locked.UpdatedAt, updates)
		if err != nil {
			return err
		}
		if rows == 0 {
			return utils.ErrStaleData
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"id":          id,
			"schedule_id": locked.ScheduleID,
			"before": map[string]interface{}{
				"materi":             locked.Materi,
				"deskripsi_kegiatan": locked.DeskripsiKegiatan,
			},
			"after": updates,
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeTeachingJournal,
			TargetID:   id,
			Action:     ActionJournalUpdated,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	full, err := s.journals.FindByID(id)
	if err != nil {
		return nil, utils.ErrInternal
	}
	resp := toJournalResponse(full)
	return &resp, nil
}

// CorrectJournal mengoreksi isi jurnal oleh Admin (journal.manage) tanpa batas
// waktu hari yang sama, dengan optimistic locking updated_at dan event
// JOURNAL_CORRECTED (PATCH /journals/:id/correct - F7.4).
func (s *TeachingJournalService) CorrectJournal(ctx context.Context, actorID, id int64, req dto.CorrectJournalRequest) (*dto.JournalResponse, error) {
	if req.UpdatedAt == nil {
		return nil, validationError("updated_at", utils.FieldRequired, "updated_at wajib diisi")
	}

	materi := strings.TrimSpace(req.Materi)
	deskripsi := strings.TrimSpace(req.DeskripsiKegiatan)
	reason := strings.TrimSpace(req.CorrectionReason)
	var errs []utils.FieldError
	if materi == "" {
		errs = append(errs, utils.FieldError{Field: "materi", Code: utils.FieldRequired, Message: "materi wajib diisi"})
	} else if len([]rune(materi)) > 255 {
		errs = append(errs, utils.FieldError{Field: "materi", Code: utils.FieldTooLong, Message: "materi maksimal 255 karakter"})
	}
	if deskripsi == "" {
		errs = append(errs, utils.FieldError{Field: "deskripsi_kegiatan", Code: utils.FieldRequired, Message: "deskripsi_kegiatan wajib diisi"})
	}
	if reason == "" {
		errs = append(errs, utils.FieldError{Field: "correction_reason", Code: utils.FieldRequired, Message: "correction_reason wajib diisi"})
	}
	if len(errs) > 0 {
		return nil, utils.NewValidationError(errs)
	}

	now := s.now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txJournals := s.journals.WithTx(tx)

		locked, err := txJournals.FindByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrJournalNotFound
			}
			return utils.ErrInternal
		}

		if !sameTimestamp(*req.UpdatedAt, locked.UpdatedAt) {
			return utils.ErrStaleData
		}

		updates := map[string]interface{}{
			"materi":               materi,
			"deskripsi_kegiatan":   deskripsi,
			"correction_reason":    reason,
			"corrected_by_user_id": actorID,
			"corrected_at":         now,
			"updated_at":           now,
		}

		rows, err := txJournals.Update(id, locked.UpdatedAt, updates)
		if err != nil {
			return err
		}
		if rows == 0 {
			return utils.ErrStaleData
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"id":                   id,
			"schedule_id":          locked.ScheduleID,
			"filled_by_teacher_id": locked.FilledByTeacherID,
			"correction_reason":    reason,
			"before": map[string]interface{}{
				"materi":             locked.Materi,
				"deskripsi_kegiatan": locked.DeskripsiKegiatan,
			},
			"after": map[string]interface{}{
				"materi":             materi,
				"deskripsi_kegiatan": deskripsi,
			},
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeTeachingJournal,
			TargetID:   id,
			Action:     ActionJournalCorrected,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	full, err := s.journals.FindByID(id)
	if err != nil {
		return nil, utils.ErrInternal
	}
	resp := toJournalResponse(full)
	return &resp, nil
}

// AdminFillJournal mengisi manual jurnal kosong oleh Admin tanpa batas waktu
// dengan correction_reason wajib (POST /schedules/{schedule_id}/journal/admin-fill - F7.4).
func (s *TeachingJournalService) AdminFillJournal(ctx context.Context, actorID, scheduleID int64, req dto.AdminFillJournalRequest) (*dto.JournalResponse, error) {
	materi := strings.TrimSpace(req.Materi)
	deskripsi := strings.TrimSpace(req.DeskripsiKegiatan)
	reason := strings.TrimSpace(req.CorrectionReason)

	var errs []utils.FieldError
	if materi == "" {
		errs = append(errs, utils.FieldError{Field: "materi", Code: utils.FieldRequired, Message: "materi wajib diisi"})
	} else if len([]rune(materi)) > 255 {
		errs = append(errs, utils.FieldError{Field: "materi", Code: utils.FieldTooLong, Message: "materi maksimal 255 karakter"})
	}
	if deskripsi == "" {
		errs = append(errs, utils.FieldError{Field: "deskripsi_kegiatan", Code: utils.FieldRequired, Message: "deskripsi_kegiatan wajib diisi"})
	}
	if reason == "" {
		errs = append(errs, utils.FieldError{Field: "correction_reason", Code: utils.FieldRequired, Message: "correction_reason wajib diisi"})
	}
	if len(errs) > 0 {
		return nil, utils.NewValidationError(errs)
	}

	schedule, err := s.schedules.FindByID(scheduleID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrScheduleNotFound
		}
		return nil, utils.ErrInternal
	}
	if err := s.validateJournalScheduleEligibility(schedule); err != nil {
		return nil, err
	}

	now := s.now().In(jakartaLocation())
	if journalDateOnly(schedule.ScheduleDate).After(journalDateOnly(now)) {
		return nil, utils.ErrScheduleNotYetStarted
	}

	existing, err := s.journals.FindByScheduleID(scheduleID)
	if err != nil && !errors.Is(err, repositories.ErrNotFound) {
		return nil, utils.ErrInternal
	}
	if existing != nil {
		return nil, utils.ErrJournalAlreadyExists
	}

	journal := &models.TeachingJournal{
		ScheduleID:        scheduleID,
		Materi:            materi,
		DeskripsiKegiatan: deskripsi,
		FilledAt:          now,
		UpdatedAt:         now,
		CorrectedByUserID: &actorID,
		CorrectedAt:       &now,
		CorrectionReason:  &reason,
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.journals.WithTx(tx).Create(journal); err != nil {
			return err
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"id":                   journal.ID,
			"schedule_id":          journal.ScheduleID,
			"filled_by_teacher_id": nil,
			"correction_reason":    reason,
			"materi":               journal.Materi,
			"deskripsi_kegiatan":   journal.DeskripsiKegiatan,
			"filled_at":            journal.FilledAt,
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeTeachingJournal,
			TargetID:   journal.ID,
			Action:     ActionJournalAdminFilled,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		if isUniqueViolation(err) {
			return nil, utils.ErrJournalAlreadyExists
		}
		return nil, utils.ErrInternal
	}

	full, err := s.journals.FindByID(journal.ID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	resp := toJournalResponse(full)
	return &resp, nil
}

// List mengambil daftar dan rekap jurnal mengajar (LEFT JOIN schedules -> teaching_journals)
// dengan scoping role dan status virtual "Belum Diisi"/"Tidak Mengisi Jurnal" (F7.2 & F7.3).
func (s *TeachingJournalService) List(ctx context.Context, actorID int64, filter dto.JournalListFilter) (*dto.JournalListResponse, error) {
	page, limit, err := normalizePageLimit(filter.Page, filter.Limit)
	if err != nil {
		return nil, err
	}

	dateFrom, dateTo, err := s.resolveJournalDateRange(filter.DateFrom, filter.DateTo)
	if err != nil {
		return nil, err
	}

	params := repositories.JournalListParams{
		Page:      page,
		Limit:     limit,
		DateFrom:  dateFrom,
		DateTo:    dateTo,
		TeacherID: filter.TeacherID,
		ClassID:   filter.ClassID,
		SubjectID: filter.SubjectID,
		IsFilled:  filter.IsFilled,
	}

	if err := s.applyJournalScoping(actorID, &params); err != nil {
		return nil, err
	}

	rows, total, totalSchedules, totalFilled, err := s.journals.ListSchedulesWithJournals(params)
	if err != nil {
		return nil, utils.ErrInternal
	}

	now := s.now().In(jakartaLocation())
	todayDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())

	currentTeacherID := s.teacherIDForActor(actorID)
	items := make([]dto.JournalRecapItem, 0, len(rows))
	for i := range rows {
		items = append(items, toJournalRecapItem(&rows[i], todayDate, currentTeacherID))
	}

	var rate float64
	if totalSchedules > 0 {
		rate = float64(totalFilled) * 100.0 / float64(totalSchedules)
	}

	return &dto.JournalListResponse{
		Items: items,
		Summary: dto.JournalSummaryStats{
			TotalSchedules:        totalSchedules,
			TotalFilled:           totalFilled,
			TotalUnfilled:         totalSchedules - totalFilled,
			CompletionRatePercent: roundTwoDecimals(rate),
		},
		DateFrom: dateFrom.Format(dateFormatYYYYMMDD),
		DateTo:   dateTo.Format(dateFormatYYYYMMDD),
		Meta:     buildPaginationMeta(page, limit, total),
	}, nil
}

// DownloadPDF mengunduh satu entri jurnal mengajar dalam format PDF ringkas (GET /journals/:id/download - F7.2).
func (s *TeachingJournalService) DownloadPDF(ctx context.Context, actorID, id int64) ([]byte, string, error) {
	rec, err := s.journals.FindByID(id)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, "", utils.ErrJournalNotFound
		}
		return nil, "", utils.ErrInternal
	}

	canViewAll, err := s.permissions.UserHasPermission(actorID, models.PermissionJournalViewAll)
	if err != nil {
		return nil, "", utils.ErrInternal
	}
	if !canViewAll {
		teacher, err := s.teachers.FindByUserID(actorID)
		if err != nil {
			return nil, "", utils.ErrForbidden.WithMessage("Anda hanya dapat mengunduh jurnal milik Anda sendiri")
		}
		isScheduledTeacher := teacher.ID == rec.Schedule.TeacherID
		isFilledByTeacher := rec.FilledByTeacherID != nil && teacher.ID == *rec.FilledByTeacherID
		responsibleID, _ := s.resolveResponsibleTeacher(rec.Schedule.ID, &rec.Schedule)
		isSubstituteTeacher := teacher.ID == responsibleID
		if !isScheduledTeacher && !isFilledByTeacher && !isSubstituteTeacher {
			return nil, "", utils.ErrForbidden.WithMessage("Anda hanya dapat mengunduh jurnal milik Anda sendiri")
		}
	}

	filledByName := "-"
	if rec.FilledByTeacher != nil && rec.FilledByTeacher.User.Name != "" {
		filledByName = rec.FilledByTeacher.User.Name
		if rec.FilledByTeacher.ID != rec.Schedule.TeacherID {
			filledByName = "Guru Pengganti: " + filledByName
		}
	} else if rec.FilledByTeacherID == nil {
		filledByName = "Diisi Manual oleh Admin"
	}

	className := "-"
	if rec.Schedule.Class != nil {
		className = rec.Schedule.Class.Name
	}
	subjectName := "-"
	if rec.Schedule.ScheduleType == models.ScheduleTypeActivity && rec.Schedule.ActivityName != nil {
		subjectName = fmt.Sprintf("Kegiatan: %s", *rec.Schedule.ActivityName)
	} else if rec.Schedule.Subject != nil {
		subjectName = fmt.Sprintf("%s - %s", rec.Schedule.Subject.Code, rec.Schedule.Subject.Name)
	}
	teacherName := "-"
	teacherNIP := "-"
	if rec.Schedule.Teacher != nil {
		teacherName = rec.Schedule.Teacher.User.Name
		teacherNIP = rec.Schedule.Teacher.NIP
	}

	sections := []string{
		fmt.Sprintf("ID Jurnal       : #%d", rec.ID),
		fmt.Sprintf("Tanggal Jadwal  : %s (%s - %s)", rec.Schedule.ScheduleDate.Format(dateFormatYYYYMMDD), normalizeTimeDB(rec.Schedule.StartTime), normalizeTimeDB(rec.Schedule.EndTime)),
		fmt.Sprintf("Kelas           : %s", className),
		fmt.Sprintf("Mata Pelajaran  : %s", subjectName),
		fmt.Sprintf("Guru Pengampu   : %s (NIP: %s)", teacherName, teacherNIP),
		fmt.Sprintf("Pengisi Jurnal  : %s", filledByName),
		fmt.Sprintf("Waktu Pengisian : %s", rec.FilledAt.In(jakartaLocation()).Format("2006-01-02 15:04:05 WIB")),
		fmt.Sprintf("Terakhir Diubah : %s", rec.UpdatedAt.In(jakartaLocation()).Format("2006-01-02 15:04:05 WIB")),
	}
	if rec.CorrectedByUserID != nil {
		correctedAt := "-"
		if rec.CorrectedAt != nil {
			correctedAt = rec.CorrectedAt.In(jakartaLocation()).Format("2006-01-02 15:04:05 WIB")
		}
		sections = append(sections,
			fmt.Sprintf("Koreksi Admin   : %s", correctedAt),
			fmt.Sprintf("Alasan Koreksi  : %s", stringValue(rec.CorrectionReason)),
		)
	}
	sections = append(sections,
		"",
		"MATERI PEMBELAJARAN:",
		rec.Materi,
		"",
		"DESKRIPSI KEGIATAN:",
		rec.DeskripsiKegiatan,
	)

	pdfBytes := utils.BuildSimpleSummaryPDF("RINGKASAN JURNAL MENGAJAR - E-ABSENSI", sections)
	filename := fmt.Sprintf("jurnal_%s_%d.pdf", rec.Schedule.ScheduleDate.Format(dateFormatYYYYMMDD), rec.ID)
	_ = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"journal_id":  rec.ID,
			"schedule_id": rec.ScheduleID,
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeTeachingJournal,
			TargetID:   rec.ID,
			Action:     ActionJournalExported,
			Snapshot:   snapshot,
		})
	})
	return pdfBytes, filename, nil
}

// ExportExcel mengekspor rekap jurnal mengajar ke file Excel (.xlsx) menggunakan
// excelize dan mencatat event JOURNAL_EXPORTED (GET /journals/export - F7.3).
func (s *TeachingJournalService) ExportExcel(ctx context.Context, actorID int64, filter dto.JournalListFilter) ([]byte, string, error) {
	dateFrom, dateTo, err := s.resolveJournalDateRange(filter.DateFrom, filter.DateTo)
	if err != nil {
		return nil, "", err
	}

	params := repositories.JournalListParams{
		DateFrom:  dateFrom,
		DateTo:    dateTo,
		TeacherID: filter.TeacherID,
		ClassID:   filter.ClassID,
		SubjectID: filter.SubjectID,
		IsFilled:  filter.IsFilled,
	}
	if err := s.applyJournalScoping(actorID, &params); err != nil {
		return nil, "", err
	}

	rows, err := s.journals.ListAllSchedulesWithJournalsForExport(params)
	if err != nil {
		return nil, "", utils.ErrInternal
	}

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	const sheetName = "Rekap Jurnal"
	defaultSheet := f.GetSheetName(0)
	_ = f.SetSheetName(defaultSheet, sheetName)

	headers := []string{
		"No",
		"Tanggal",
		"Jam Mulai",
		"Jam Selesai",
		"Tipe Jadwal",
		"Kelas",
		"Mata Pelajaran / Kegiatan",
		"Guru Pengampu",
		"NIP Guru",
		"Guru Pengganti",
		"Status Pengisian",
		"Catatan Admin",
		"Materi",
		"Deskripsi Kegiatan",
		"Waktu Pengisian",
	}
	for colIdx, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 1)
		_ = f.SetCellValue(sheetName, cell, h)
	}

	now := s.now().In(jakartaLocation())
	todayDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())

	currentTeacherID := s.teacherIDForActor(actorID)
	for idx, row := range rows {
		recap := toJournalRecapItem(&row, todayDate, currentTeacherID)
		className := "-"
		if recap.Class != nil {
			className = recap.Class.Name
		}
		subjOrActivity := "-"
		if recap.Type == models.ScheduleTypeActivity && recap.ActivityName != nil {
			subjOrActivity = *recap.ActivityName
		} else if recap.Subject != nil {
			subjOrActivity = fmt.Sprintf("%s - %s", recap.Subject.Code, recap.Subject.Name)
		}
		teacherName := "-"
		teacherNIP := "-"
		if recap.Teacher != nil {
			teacherName = recap.Teacher.Name
			teacherNIP = recap.Teacher.NIP
		}

		substituteName := "-"
		if recap.SubstituteTeacher != nil {
			substituteName = recap.SubstituteTeacher.Name
		}

		statusStr := virtualUnfilledTodayLabel
		adminNote := "-"
		materiStr := "-"
		descStr := "-"
		filledAtStr := "-"
		if recap.IsFilled && recap.Journal != nil {
			statusStr = "Terisi"
			materiStr = recap.Journal.Materi
			descStr = recap.Journal.DeskripsiKegiatan
			filledAtStr = recap.Journal.FilledAt.In(jakartaLocation()).Format("2006-01-02 15:04:05")
			if recap.Journal.CorrectedByUserID != nil {
				if recap.Journal.FilledByTeacherID == nil {
					adminNote = "Diisi Manual oleh Admin"
				} else {
					adminNote = "Dikoreksi oleh Admin"
				}
				if recap.Journal.CorrectionReason != nil && strings.TrimSpace(*recap.Journal.CorrectionReason) != "" {
					adminNote = adminNote + ": " + strings.TrimSpace(*recap.Journal.CorrectionReason)
				}
			}
		} else if recap.StatusLabel != nil {
			statusStr = *recap.StatusLabel
		}

		values := []interface{}{
			idx + 1,
			recap.Date,
			recap.StartTime,
			recap.EndTime,
			recap.Type,
			className,
			subjOrActivity,
			teacherName,
			teacherNIP,
			substituteName,
			statusStr,
			adminNote,
			materiStr,
			descStr,
			filledAtStr,
		}
		rowNum := idx + 2
		for colIdx, v := range values {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, rowNum)
			_ = f.SetCellValue(sheetName, cell, v)
		}
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, "", utils.ErrInternal
	}

	_ = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"date_from":     dateFrom.Format(dateFormatYYYYMMDD),
			"date_to":       dateTo.Format(dateFormatYYYYMMDD),
			"teacher_id":    filter.TeacherID,
			"class_id":      filter.ClassID,
			"subject_id":    filter.SubjectID,
			"is_filled":     filter.IsFilled,
			"exported_rows": len(rows),
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeTeachingJournal,
			TargetID:   0,
			Action:     ActionJournalExported,
			Snapshot:   snapshot,
		})
	})

	filename := fmt.Sprintf("rekap_jurnal_mengajar_%s_sd_%s.xlsx",
		dateFrom.Format(dateFormatYYYYMMDD),
		dateTo.Format(dateFormatYYYYMMDD),
	)
	return buf.Bytes(), filename, nil
}

func (s *TeachingJournalService) applyJournalScoping(actorID int64, params *repositories.JournalListParams) error {
	canViewAll, err := s.permissions.UserHasPermission(actorID, models.PermissionJournalViewAll)
	if err != nil {
		return utils.ErrInternal
	}
	if canViewAll {
		return nil
	}

	teacher, err := s.teachers.FindByUserID(actorID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			params.DenyAll = true
			return nil
		}
		return utils.ErrInternal
	}

	// Tolak 403 bila guru memanipulasi query parameter teacher_id guru lain.
	if params.TeacherID != nil && *params.TeacherID != teacher.ID {
		return utils.ErrForbidden.WithMessage("Anda hanya dapat melihat jurnal mengajar milik Anda sendiri")
	}

	tid := teacher.ID
	params.TeacherID = &tid
	return nil
}

func (s *TeachingJournalService) resolveJournalDateRange(rawFrom, rawTo string) (time.Time, time.Time, error) {
	fromStr := strings.TrimSpace(rawFrom)
	toStr := strings.TrimSpace(rawTo)

	now := s.now().In(jakartaLocation())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())

	if fromStr == "" && toStr == "" {
		firstOfMonth := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, jakartaLocation())
		lastOfMonth := firstOfMonth.AddDate(0, 1, -1)
		return firstOfMonth, lastOfMonth, nil
	}

	var (
		fromDate time.Time
		toDate   time.Time
		err      error
	)
	if fromStr != "" {
		fromDate, err = parseDateField("date_from", fromStr)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	if toStr != "" {
		toDate, err = parseDateField("date_to", toStr)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	if fromStr != "" && toStr == "" {
		toDate = fromDate.AddDate(0, 1, -1)
	} else if fromStr == "" && toStr != "" {
		fromDate = toDate.AddDate(0, 0, -30)
	}

	if fromDate.After(toDate) {
		return time.Time{}, time.Time{}, validationError("date_to", utils.FieldInvalidDateRange, "date_from tidak boleh lebih besar dari date_to")
	}
	return fromDate, toDate, nil
}

func (s *TeachingJournalService) validateTeacherJournalSchedule(schedule *models.Schedule, now time.Time) error {
	if err := s.validateJournalScheduleEligibility(schedule); err != nil {
		return err
	}
	scheduleDate := journalDateOnly(schedule.ScheduleDate)
	today := journalDateOnly(now)
	if scheduleDate.After(today) {
		return utils.ErrScheduleNotYetStarted
	}
	if scheduleDate.Before(today) {
		return utils.ErrJournalEditWindowClosed
	}
	return nil
}

func (s *TeachingJournalService) validateJournalScheduleEligibility(schedule *models.Schedule) error {
	if schedule.ScheduleType != models.ScheduleTypeLesson {
		return utils.ErrScheduleTypeNotSupported
	}
	holiday, err := s.holidays.FindActiveByDate(schedule.ScheduleDate)
	if err != nil && !errors.Is(err, repositories.ErrNotFound) {
		return utils.ErrInternal
	}
	if holiday != nil {
		return utils.ErrScheduleTypeNotSupported.WithMessage("Jadwal jatuh pada hari libur aktif sehingga tidak mendukung jurnal mengajar")
	}
	return nil
}

func (s *TeachingJournalService) teacherIDForActor(actorID int64) *int64 {
	teacher, err := s.teachers.FindByUserID(actorID)
	if err != nil {
		return nil
	}
	return &teacher.ID
}

func (s *TeachingJournalService) resolveResponsibleTeacher(scheduleID int64, schedule *models.Schedule) (int64, error) {
	attendance, err := s.attendances.FindByScheduleID(scheduleID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return schedule.TeacherID, nil
		}
		return 0, utils.ErrInternal
	}
	if attendance.Status == models.TeacherAttendanceStatusGuruPengganti && attendance.ConfirmedTeacherID != nil {
		return *attendance.ConfirmedTeacherID, nil
	}
	return schedule.TeacherID, nil
}

func journalDateOnly(value time.Time) time.Time {
	value = value.In(jakartaLocation())
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, jakartaLocation())
}

func stringValue(value *string) string {
	if value == nil {
		return "-"
	}
	return *value
}

func toJournalResponse(rec *models.TeachingJournal) dto.JournalResponse {
	resp := dto.JournalResponse{
		ID:                rec.ID,
		ScheduleID:        rec.ScheduleID,
		Materi:            rec.Materi,
		DeskripsiKegiatan: rec.DeskripsiKegiatan,
		FilledAt:          rec.FilledAt,
		UpdatedAt:         rec.UpdatedAt,
		FilledByTeacherID: rec.FilledByTeacherID,
		CorrectedByUserID: rec.CorrectedByUserID,
		CorrectedAt:       rec.CorrectedAt,
		CorrectionReason:  rec.CorrectionReason,
	}
	switch {
	case rec.CorrectedByUserID != nil && rec.FilledByTeacherID == nil:
		resp.StatusLabel = "Diisi Manual oleh Admin"
	case rec.CorrectedByUserID != nil:
		resp.StatusLabel = "Dikoreksi oleh Admin"
	default:
		resp.StatusLabel = "Terisi"
	}
	if rec.Schedule.ID > 0 {
		schedResp := toScheduleResponse(&rec.Schedule)
		resp.Schedule = &schedResp
	}
	return resp
}

func toJournalRecapItem(row *repositories.ScheduleWithJournalRow, todayDate time.Time, currentTeacherID *int64) dto.JournalRecapItem {
	schedResp := toScheduleResponse(&row.Schedule)

	item := dto.JournalRecapItem{
		ScheduleID:   schedResp.ID,
		Date:         schedResp.Date,
		StartTime:    schedResp.StartTime,
		EndTime:      schedResp.EndTime,
		Type:         schedResp.Type,
		ActivityName: schedResp.ActivityName,
		Class:        schedResp.Class,
		Subject:      schedResp.Subject,
		Teacher:      schedResp.Teacher,
		IsFilled:     row.Journal != nil,
	}

	if row.SubstituteTeacher != nil {
		item.IsSubstitute = true
		item.SubstituteTeacher = &dto.ScheduleTeacherSummary{
			ID:       row.SubstituteTeacher.ID,
			UserID:   row.SubstituteTeacher.UserID,
			Name:     row.SubstituteTeacher.User.Name,
			Email:    row.SubstituteTeacher.User.Email,
			NIP:      row.SubstituteTeacher.NIP,
			IsActive: row.SubstituteTeacher.User.IsActive,
		}
	}

	if row.Journal != nil {
		jr := toJournalResponse(row.Journal)
		jr.Schedule = nil
		item.Journal = &jr
	} else {
		schedDateOnly := journalDateOnly(row.Schedule.ScheduleDate)
		label := virtualUnfilledTodayLabel
		if schedDateOnly.Before(todayDate) {
			label = virtualUnfilledPastLabel
		}
		item.StatusLabel = &label
	}

	if currentTeacherID != nil {
		if row.SubstituteTeacher != nil {
			item.IsReadOnly = row.SubstituteTeacher.ID != *currentTeacherID
		} else if row.Journal == nil && journalDateOnly(row.Schedule.ScheduleDate).Before(todayDate) {
			item.IsReadOnly = true
		}
	}

	return item
}
