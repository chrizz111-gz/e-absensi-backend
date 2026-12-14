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

// ActivityAttendanceService mengelola seluruh proses bisnis EPIC 8 — School Activity Attendance.
type ActivityAttendanceService struct {
	db                 *gorm.DB
	activityAtts       *repositories.ActivityAttendanceRepository
	studentAttendances *repositories.StudentAttendanceRepository
	activities         *repositories.SchoolActivityRepository
	holidays           *repositories.SchoolHolidayRepository
	classes            *repositories.ClassRepository
	permissions        *repositories.PermissionRepository
	audit              AuditLogger
	now                func() time.Time
}

// NewActivityAttendanceService membuat instance ActivityAttendanceService.
func NewActivityAttendanceService(db *gorm.DB, audit AuditLogger) *ActivityAttendanceService {
	if audit == nil {
		audit = NewNoopAuditLogger()
	}
	return &ActivityAttendanceService{
		db:                 db,
		activityAtts:       repositories.NewActivityAttendanceRepository(db),
		studentAttendances: repositories.NewStudentAttendanceRepository(db),
		activities:         repositories.NewSchoolActivityRepository(db),
		holidays:           repositories.NewSchoolHolidayRepository(db),
		classes:            repositories.NewClassRepository(db),
		permissions:        repositories.NewPermissionRepository(db),
		audit:              audit,
		now:                time.Now,
	}
}

// =============================================================================
// F8.1 — Daftar kegiatan kelas & peserta kegiatan
// =============================================================================

