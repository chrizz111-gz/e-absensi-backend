package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/repositories"
	"e-absensi-backend/utils"
)

// DispensationService menangani pengajuan, peninjauan, dan riwayat dispensasi (FP-01, FP-11, FP-12).
type DispensationService struct {
	db           *gorm.DB
	dispensations *repositories.DispensationRepository
	attendances  *repositories.StudentAttendanceRepository
	schedules    *repositories.ScheduleRepository
	classes      *repositories.ClassRepository
	teachers     *repositories.TeacherRepository
	students     *repositories.StudentRepository
	audit        AuditLogger
	notifier     *NotificationService
	now          func() time.Time
}

func NewDispensationService(db *gorm.DB, audit AuditLogger, notifier *NotificationService) *DispensationService {
	if audit == nil {
		audit = NewNoopAuditLogger()
	}
	return &DispensationService{
		db:            db,
		dispensations: repositories.NewDispensationRepository(db),
		attendances:   repositories.NewStudentAttendanceRepository(db),
		schedules:     repositories.NewScheduleRepository(db),
		classes:       repositories.NewClassRepository(db),
		teachers:      repositories.NewTeacherRepository(db),
		students:      repositories.NewStudentRepository(db),
		audit:         audit,
		notifier:      notifier,
		now:           time.Now,
	}
}