// ListMySchoolActivities mengembalikan kartu kegiatan milik kelas Wali Kelas.
func (s *ActivityAttendanceService) ListMySchoolActivities(ctx context.Context, actorID int64, actorRoles []string, filter dto.MySchoolActivitiesFilter) (*dto.MySchoolActivitiesResponse, error) {
	if !hasAnyRole(actorRoles, models.RoleWaliKelas) {
		return nil, utils.ErrForbidden.WithMessage("Endpoint ini hanya berlaku untuk Wali Kelas")
	}

	classIDs, err := s.classes.FindIDsByWaliKelas(actorID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	if len(classIDs) == 0 {
		return nil, utils.ErrForbidden.WithMessage("Anda tidak memiliki kelas perwalian aktif")
	}

	scope := strings.ToLower(strings.TrimSpace(filter.Scope))
	if scope == "" {
		scope = "all"
	}
	if scope != "today" && scope != "history" && scope != "all" {
		return nil, validationError("scope", utils.FieldInvalidStatus, "scope harus today, history, atau all")
	}

	now := s.now().In(jakartaLocation())
	today := journalDateOnly(now)
	var dateFrom, dateTo *time.Time

	if raw := strings.TrimSpace(filter.StartDate); raw != "" {
		parsed, err := parseDateField("start_date", raw)
		if err != nil {
			return nil, err
		}
		dateFrom = &parsed
	}
	if raw := strings.TrimSpace(filter.EndDate); raw != "" {
		parsed, err := parseDateField("end_date", raw)
		if err != nil {
			return nil, err
		}
		dateTo = &parsed
	}
	if dateFrom != nil && dateTo != nil && dateFrom.After(*dateTo) {
		return nil, validationError("end_date", utils.FieldInvalidDateRange, "start_date tidak boleh lebih besar dari end_date")
	}
	if scope == "today" {
		dateFrom = &today
		dateTo = &today
	} else if scope == "history" {
		yesterday := today.AddDate(0, 0, -1)
		if dateTo == nil || dateTo.After(yesterday) {
			dateTo = &yesterday
		}
	}

	resp := &dto.MySchoolActivitiesResponse{ClassID: classIDs[0], Activities: []dto.WaliKelasSchoolActivityItem{}}
	if class, err := s.classes.FindByID(classIDs[0]); err == nil {
		resp.ClassName = class.Name
	}

	for _, classID := range classIDs {
		class, err := s.classes.FindByID(classID)
		if err != nil {
			continue
		}
		activities, err := s.activityAtts.FindActivitiesForClass(classID, dateFrom, dateTo)
		if err != nil {
			return nil, utils.ErrInternal
		}
		for i := range activities {
			activity := &activities[i]
			total, err := s.activityAtts.CountActiveStudentsByClassID(classID)
			if err != nil {
				return nil, utils.ErrInternal
			}
			filled, err := s.activityAtts.CountFilledByActivityClass(activity.ID, classID)
			if err != nil {
				return nil, utils.ErrInternal
			}
			isHoliday := false
			if _, err := s.holidays.FindActiveByDate(activity.Date); err == nil {
				isHoliday = true
			} else if !errors.Is(err, repositories.ErrNotFound) {
				return nil, utils.ErrInternal
			}
			resp.Activities = append(resp.Activities, dto.WaliKelasSchoolActivityItem{
				SchoolActivityID:  activity.ID,
				ClassID:           classID,
				ClassName:         class.Name,
				Name:              activity.Name,
				Date:              activity.Date.Format(dateFormatYYYYMMDD),
				StartTime:         normalizeTimeDB(activity.StartTime),
				EndTime:           normalizeTimeDB(activity.EndTime),
				IsHolidayActivity: isHoliday,
				TotalStudents:     int(total),
				FilledCount:       int(filled),
				ProgressStatus:    progressStatus(int(filled), int(total)),
			})
		}
	}
	return resp, nil
}

// GetParticipants mengambil daftar peserta kegiatan beserta status tersimpan.
func (s *ActivityAttendanceService) GetParticipants(ctx context.Context, actorID int64, actorRoles []string, activityID, classID int64) (*dto.ActivityParticipantsResponse, error) {
	activity, err := s.findActivity(activityID)
	if err != nil {
		return nil, err
	}
	if err := s.ensureClassPartOfActivity(activityID, classID); err != nil {
		return nil, err
	}
	if err := s.ensureParticipantsAccess(actorID, actorRoles, classID); err != nil {
		return nil, err
	}

	class, err := s.classes.FindByID(classID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrClassNotFound
		}
		return nil, utils.ErrInternal
	}

	existing, err := s.activityAtts.FindByActivityClass(activityID, classID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	attendanceByStudent := make(map[int64]models.ActivityAttendance, len(existing))
	for _, rec := range existing {
		attendanceByStudent[rec.StudentID] = rec
	}

	now := s.now().In(jakartaLocation())
	today := journalDateOnly(now)
	activityDate := journalDateOnly(activity.Date)
	isSnapshot := (activityDate.Before(today) && len(existing) > 0) || !class.IsActive

	var students []models.Student
	if isSnapshot {
		students = make([]models.Student, 0, len(existing))
		for _, rec := range existing {
			if rec.Student != nil {
				students = append(students, *rec.Student)
			}
		}
	} else {
		activeStudents, err := s.activityAtts.FindActiveStudentsByClassID(classID)
		if err != nil {
			return nil, utils.ErrInternal
		}
		seenStudent := make(map[int64]bool, len(activeStudents)+len(existing))
		students = make([]models.Student, 0, len(activeStudents)+len(existing))
		for _, st := range activeStudents {
			seenStudent[st.ID] = true
			students = append(students, st)
		}
		for _, rec := range existing {
			if rec.Student != nil && !seenStudent[rec.StudentID] {
				seenStudent[rec.StudentID] = true
				students = append(students, *rec.Student)
			}
		}
	}

	leaveRequests, err := s.studentAttendances.FindLeaveRequestsByClassAndDate(classID, activity.Date)
	if err != nil {
		return nil, utils.ErrInternal
	}
	leaveByStudent := make(map[int64]models.LeaveRequest, len(leaveRequests))
	for _, lr := range leaveRequests {
		leaveByStudent[lr.StudentID] = lr
	}

	participants := make([]dto.ActivityParticipantItem, 0, len(students))
	for i := range students {
		student := &students[i]
		item := dto.ActivityParticipantItem{
			StudentID:   student.ID,
			NISN:        student.NISN,
			StudentName: student.User.Name,
		}
		if rec, ok := attendanceByStudent[student.ID]; ok {
			id := rec.ID
			status := rec.Status
			source := rec.Source
			label := activitySourceLabel(source)
			updated := rec.UpdatedAt
			item.AttendanceID = &id
			item.Status = &status
			item.Source = &source
			item.SourceLabel = &label
			item.Note = rec.Note
			item.CorrectionReason = rec.CorrectionReason
			item.UpdatedAt = &updated
		}
		if lr, ok := leaveByStudent[student.ID]; ok {
			outcome := leaveOutcome(lr.Status)
			item.LeaveRequestOutcome = &outcome
			if item.Status == nil {
				var prefilled string
				if lr.Status == models.LeaveRequestStatusDisetujui {
					prefilled = lr.Type
				} else if lr.Status == models.LeaveRequestStatusDitolak {
					prefilled = models.StudentAttendanceStatusAlpha
				}
				if prefilled != "" {
					item.PrefilledStatus = &prefilled
				}
			}
		}
		participants = append(participants, item)
	}

	return &dto.ActivityParticipantsResponse{
		SchoolActivityID: activity.ID,
		Name:             activity.Name,
		Date:             activity.Date.Format(dateFormatYYYYMMDD),
		StartTime:        normalizeTimeDB(activity.StartTime),
		EndTime:          normalizeTimeDB(activity.EndTime),
		ClassID:          class.ID,
		ClassName:        class.Name,
		IsSnapshot:       isSnapshot,
		TotalStudents:    len(participants),
		FilledCount:      len(existing),
		Participants:     participants,
	}, nil
}

// =============================================================================
// F8.2 — Input / ubah absensi kegiatan oleh Wali Kelas
// =============================================================================

// SubmitActivityAttendance menyimpan absensi kegiatan dengan optimistic locking.
func (s *ActivityAttendanceService) SubmitActivityAttendance(ctx context.Context, actorID int64, actorRoles []string, activityID, classID int64, req dto.SubmitActivityAttendanceRequest) (*dto.SubmitActivityAttendanceResponse, error) {
	if len(req.Items) == 0 {
		return nil, validationError("items", utils.FieldRequired, "items absensi kegiatan tidak boleh kosong")
	}
	if _, err := s.findActivity(activityID); err != nil {
		return nil, err
	}
	if err := s.ensureClassPartOfActivity(activityID, classID); err != nil {
		return nil, err
	}
	if err := s.ensureFillAccess(actorID, actorRoles, classID); err != nil {
		return nil, err
	}

	activeStudents, err := s.activityAtts.FindActiveStudentsByClassID(classID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	activeStudentMap := make(map[int64]models.Student, len(activeStudents))
	for _, student := range activeStudents {
		activeStudentMap[student.ID] = student
	}

	now := s.now()
	isUpdate := false
	conflicted := make([]int64, 0)

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txAct := s.activityAtts.WithTx(tx)
		for idx := range req.Items {
			item := &req.Items[idx]
			status := strings.ToLower(strings.TrimSpace(item.Status))
			if !isValidStudentAttendanceStatus(status) {
				return validationError(fmt.Sprintf("items[%d].status", idx), utils.FieldInvalidStatus, "status harus hadir, izin, sakit, alpha, atau dispensasi")
			}
			note, err := normalizeActivityNote(fmt.Sprintf("items[%d].note", idx), item.Note)
			if err != nil {
				return err
			}

			existing, err := txAct.FindByActivityClassStudentForUpdate(activityID, classID, item.StudentID)
			if err != nil && !errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrInternal
			}

			if existing == nil {
				if item.UpdatedAt != nil {
					conflicted = append(conflicted, item.StudentID)
					continue
				}
				if _, ok := activeStudentMap[item.StudentID]; !ok {
					return validationError(fmt.Sprintf("items[%d].student_id", idx), utils.FieldInvalidID, "student_id bukan siswa aktif pada kelas kegiatan ini")
				}
				rec := &models.ActivityAttendance{
					SchoolActivityID: activityID,
					ClassID:          classID,
					StudentID:        item.StudentID,
					Status:           status,
					Note:             note,
					Source:           models.ActivityAttendanceSourceManualWaliKelas,
					RecordedBy:       actorID,
					UpdatedAt:        now,
				}
				if err := txAct.Create(rec); err != nil {
					if isUniqueViolation(err) {
						conflicted = append(conflicted, item.StudentID)
						continue
					}
					return err
				}
				continue
			}

			isUpdate = true
			if item.UpdatedAt == nil || !sameTimestamp(*item.UpdatedAt, existing.UpdatedAt) {
				conflicted = append(conflicted, item.StudentID)
				continue
			}
			if existing.Status == status && stringPtrEqual(existing.Note, note) {
				continue
			}
			updates := map[string]interface{}{
				"status":            status,
				"note":              note,
				"source":            models.ActivityAttendanceSourceManualWaliKelas,
				"recorded_by":       actorID,
				"correction_reason": nil,
				"updated_at":        now,
			}
			rows, err := txAct.Update(existing.ID, existing.UpdatedAt, updates)
			if err != nil {
				return err
			}
			if rows == 0 {
				conflicted = append(conflicted, item.StudentID)
			}
		}
		if len(conflicted) > 0 {
			return utils.ErrStaleData.WithData(map[string]interface{}{"conflicted_student_ids": conflicted})
		}

		action := ActionActivityAttendanceFilled
		if isUpdate {
			action = ActionActivityAttendanceUpdated
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"school_activity_id": activityID,
			"class_id":           classID,
			"recorded_count":     len(req.Items),
			"is_update":          isUpdate,
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeActivityAttendance,
			TargetID:   activityID,
			Action:     action,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	saved, err := s.activityAtts.FindByActivityClass(activityID, classID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	respItems := make([]dto.ActivityAttendanceResponse, 0, len(saved))
	for i := range saved {
		respItems = append(respItems, toActivityAttendanceResponse(&saved[i]))
	}
	return &dto.SubmitActivityAttendanceResponse{
		SchoolActivityID: activityID,
		ClassID:          classID,
		RecordedCount:    len(respItems),
		IsUpdate:         isUpdate,
		Items:            respItems,
	}, nil
}

// =============================================================================
// F8.3 — Auto-sinkron dari form izin/sakit
// =============================================================================

// OnLeaveRequestReviewedTx mendengarkan review izin/sakit dan menyinkronkan
// seluruh kegiatan sekolah pada kelas & tanggal yang sama.
func (s *ActivityAttendanceService) OnLeaveRequestReviewedTx(ctx context.Context, tx *gorm.DB, leaveReq *models.LeaveRequest, now time.Time) error {
	if tx == nil || leaveReq == nil {
		return nil
	}
	txAct := s.activityAtts.WithTx(tx)

	activities, err := txAct.FindActivitiesForClassAndDate(leaveReq.ClassID, leaveReq.Date)
	if err != nil {
		return err
	}
	if len(activities) == 0 {
		return nil
	}

	recordedBy := int64(0)
	if leaveReq.ReviewedBy != nil {
		recordedBy = *leaveReq.ReviewedBy
	} else if waliID, err := txAct.FindWaliKelasUserID(leaveReq.ClassID); err == nil && waliID != nil {
		recordedBy = *waliID
	}
	if recordedBy == 0 {
		return nil
	}

	targetStatus := leaveReq.Type
	if leaveReq.Status == models.LeaveRequestStatusDitolak {
		targetStatus = models.StudentAttendanceStatusAlpha
	}

	for i := range activities {
		activity := &activities[i]
		rec := &models.ActivityAttendance{
			SchoolActivityID: activity.ID,
			ClassID:          leaveReq.ClassID,
			StudentID:        leaveReq.StudentID,
			Status:           targetStatus,
			Source:           models.ActivityAttendanceSourceAutoFromLeaveRequest,
			RecordedBy:       recordedBy,
			UpdatedAt:        now,
		}
		if err := txAct.UpsertAutoFromLeave(rec); err != nil {
			return err
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"leave_request_id":   leaveReq.ID,
			"school_activity_id": activity.ID,
			"class_id":           leaveReq.ClassID,
			"student_id":         leaveReq.StudentID,
			"status":             targetStatus,
			"source":             models.ActivityAttendanceSourceAutoFromLeaveRequest,
		})
		if err != nil {
			return err
		}
		if err := s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    0,
			TargetType: TargetTypeActivityAttendance,
			TargetID:   activity.ID,
			Action:     ActionActivityAttendanceAutoFilled,
			Snapshot:   snapshot,
		}); err != nil {
			return err
		}
	}
	return nil
}

// =============================================================================
// F8.4 — Lihat, filter & koreksi
// =============================================================================

// List mengambil daftar absensi kegiatan dengan filter & scoping role.
func (s *ActivityAttendanceService) List(ctx context.Context, actorID int64, actorRoles []string, filter dto.ActivityAttendanceListFilter) (*dto.ActivityAttendanceListResponse, error) {
	page, limit, err := normalizePageLimit(filter.Page, filter.Limit)
	if err != nil {
		return nil, err
	}
	dateFrom, dateTo, err := s.resolveDateRange(filter.DateFrom, filter.DateTo)
	if err != nil {
		return nil, err
	}
	status := strings.ToLower(strings.TrimSpace(filter.Status))
	if status != "" && !isValidStudentAttendanceStatus(status) {
		return nil, validationError("status", utils.FieldInvalidStatus, "status harus hadir, izin, sakit, alpha, atau dispensasi")
	}
	params := repositories.ActivityAttendanceListParams{
		Page:         page,
		Limit:        limit,
		DateFrom:     dateFrom,
		DateTo:       dateTo,
		ClassID:      filter.ClassID,
		ActivityID:   filter.ActivityID,
		ActivityName: strings.TrimSpace(filter.ActivityName),
		Status:       status,
		Source:       strings.TrimSpace(filter.Source),
	}
	if err := s.applyScoping(actorID, actorRoles, &params); err != nil {
		return nil, err
	}
	items, total, err := s.activityAtts.List(params)
	if err != nil {
		return nil, utils.ErrInternal
	}
	respItems := make([]dto.ActivityAttendanceResponse, 0, len(items))
	for i := range items {
		respItems = append(respItems, toActivityAttendanceResponse(&items[i]))
	}
	return &dto.ActivityAttendanceListResponse{
		Items:    respItems,
		DateFrom: dateFrom.Format(dateFormatYYYYMMDD),
		DateTo:   dateTo.Format(dateFormatYYYYMMDD),
		Meta:     buildPaginationMeta(page, limit, total),
	}, nil
}