// Submit membuat pengajuan dispensasi multi-siswa oleh Siswa Inti dengan status awal 'draft'.
func (s *DispensationService) Submit(ctx context.Context, actorID int64, actorRoles []string, req dto.SubmitDispensationPayload) ([]dto.DispensationResponse, error) {
	if !hasAnyRole(actorRoles, models.RoleSiswaInti) {
		return nil, utils.ErrForbidden.WithMessage("Hanya Siswa Inti aktif yang dapat mengajukan dispensasi")
	}

	uploaderStudent, err := s.students.FindByUserID(actorID)
	if err != nil || uploaderStudent.ClassID == nil || !uploaderStudent.User.IsActive {
		return nil, utils.ErrForbidden.WithMessage("Siswa Inti harus terdaftar aktif dalam kelas")
	}

	studentIDs := normalizePositiveIDs(req.StudentIDs, req.StudentID)
	if len(studentIDs) == 0 {
		return nil, validationError("student_ids", utils.FieldRequired, "Pilih minimal satu siswa untuk dispensasi")
	}

	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return nil, validationError("reason", utils.FieldRequired, "Keperluan atau alasan dispensasi wajib diisi")
	}
	if len([]rune(reason)) > 500 {
		return nil, validationError("reason", utils.FieldTooLong, "Alasan dispensasi maksimal 500 karakter")
	}

	evidenceURL := strings.TrimSpace(req.EvidenceFileURL)
	if evidenceURL == "" {
		return nil, utils.ErrEvidenceFileRequired.WithField("evidence_file", utils.CodeEvidenceFileRequired, "Lampiran surat tugas (gambar/PDF) wajib diunggah")
	}
	if !isValidUploadedEvidencePath(evidenceURL) {
		return nil, utils.ErrEvidenceFileInvalid.WithField("evidence_file", utils.CodeEvidenceFileInvalid, "Lampiran wajib berupa file gambar/PDF yang diunggah ke server")
	}

	if err := validateOptionalTimeRange(req.StartTime, req.EndTime); err != nil {
		return nil, err
	}

	now := s.now().In(jakartaLocation())
	todayDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())
	targetDate := todayDate
	if strings.TrimSpace(req.Date) != "" {
		parsed, err := parseDateField("date", req.Date)
		if err != nil {
			return nil, err
		}
		targetDate = parsed
	}
	if targetDate.Before(todayDate) {
		return nil, utils.ErrDispensationDeadlinePassed.WithMessage("Tanggal pengajuan dispensasi tidak boleh di masa lalu")
	}

	// Cek hari libur & jadwal aktif pada tanggal pengajuan.
	var holidayCount int64
	if err := s.db.WithContext(ctx).Table("school_holidays").
		Where("date = ?::date AND is_active = true", targetDate.Format(dateFormatYYYYMMDD)).
		Count(&holidayCount).Error; err != nil {
		return nil, utils.ErrInternal
	}
	lessonCount, err := s.attendances.CountClassLessonSchedulesOnDate(*uploaderStudent.ClassID, targetDate)
	if err != nil {
		return nil, utils.ErrInternal
	}
	var activityCount int64
	if err := s.db.WithContext(ctx).Table("school_activities sa").
		Joins("JOIN school_activity_classes sac ON sac.school_activity_id = sa.id").
		Where("sac.class_id = ? AND sa.date = ?::date", *uploaderStudent.ClassID, targetDate.Format(dateFormatYYYYMMDD)).
		Count(&activityCount).Error; err != nil {
		return nil, utils.ErrInternal
	}
	if holidayCount > 0 && activityCount == 0 {
		return nil, utils.ErrHolidayBlocked
	}
	if lessonCount == 0 && activityCount == 0 {
		return nil, utils.ErrNoScheduleOnDate
	}

	var createdIDs []int64
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txDisp := s.dispensations.WithTx(tx)
		txStudents := s.students.WithTx(tx)

		for _, sid := range studentIDs {
			st, err := txStudents.FindByID(sid)
			if err != nil {
				if errors.Is(err, repositories.ErrNotFound) {
					return utils.ErrStudentNotFound
				}
				return utils.ErrInternal
			}
			if !st.User.IsActive {
				return utils.ErrStudentInactive
			}
			if st.ClassID == nil || *st.ClassID != *uploaderStudent.ClassID {
				return utils.ErrStudentOutOfScope.WithMessage("Seluruh siswa yang diajukan harus berada di kelas yang sama dengan Siswa Inti")
			}

			exists, err := txDisp.HasActiveForStudentDate(sid, targetDate)
			if err != nil {
				return utils.ErrInternal
			}
			if exists {
				return utils.ErrDispensationAlreadyActive
			}

			rec := &models.Dispensation{
				StudentID:       sid,
				ClassID:         *uploaderStudent.ClassID,
				Date:            targetDate,
				Reason:          reason,
				EvidenceFileURL: evidenceURL,
				Status:          models.DispensationStatusDraft,
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			if err := txDisp.Create(rec); err != nil {
				if isUniqueViolation(err) {
					return utils.ErrDispensationAlreadyActive
				}
				return utils.ErrInternal
			}
			createdIDs = append(createdIDs, rec.ID)

			snap, err := marshalAuditSnapshot(map[string]interface{}{
				"dispensation_id": rec.ID,
				"student_id":      rec.StudentID,
				"student_name":    st.User.Name,
				"class_id":        rec.ClassID,
				"date":            targetDate.Format(dateFormatYYYYMMDD),
				"start_time":      strings.TrimSpace(req.StartTime),
				"end_time":        strings.TrimSpace(req.EndTime),
				"reason":          reason,
				"status":          models.DispensationStatusDraft,
			})
			if err != nil {
				return utils.ErrInternal
			}
			if err := s.audit.LogTx(ctx, tx, AuditEvent{
				ActorID:           actorID,
				TargetType:        TargetTypeDispensation,
				TargetID:          rec.ID,
				TargetDescription: fmt.Sprintf("Dispensasi %s (%s)", st.User.Name, targetDate.Format(dateFormatYYYYMMDD)),
				Action:            ActionDispensationSubmitted,
				EpicSource:        EpicSourceAbsensiSiswa,
				Snapshot:          snap,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	out := make([]dto.DispensationResponse, 0, len(createdIDs))
	for _, id := range createdIDs {
		rec, err := s.dispensations.FindByID(id)
		if err != nil {
			return nil, utils.ErrInternal
		}
		out = append(out, toDispensationResponse(rec))
	}
	return out, nil
}

// Approve menyetujui dispensasi oleh Wali Kelas dan mengisi absensi menjadi 'dispensasi'.
func (s *DispensationService) Approve(ctx context.Context, actorID int64, actorRoles []string, id int64, req dto.ReviewDispensationPayload) (*dto.DispensationResponse, error) {
	return s.review(ctx, actorID, actorRoles, id, models.DispensationStatusDisetujui, req)
}

// Reject menolak dispensasi oleh Wali Kelas tanpa mengubah absensi siswa.
func (s *DispensationService) Reject(ctx context.Context, actorID int64, actorRoles []string, id int64, req dto.ReviewDispensationPayload) (*dto.DispensationResponse, error) {
	return s.review(ctx, actorID, actorRoles, id, models.DispensationStatusDitolak, req)
}

func (s *DispensationService) review(ctx context.Context, actorID int64, actorRoles []string, id int64, decision string, req dto.ReviewDispensationPayload) (*dto.DispensationResponse, error) {
	if !hasAnyRole(actorRoles, models.RoleWaliKelas) {
		return nil, utils.ErrForbidden
	}
	waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
	if err != nil {
		return nil, utils.ErrInternal
	}

	noteText := strings.TrimSpace(req.Note)
	if noteText == "" {
		noteText = strings.TrimSpace(req.RejectionReason)
	}

	now := s.now()
	var updatedRecord *models.Dispensation

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txDisp := s.dispensations.WithTx(tx)
		txAtt := s.attendances.WithTx(tx)
		txClasses := s.classes.WithTx(tx)

		locked, err := txDisp.FindByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrDispensationNotFound
			}
			return utils.ErrInternal
		}
		if !containsInt64(waliClassIDs, locked.ClassID) {
			return utils.ErrForbidden.WithMessage("Anda hanya dapat meninjau pengajuan dispensasi siswa di kelas perwalian Anda")
		}
		if locked.Status != models.DispensationStatusDraft {
			return utils.ErrDispensationAlreadyReviewed
		}

		rows, err := txDisp.UpdateStatus(id, decision, actorID, now)
		if err != nil {
			return utils.ErrInternal
		}
		if rows == 0 {
			return utils.ErrDispensationAlreadyReviewed
		}

		if decision == models.DispensationStatusDisetujui {
			classObj, err := txClasses.FindByID(locked.ClassID)
			if err != nil {
				return utils.ErrInternal
			}
			lessonSchedules, err := txAtt.FindLessonSchedulesByClassAndDate(locked.ClassID, locked.Date)
			if err != nil {
				return utils.ErrInternal
			}
			dispNote := fmt.Sprintf("Dispensasi disetujui: %s", locked.Reason)
			for _, sc := range lessonSchedules {
				attRec := &models.StudentAttendance{
					ScheduleID:     sc.ID,
					StudentID:      locked.StudentID,
					ClassID:        locked.ClassID,
					AcademicYearID: classObj.AcademicYearID,
					Status:         models.StudentAttendanceStatusDispensasi,
					Source:         models.AttendanceSourceAutoFromDispensation,
					CreatedBy:      actorID,
					UpdatedBy:      actorID,
					Note:           &dispNote,
					UpdatedAt:      now,
				}
				if err := txAtt.UpsertStudentAttendanceFromDispensation(attRec); err != nil {
					return err
				}
			}

			// Sinkronkan juga ke activity_attendances (Epic 8) bila ada kegiatan pada tanggal tersebut.
			var actIDs []int64
			if err := tx.Table("school_activities sa").
				Joins("JOIN school_activity_classes sac ON sac.school_activity_id = sa.id").
				Where("sac.class_id = ? AND sa.date = ?::date", locked.ClassID, locked.Date.Format(dateFormatYYYYMMDD)).
				Pluck("sa.id", &actIDs).Error; err != nil {
				return utils.ErrInternal
			}
			for _, actID := range actIDs {
				if err := tx.Exec(`
					INSERT INTO activity_attendances
						(school_activity_id, class_id, student_id, status, note, source, recorded_by, correction_reason, updated_at)
					VALUES (?, ?, ?, 'dispensasi', ?, ?, ?, NULL, ?)
					ON CONFLICT (school_activity_id, class_id, student_id)
					DO UPDATE SET
						status = EXCLUDED.status,
						note = EXCLUDED.note,
						source = EXCLUDED.source,
						recorded_by = EXCLUDED.recorded_by,
						updated_at = EXCLUDED.updated_at
					WHERE activity_attendances.status IN ('alpha', 'dispensasi')
				`, actID, locked.ClassID, locked.StudentID, dispNote, models.ActivityAttendanceSourceAutoFromDispensation, actorID, now).Error; err != nil {
					return err
				}
			}
		}

		action := ActionDispensationApproved
		if decision == models.DispensationStatusDitolak {
			action = ActionDispensationRejected
		}
		snap, err := marshalAuditSnapshot(map[string]interface{}{
			"dispensation_id": id,
			"student_id":      locked.StudentID,
			"class_id":        locked.ClassID,
			"date":            locked.Date.Format(dateFormatYYYYMMDD),
			"status_before":   locked.Status,
			"status_after":    decision,
			"note":            noteText,
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:           actorID,
			TargetType:        TargetTypeDispensation,
			TargetID:          id,
			TargetDescription: fmt.Sprintf("Dispensasi#%d (%s)", id, locked.Date.Format(dateFormatYYYYMMDD)),
			Action:            action,
			EpicSource:        EpicSourceAbsensiSiswa,
			Snapshot:          snap,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	updatedRecord, err = s.dispensations.FindByID(id)
	if err != nil {
		return nil, utils.ErrInternal
	}
	if s.notifier != nil {
		s.notifier.NotifyDispensationReviewed(
			updatedRecord.ID,
			updatedRecord.Student.UserID,
			updatedRecord.Date.Format(dateFormatYYYYMMDD),
			updatedRecord.Reason,
			decision,
			noteText,
		)
	}
	resp := toDispensationResponse(updatedRecord)
	return &resp, nil
}

// List mengembalikan daftar dispensasi sesuai filter dan scoping role.
func (s *DispensationService) List(ctx context.Context, actorID int64, actorRoles []string, filter dto.DispensationListFilter) (*dto.DispensationListResponse, error) {
	page, limit, err := normalizePageLimit(filter.Page, filter.Limit)
	if err != nil {
		return nil, err
	}

	var dateFrom, dateTo time.Time
	if strings.TrimSpace(filter.Date) != "" {
		d, err := parseDateField("date", filter.Date)
		if err != nil {
			return nil, err
		}
		dateFrom, dateTo = d, d
	} else if strings.TrimSpace(filter.DateFrom) != "" || strings.TrimSpace(filter.DateTo) != "" {
		if strings.TrimSpace(filter.DateFrom) != "" {
			df, err := parseDateField("date_from", filter.DateFrom)
			if err != nil {
				return nil, err
			}
			dateFrom = df
		}
		if strings.TrimSpace(filter.DateTo) != "" {
			dt, err := parseDateField("date_to", filter.DateTo)
			if err != nil {
				return nil, err
			}
			dateTo = dt
		}
		if !dateFrom.IsZero() && !dateTo.IsZero() && dateFrom.After(dateTo) {
			return nil, utils.ErrInvalidDateRange.WithField("date_to", utils.FieldInvalidDateRange, "date_from tidak boleh lebih besar dari date_to")
		}
	}

	st := strings.ToLower(strings.TrimSpace(filter.Status))
	if st != "" && st != models.DispensationStatusDraft && st != models.DispensationStatusDisetujui && st != models.DispensationStatusDitolak {
		return nil, validationError("status", utils.FieldInvalidStatus, "status harus draft, disetujui, atau ditolak")
	}

	params := repositories.DispensationListParams{
		Page:      page,
		Limit:     limit,
		DateFrom:  dateFrom,
		DateTo:    dateTo,
		ClassID:   filter.ClassID,
		StudentID: filter.StudentID,
		Status:    st,
	}

	if hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWakaKesiswaan) {
		// Semua kelas sesuai filter.
	} else if hasAnyRole(actorRoles, models.RoleWaliKelas, models.RoleGuruMapel) {
		allowedSet := make(map[int64]bool)
		if hasAnyRole(actorRoles, models.RoleWaliKelas) {
			waliIDs, err := s.classes.FindIDsByWaliKelas(actorID)
			if err != nil {
				return nil, utils.ErrInternal
			}
			for _, cid := range waliIDs {
				allowedSet[cid] = true
			}
		}
		if hasAnyRole(actorRoles, models.RoleGuruMapel) {
			teacher, err := s.teachers.FindByUserID(actorID)
			if err == nil {
				var taught []int64
				_ = s.db.Table("schedules").Where("teacher_id = ?", teacher.ID).Distinct("class_id").Pluck("class_id", &taught).Error
				for _, cid := range taught {
					allowedSet[cid] = true
				}
			}
		}
		allowed := make([]int64, 0, len(allowedSet))
		for cid := range allowedSet {
			allowed = append(allowed, cid)
		}
		if filter.ClassID != nil && !containsInt64(allowed, *filter.ClassID) {
			return nil, utils.ErrForbidden
		}
		if len(allowed) == 0 {
			params.DenyAll = true
		} else {
			params.RestrictToClassIDs = allowed
		}
	} else if hasAnyRole(actorRoles, models.RoleSiswaInti) {
		student, err := s.students.FindByUserID(actorID)
		if err != nil || student.ClassID == nil {
			params.DenyAll = true
		} else {
			if filter.ClassID != nil && *filter.ClassID != *student.ClassID {
				return nil, utils.ErrForbidden
			}
			params.RestrictToClassIDs = []int64{*student.ClassID}
		}
	} else if hasAnyRole(actorRoles, models.RoleSiswa) {
		student, err := s.students.FindByUserID(actorID)
		if err != nil {
			params.DenyAll = true
		} else {
			if filter.StudentID != nil && *filter.StudentID != student.ID {
				return nil, utils.ErrForbidden
			}
			sid := student.ID
			params.RestrictToStudent = &sid
		}
	} else {
		return nil, utils.ErrForbidden
	}

	items, total, err := s.dispensations.List(params)
	if err != nil {
		return nil, utils.ErrInternal
	}
	respItems := make([]dto.DispensationResponse, 0, len(items))
	for i := range items {
		respItems = append(respItems, toDispensationResponse(&items[i]))
	}
	return &dto.DispensationListResponse{
		Items: respItems,
		Meta:  buildPaginationMeta(page, limit, total),
	}, nil
}

// Get mengembalikan detail satu pengajuan dispensasi sesuai scoping role.
func (s *DispensationService) Get(ctx context.Context, actorID int64, actorRoles []string, id int64) (*dto.DispensationResponse, error) {
	rec, err := s.dispensations.FindByID(id)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrDispensationNotFound
		}
		return nil, utils.ErrInternal
	}

	if hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWakaKesiswaan) {
		// Allowed
	} else if hasAnyRole(actorRoles, models.RoleWaliKelas) {
		waliIDs, err := s.classes.FindIDsByWaliKelas(actorID)
		if err != nil || !containsInt64(waliIDs, rec.ClassID) {
			return nil, utils.ErrForbidden
		}
	} else if hasAnyRole(actorRoles, models.RoleSiswaInti) {
		st, err := s.students.FindByUserID(actorID)
		if err != nil || st.ClassID == nil || *st.ClassID != rec.ClassID {
			return nil, utils.ErrForbidden
		}
	} else if hasAnyRole(actorRoles, models.RoleSiswa) {
		st, err := s.students.FindByUserID(actorID)
		if err != nil || st.ID != rec.StudentID {
			return nil, utils.ErrForbidden
		}
	} else {
		return nil, utils.ErrForbidden
	}

	resp := toDispensationResponse(rec)
	return &resp, nil
}

func normalizePositiveIDs(list []int64, single *int64) []int64 {
	seen := make(map[int64]bool)
	var out []int64
	if single != nil && *single > 0 {
		seen[*single] = true
		out = append(out, *single)
	}
	for _, id := range list {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func validateOptionalTimeRange(startStr, endStr string) error {
	sTrim := strings.TrimSpace(startStr)
	eTrim := strings.TrimSpace(endStr)
	if sTrim == "" && eTrim == "" {
		return nil
	}
	sNorm, okS := normalizeTimeHHMM(sTrim)
	if !okS {
		return validationError("start_time", utils.FieldInvalidTime, "start_time harus berformat HH:MM")
	}
	eNorm, okE := normalizeTimeHHMM(eTrim)
	if !okE {
		return validationError("end_time", utils.FieldInvalidTime, "end_time harus berformat HH:MM")
	}
	if sNorm >= eNorm {
		return validationError("end_time", utils.FieldInvalidTimeRange, "end_time harus lebih besar dari start_time")
	}
	return nil
}

func toDispensationResponse(rec *models.Dispensation) dto.DispensationResponse {
	resp := dto.DispensationResponse{
		ID:              rec.ID,
		StudentID:       rec.StudentID,
		ClassID:         rec.ClassID,
		Date:            rec.Date.Format(dateFormatYYYYMMDD),
		Reason:          rec.Reason,
		EvidenceFileURL: rec.EvidenceFileURL,
		Status:          rec.Status,
		ReviewedBy:      rec.ReviewedBy,
		ReviewedAt:      rec.ReviewedAt,
		CreatedAt:       rec.CreatedAt,
		UpdatedAt:       rec.UpdatedAt,
	}
	if rec.Reviewer != nil && rec.Reviewer.ID > 0 {
		name := rec.Reviewer.Name
		resp.ReviewerName = &name
	}
	if rec.Student.ID > 0 {
		resp.Student = &dto.StudentSummary{
			ID:       rec.Student.ID,
			UserID:   rec.Student.UserID,
			Name:     rec.Student.User.Name,
			NISN:     rec.Student.NISN,
			ClassID:  rec.Student.ClassID,
			IsActive: rec.Student.User.IsActive,
		}
	}
	if rec.Class.ID > 0 {
		resp.Class = &dto.ScheduleClassSummary{
			ID:         rec.Class.ID,
			Name:       rec.Class.Name,
			GradeLevel: rec.Class.GradeLevel,
			IsActive:   rec.Class.IsActive,
		}
	}
	return resp
}