// CorrectCreate membuat baris absensi baru oleh Admin/Waka Kurikulum.
func (s *ActivityAttendanceService) CorrectCreate(ctx context.Context, actorID int64, actorRoles []string, req dto.CreateCorrectedActivityAttendanceRequest) (*dto.ActivityAttendanceResponse, error) {
	if err := s.ensureCorrectionAccess(actorRoles); err != nil {
		return nil, err
	}
	if _, err := s.findActivity(req.SchoolActivityID); err != nil {
		return nil, err
	}
	if err := s.ensureClassPartOfActivity(req.SchoolActivityID, req.ClassID); err != nil {
		return nil, err
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if !isValidStudentAttendanceStatus(status) {
		return nil, validationError("status", utils.FieldInvalidStatus, "status harus hadir, izin, sakit, alpha, atau dispensasi")
	}
	reason := strings.TrimSpace(req.CorrectionReason)
	if reason == "" {
		return nil, utils.ErrReasonRequired
	}
	note, err := normalizeActivityNote("note", req.Note)
	if err != nil {
		return nil, err
	}
	activeStudents, err := s.activityAtts.FindActiveStudentsByClassID(req.ClassID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	found := false
	for _, student := range activeStudents {
		if student.ID == req.StudentID {
			found = true
			break
		}
	}
	if !found {
		return nil, validationError("student_id", utils.FieldInvalidID, "student_id bukan siswa aktif pada kelas tersebut")
	}
	if _, err := s.activityAtts.FindByActivityClassStudent(req.SchoolActivityID, req.ClassID, req.StudentID); err == nil {
		return nil, utils.ErrStaleData.WithMessage("Baris absensi kegiatan sudah dibuat pihak lain, muat ulang data terbaru")
	} else if !errors.Is(err, repositories.ErrNotFound) {
		return nil, utils.ErrInternal
	}

	now := s.now()
	rec := &models.ActivityAttendance{
		SchoolActivityID: req.SchoolActivityID,
		ClassID:          req.ClassID,
		StudentID:        req.StudentID,
		Status:           status,
		Note:             note,
		Source:           models.ActivityAttendanceSourceManualCorrection,
		RecordedBy:       actorID,
		CorrectionReason: &reason,
		UpdatedAt:        now,
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.activityAtts.WithTx(tx).Create(rec); err != nil {
			if isUniqueViolation(err) {
				return utils.ErrStaleData.WithMessage("Baris absensi kegiatan sudah dibuat pihak lain, muat ulang data terbaru")
			}
			return err
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"school_activity_id": req.SchoolActivityID,
			"class_id":           req.ClassID,
			"student_id":         req.StudentID,
			"status":             status,
			"correction_reason":  reason,
			"mode":               "create",
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeActivityAttendance,
			TargetID:   rec.ID,
			Action:     ActionActivityAttendanceCorrected,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}
	full, err := s.activityAtts.FindByID(rec.ID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	resp := toActivityAttendanceResponse(full)
	return &resp, nil
}

// Correct mengoreksi satu baris absensi kegiatan yang sudah ada.
func (s *ActivityAttendanceService) Correct(ctx context.Context, actorID int64, actorRoles []string, id int64, req dto.CorrectActivityAttendanceRequest) (*dto.ActivityAttendanceResponse, error) {
	if err := s.ensureCorrectionAccess(actorRoles); err != nil {
		return nil, err
	}
	if req.UpdatedAt == nil {
		return nil, validationError("updated_at", utils.FieldRequired, "updated_at wajib diisi")
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if !isValidStudentAttendanceStatus(status) {
		return nil, validationError("status", utils.FieldInvalidStatus, "status harus hadir, izin, sakit, alpha, atau dispensasi")
	}
	reason := strings.TrimSpace(req.CorrectionReason)
	if reason == "" {
		return nil, utils.ErrReasonRequired
	}
	note, err := normalizeActivityNote("note", req.Note)
	if err != nil {
		return nil, err
	}

	now := s.now()
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txAct := s.activityAtts.WithTx(tx)
		locked, err := txAct.FindByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrActivityAttendanceNotFound
			}
			return utils.ErrInternal
		}
		if !sameTimestamp(*req.UpdatedAt, locked.UpdatedAt) {
			return utils.ErrStaleData
		}
		updates := map[string]interface{}{
			"status":            status,
			"note":              note,
			"source":            models.ActivityAttendanceSourceManualCorrection,
			"recorded_by":       actorID,
			"correction_reason": reason,
			"updated_at":        now,
		}
		rows, err := txAct.Update(id, locked.UpdatedAt, updates)
		if err != nil {
			return err
		}
		if rows == 0 {
			return utils.ErrStaleData
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"id":                 id,
			"school_activity_id": locked.SchoolActivityID,
			"class_id":           locked.ClassID,
			"student_id":         locked.StudentID,
			"status_before":      locked.Status,
			"status_after":       status,
			"correction_reason":  reason,
			"mode":               "update",
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeActivityAttendance,
			TargetID:   id,
			Action:     ActionActivityAttendanceCorrected,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}
	full, err := s.activityAtts.FindByID(id)
	if err != nil {
		return nil, utils.ErrInternal
	}
	resp := toActivityAttendanceResponse(full)
	return &resp, nil
}

// =============================================================================
// F8.5 — Export Excel
// =============================================================================

// ExportExcel mengekspor absensi kegiatan ke .xlsx.
func (s *ActivityAttendanceService) ExportExcel(ctx context.Context, actorID int64, actorRoles []string, filter dto.ActivityAttendanceListFilter) ([]byte, string, int, error) {
	dateFrom, dateTo, err := s.resolveDateRange(filter.DateFrom, filter.DateTo)
	if err != nil {
		return nil, "", 0, err
	}
	status := strings.ToLower(strings.TrimSpace(filter.Status))
	if status != "" && !isValidStudentAttendanceStatus(status) {
		return nil, "", 0, validationError("status", utils.FieldInvalidStatus, "status harus hadir, izin, sakit, alpha, atau dispensasi")
	}
	params := repositories.ActivityAttendanceListParams{
		DateFrom:     dateFrom,
		DateTo:       dateTo,
		ClassID:      filter.ClassID,
		ActivityID:   filter.ActivityID,
		ActivityName: strings.TrimSpace(filter.ActivityName),
		Status:       status,
		Source:       strings.TrimSpace(filter.Source),
	}
	if err := s.applyScoping(actorID, actorRoles, &params); err != nil {
		return nil, "", 0, err
	}
	items, err := s.activityAtts.ListAllForExport(params)
	if err != nil {
		return nil, "", 0, utils.ErrInternal
	}
	if len(items) == 0 {
		return nil, "", 0, utils.ErrNoDataToExport
	}

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	const sheetName = "Absensi Kegiatan"
	_ = f.SetSheetName(f.GetSheetName(0), sheetName)
	headers := []string{"Tanggal", "Jam Kegiatan", "Nama Kegiatan", "Kelas", "Nama Siswa", "NISN", "Status", "Sumber Data", "Catatan", "Alasan Koreksi"}
	for colIdx, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 1)
		_ = f.SetCellValue(sheetName, cell, h)
	}
	for idx, item := range items {
		activityName, className, studentName := "-", "-", "-"
		dateStr, timeRangeStr := "", "-"
		if item.SchoolActivity != nil {
			activityName = item.SchoolActivity.Name
			dateStr = item.SchoolActivity.Date.Format(dateFormatYYYYMMDD)
			timeRangeStr = fmt.Sprintf("%s - %s", normalizeTimeDB(item.SchoolActivity.StartTime), normalizeTimeDB(item.SchoolActivity.EndTime))
		}
		if item.Class != nil {
			className = item.Class.Name
		}
		if item.Student != nil {
			studentName = item.Student.User.Name
		}
		values := []interface{}{
			dateStr,
			timeRangeStr,
			activityName,
			className,
			studentName,
			func() string {
				if item.Student != nil {
					return item.Student.NISN
				}
				return "-"
			}(),
			item.Status,
			activitySourceLabel(item.Source),
			stringValue(item.Note),
			stringValue(item.CorrectionReason),
		}
		rowNum := idx + 2
		for colIdx, v := range values {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, rowNum)
			_ = f.SetCellValue(sheetName, cell, v)
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, "", 0, utils.ErrInternal
	}
	_ = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"date_from":      dateFrom.Format(dateFormatYYYYMMDD),
			"date_to":        dateTo.Format(dateFormatYYYYMMDD),
			"class_id":       filter.ClassID,
			"activity_name":  filter.ActivityName,
			"status":         status,
			"exported_count": len(items),
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeActivityAttendance,
			TargetID:   0,
			Action:     ActionActivityAttendanceExported,
			Snapshot:   snapshot,
		})
	})
	filename := fmt.Sprintf("rekap_absensi_kegiatan_%s_sd_%s.xlsx",
		dateFrom.Format(dateFormatYYYYMMDD), dateTo.Format(dateFormatYYYYMMDD))
	return buf.Bytes(), filename, len(items), nil
}

// =============================================================================
// Helpers
// =============================================================================

func (s *ActivityAttendanceService) findActivity(activityID int64) (*models.SchoolActivity, error) {
	activity, err := s.activities.FindByID(activityID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrActivityNotFound
		}
		return nil, utils.ErrInternal
	}
	return activity, nil
}

func (s *ActivityAttendanceService) ensureClassPartOfActivity(activityID, classID int64) error {
	ok, err := s.activityAtts.IsClassPartOfActivity(activityID, classID)
	if err != nil {
		return utils.ErrInternal
	}
	if !ok {
		return utils.ErrClassNotPartOfActivity
	}
	return nil
}

func (s *ActivityAttendanceService) ensureParticipantsAccess(actorID int64, actorRoles []string, classID int64) error {
	canViewAll, err := s.permissions.UserHasPermission(actorID, models.PermissionActivityAttendanceViewAll)
	if err != nil {
		return utils.ErrInternal
	}
	if canViewAll {
		return nil
	}
	if !hasAnyRole(actorRoles, models.RoleWaliKelas) {
		return utils.ErrForbidden
	}
	waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
	if err != nil {
		return utils.ErrInternal
	}
	if !containsInt64(waliClassIDs, classID) {
		return utils.ErrForbidden.WithMessage("Wali Kelas hanya dapat melihat peserta kegiatan untuk kelas perwaliannya")
	}
	return nil
}

func (s *ActivityAttendanceService) ensureFillAccess(actorID int64, actorRoles []string, classID int64) error {
	if !hasAnyRole(actorRoles, models.RoleWaliKelas) {
		return utils.ErrForbidden.WithMessage("Hanya Wali Kelas yang dapat mengisi absensi kegiatan")
	}
	waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
	if err != nil {
		return utils.ErrInternal
	}
	if !containsInt64(waliClassIDs, classID) {
		return utils.ErrForbidden.WithMessage("Hanya Wali Kelas dari kelas terkait yang dapat mengisi absensi kegiatan")
	}
	return nil
}

func (s *ActivityAttendanceService) ensureCorrectionAccess(actorRoles []string) error {
	if !hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum) {
		return utils.ErrForbidden.WithMessage("Hanya Admin dan Waka Kurikulum yang dapat mengoreksi absensi kegiatan")
	}
	return nil
}

func (s *ActivityAttendanceService) applyScoping(actorID int64, actorRoles []string, params *repositories.ActivityAttendanceListParams) error {
	canViewAll, err := s.permissions.UserHasPermission(actorID, models.PermissionActivityAttendanceViewAll)
	if err != nil {
		return utils.ErrInternal
	}
	if canViewAll {
		return nil
	}
	if !hasAnyRole(actorRoles, models.RoleWaliKelas) {
		return utils.ErrForbidden
	}
	waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
	if err != nil {
		return utils.ErrInternal
	}
	if params.ClassID != nil && !containsInt64(waliClassIDs, *params.ClassID) {
		return utils.ErrForbidden.WithMessage("Wali Kelas hanya dapat mengakses absensi kegiatan untuk kelas perwaliannya")
	}
	if len(waliClassIDs) == 0 {
		params.DenyAll = true
		return nil
	}
	params.RestrictToClassIDs = waliClassIDs
	return nil
}

func (s *ActivityAttendanceService) resolveDateRange(rawFrom, rawTo string) (time.Time, time.Time, error) {
	fromStr := strings.TrimSpace(rawFrom)
	toStr := strings.TrimSpace(rawTo)
	now := s.now().In(jakartaLocation())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())
	if fromStr == "" && toStr == "" {
		first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, jakartaLocation())
		return first, first.AddDate(0, 1, -1), nil
	}
	var fromDate, toDate time.Time
	var err error
	if fromStr != "" {
		fromDate, err = parseDateField("start_date", fromStr)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	if toStr != "" {
		toDate, err = parseDateField("end_date", toStr)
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
		return time.Time{}, time.Time{}, validationError("end_date", utils.FieldInvalidDateRange, "start_date tidak boleh lebih besar dari end_date")
	}
	return fromDate, toDate, nil
}

func toActivityAttendanceResponse(rec *models.ActivityAttendance) dto.ActivityAttendanceResponse {
	resp := dto.ActivityAttendanceResponse{
		ID:               rec.ID,
		SchoolActivityID: rec.SchoolActivityID,
		ClassID:          rec.ClassID,
		StudentID:        rec.StudentID,
		Status:           rec.Status,
		Note:             rec.Note,
		Source:           rec.Source,
		SourceLabel:      activitySourceLabel(rec.Source),
		RecordedBy:       rec.RecordedBy,
		CorrectionReason: rec.CorrectionReason,
		UpdatedAt:        rec.UpdatedAt,
	}
	if rec.SchoolActivity != nil && rec.SchoolActivity.ID > 0 {
		resp.SchoolActivity = &dto.SchoolActivitySummary{
			ID:        rec.SchoolActivity.ID,
			Name:      rec.SchoolActivity.Name,
			Date:      rec.SchoolActivity.Date.Format(dateFormatYYYYMMDD),
			StartTime: normalizeTimeDB(rec.SchoolActivity.StartTime),
			EndTime:   normalizeTimeDB(rec.SchoolActivity.EndTime),
		}
	}
	if rec.Class != nil && rec.Class.ID > 0 {
		resp.Class = &dto.ScheduleClassSummary{ID: rec.Class.ID, Name: rec.Class.Name}
	}
	if rec.Student != nil && rec.Student.ID > 0 {
		resp.Student = &dto.StudentSummary{
			ID:       rec.Student.ID,
			UserID:   rec.Student.UserID,
			Name:     rec.Student.User.Name,
			NISN:     rec.Student.NISN,
			ClassID:  rec.Student.ClassID,
			IsActive: rec.Student.User.IsActive,
		}
	}
	return resp
}

func normalizeActivityNote(field string, note *string) (*string, error) {
	if note == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*note)
	if trimmed == "" {
		return nil, nil
	}
	if len([]rune(trimmed)) > 255 {
		return nil, validationError(field, utils.FieldTooLong, "note maksimal 255 karakter")
	}
	return &trimmed, nil
}

func activitySourceLabel(source string) string {
	switch source {
	case models.ActivityAttendanceSourceAutoFromLeaveRequest:
		return "Otomatis dari Izin/Sakit"
	case models.ActivityAttendanceSourceManualCorrection:
		return "Dikoreksi Admin/Waka"
	default:
		return "Manual Wali Kelas"
	}
}

func leaveOutcome(status string) string {
	if status == models.LeaveRequestStatusDisetujui {
		return "approved"
	}
	if status == models.LeaveRequestStatusDitolak {
		return "rejected"
	}
	return ""
}

func progressStatus(filled, total int) string {
	switch {
	case total == 0 || filled == 0:
		return "belum_diisi"
	case filled >= total:
		return "selesai"
	default:
		return "sebagian"
	}
}

func stringPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
