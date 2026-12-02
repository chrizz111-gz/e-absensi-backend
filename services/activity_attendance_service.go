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
	schedules          *repositories.ScheduleRepository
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
		schedules:          repositories.NewScheduleRepository(db),
		classes:            repositories.NewClassRepository(db),
		permissions:        repositories.NewPermissionRepository(db),
		audit:              audit,
		now:                time.Now,
	}
}

// =============================================================================
// F8.1 — Lihat Daftar Peserta Kegiatan (GET /schedules/:id/activity-participants)
// =============================================================================

// GetParticipants mengambil daftar peserta kegiatan secara real-time untuk jadwal
// bertipe 'kegiatan', menggabungkan data activity_attendances yang sudah ada,
// serta melakukan pre-fill izin/sakit dari leave_requests yang disetujui (F8.1).
func (s *ActivityAttendanceService) GetParticipants(ctx context.Context, actorID int64, actorRoles []string, scheduleID int64) (*dto.ActivityParticipantsResponse, error) {
	if err := s.ensureAllowedEpic8Role(actorRoles); err != nil {
		return nil, err
	}

	schedule, err := s.schedules.FindByID(scheduleID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrScheduleNotFound
		}
		return nil, utils.ErrInternal
	}
	if schedule.ScheduleType != models.ScheduleTypeActivity {
		return nil, utils.ErrScheduleTypeNotSupported.WithMessage("Endpoint ini hanya berlaku untuk jadwal bertipe kegiatan")
	}

	canViewAll, err := s.permissions.UserHasPermission(actorID, models.PermissionActivityAttendanceViewAll)
	if err != nil {
		return nil, utils.ErrInternal
	}
	if !canViewAll {
		waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
		if err != nil {
			return nil, utils.ErrInternal
		}
		if !containsInt64(waliClassIDs, schedule.ClassID) {
			return nil, utils.ErrForbidden.WithMessage("Wali Kelas hanya dapat melihat peserta kegiatan untuk kelas perwaliannya")
		}
	}

	activeStudents, err := s.activityAtts.FindActiveStudentsByClassID(schedule.ClassID)
	if err != nil {
		return nil, utils.ErrInternal
	}

	existingAtts, err := s.activityAtts.FindByScheduleID(scheduleID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	attByStudent := make(map[int64]models.ActivityAttendance, len(existingAtts))
	for _, a := range existingAtts {
		attByStudent[a.StudentID] = a
	}

	leaveRequests, err := s.studentAttendances.FindLeaveRequestsByClassAndDate(schedule.ClassID, schedule.ScheduleDate)
	if err != nil {
		return nil, utils.ErrInternal
	}
	approvedLeaveByStudent := make(map[int64]models.LeaveRequest)
	for _, lr := range leaveRequests {
		if lr.Status == models.LeaveRequestStatusDisetujui {
			approvedLeaveByStudent[lr.StudentID] = lr
		}
	}

	participants := make([]dto.ActivityParticipantItem, 0, len(activeStudents))
	for _, st := range activeStudents {
		item := dto.ActivityParticipantItem{
			StudentID: st.ID,
			UserID:    st.UserID,
			Name:      st.User.Name,
			NISN:      st.NISN,
			Status:    models.StudentAttendanceStatusHadir,
		}

		if att, hasAtt := attByStudent[st.ID]; hasAtt {
			attID := att.ID
			src := att.Source
			upd := att.UpdatedAt
			item.ActivityAttendanceID = &attID
			item.Status = att.Status
			item.Note = att.Note
			item.Source = &src
			item.UpdatedAt = &upd
		} else if lr, hasLeave := approvedLeaveByStudent[st.ID]; hasLeave {
			src := models.ActivityAttendanceSourceAutoFromLeaveRequest
			item.Status = lr.Type
			item.Source = &src
			item.PreFilledFromLeave = true
		}

		participants = append(participants, item)
	}

	return &dto.ActivityParticipantsResponse{
		Schedule:          toScheduleResponse(schedule),
		IsAlreadyRecorded: len(existingAtts) > 0,
		Participants:      participants,
	}, nil
}

// =============================================================================
// F8.2 — Input / Ubah Absensi Kegiatan (POST /schedules/:id/activity-attendance)
// =============================================================================

// SubmitActivityAttendance menyimpan atau memperbarui absensi peserta kegiatan
// oleh Wali Kelas pengampu kelas jadwal tersebut tanpa batas waktu hari yang sama (F8.2).
func (s *ActivityAttendanceService) SubmitActivityAttendance(ctx context.Context, actorID int64, actorRoles []string, scheduleID int64, req dto.SubmitActivityAttendanceRequest) (*dto.SubmitActivityAttendanceResponse, error) {
	if err := s.ensureAllowedEpic8Role(actorRoles); err != nil {
		return nil, err
	}
	if len(req.Items) == 0 {
		return nil, validationError("items", utils.FieldRequired, "items absensi kegiatan tidak boleh kosong")
	}

	schedule, err := s.schedules.FindByID(scheduleID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrScheduleNotFound
		}
		return nil, utils.ErrInternal
	}
	if schedule.ScheduleType != models.ScheduleTypeActivity {
		return nil, utils.ErrScheduleTypeNotSupported.WithMessage("Endpoint ini hanya berlaku untuk jadwal bertipe kegiatan")
	}

	waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	if !containsInt64(waliClassIDs, schedule.ClassID) {
		return nil, utils.ErrForbidden.WithMessage("Hanya Wali Kelas dari kelas terkait yang dapat mengisi atau mengubah absensi kegiatan")
	}

	activeStudents, err := s.activityAtts.FindActiveStudentsByClassID(schedule.ClassID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	activeStudentMap := make(map[int64]models.Student, len(activeStudents))
	for _, st := range activeStudents {
		activeStudentMap[st.ID] = st
	}

	seenStudents := make(map[int64]bool, len(req.Items))
	normalizedItems := make([]dto.SubmitActivityAttendanceItem, 0, len(req.Items))
	for idx, item := range req.Items {
		if _, ok := activeStudentMap[item.StudentID]; !ok {
			return nil, validationError(
				fmt.Sprintf("items[%d].student_id", idx),
				utils.FieldInvalidID,
				"student_id bukan siswa aktif pada kelas jadwal kegiatan ini",
			)
		}
		if seenStudents[item.StudentID] {
			return nil, validationError(
				fmt.Sprintf("items[%d].student_id", idx),
				utils.FieldInvalidID,
				"student_id duplikat pada daftar absensi kegiatan",
			)
		}
		seenStudents[item.StudentID] = true

		stStatus := strings.ToLower(strings.TrimSpace(item.Status))
		if !isValidStudentAttendanceStatus(stStatus) {
			return nil, validationError(
				fmt.Sprintf("items[%d].status", idx),
				utils.FieldInvalidStatus,
				"status harus hadir, izin, sakit, alpha, atau dispensasi",
			)
		}
		item.Status = stStatus
		normalizedItems = append(normalizedItems, item)
	}

	isUpdate, err := s.activityAtts.HasRecordsForSchedule(scheduleID)
	if err != nil {
		return nil, utils.ErrInternal
	}

	now := s.now()
	actorCopy := actorID
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txAct := s.activityAtts.WithTx(tx)
		for _, item := range normalizedItems {
			var notePtr *string
			if item.Note != nil {
				trimmed := strings.TrimSpace(*item.Note)
				if trimmed != "" {
					notePtr = &trimmed
				}
			}
			rec := &models.ActivityAttendance{
				ScheduleID:       scheduleID,
				StudentID:        item.StudentID,
				Status:           item.Status,
				Note:             notePtr,
				Source:           models.ActivityAttendanceSourceManualWaliKelas,
				RecordedByUserID: &actorCopy,
				UpdatedAt:        now,
			}
			if err := txAct.Upsert(rec); err != nil {
				return err
			}
		}

		action := ActionActivityAttendanceFilled
		if isUpdate {
			action = ActionActivityAttendanceUpdated
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"schedule_id":    scheduleID,
			"class_id":       schedule.ClassID,
			"activity_name":  schedule.ActivityName,
			"recorded_count": len(normalizedItems),
			"is_update":      isUpdate,
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeActivityAttendance,
			TargetID:   scheduleID,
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

	saved, err := s.activityAtts.FindByScheduleID(scheduleID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	respItems := make([]dto.ActivityAttendanceResponse, 0, len(saved))
	for i := range saved {
		respItems = append(respItems, toActivityAttendanceResponse(&saved[i]))
	}

	return &dto.SubmitActivityAttendanceResponse{
		ScheduleID:    scheduleID,
		RecordedCount: len(respItems),
		IsUpdate:      isUpdate,
		Items:         respItems,
	}, nil
}

// =============================================================================
// F8.3 — Event Listener Auto-Sinkron dari Form Izin/Sakit (Epic 5)
// =============================================================================

// OnLeaveRequestReviewedTx mendengarkan event LEAVE_REQUEST_APPROVED dan
// LEAVE_REQUEST_REJECTED secara decoupled di dalam transaksi yang sama.
// Mencari seluruh jadwal bertipe 'kegiatan' pada tanggal dan class_id siswa,
// lalu upsert idempoten dengan source = 'auto_from_leave_request' yang selalu
// menimpa status manual sebelumnya tanpa memengaruhi perhitungan Alpha Epic 5.
func (s *ActivityAttendanceService) OnLeaveRequestReviewedTx(ctx context.Context, tx *gorm.DB, leaveReq *models.LeaveRequest, now time.Time) error {
	if tx == nil || leaveReq == nil {
		return nil
	}
	txAct := s.activityAtts.WithTx(tx)

	activitySchedules, err := txAct.FindActivitySchedulesByClassAndDate(leaveReq.ClassID, leaveReq.Date)
	if err != nil {
		return err
	}
	if len(activitySchedules) == 0 {
		return nil
	}

	targetStatus := leaveReq.Type // izin atau sakit saat disetujui
	if leaveReq.Status == models.LeaveRequestStatusDitolak {
		targetStatus = models.StudentAttendanceStatusAlpha
	}

	for _, sched := range activitySchedules {
		rec := &models.ActivityAttendance{
			ScheduleID:       sched.ID,
			StudentID:        leaveReq.StudentID,
			Status:           targetStatus,
			Note:             nil,
			Source:           models.ActivityAttendanceSourceAutoFromLeaveRequest,
			RecordedByUserID: nil, // NULL sesuai 028_activity_attendances.sql
			UpdatedAt:        now,
		}
		if err := txAct.Upsert(rec); err != nil {
			return err
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"leave_request_id": leaveReq.ID,
			"schedule_id":      sched.ID,
			"student_id":       leaveReq.StudentID,
			"class_id":         leaveReq.ClassID,
			"status":           targetStatus,
			"source":           models.ActivityAttendanceSourceAutoFromLeaveRequest,
		})
		if err != nil {
			return err
		}
		if err := s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    0, // NULL = proses otomatis event listener
			TargetType: TargetTypeActivityAttendance,
			TargetID:   sched.ID,
			Action:     ActionActivityAttendanceAutoFilled,
			Snapshot:   snapshot,
		}); err != nil {
			return err
		}
	}

	return nil
}

// =============================================================================
// F8.4 — Lihat, Filter & Koreksi Lintas Sekolah
// =============================================================================

// List mengambil daftar absensi kegiatan dengan filter & scoping role (F8.4).
func (s *ActivityAttendanceService) List(ctx context.Context, actorID int64, actorRoles []string, filter dto.ActivityAttendanceListFilter) (*dto.ActivityAttendanceListResponse, error) {
	if err := s.ensureAllowedEpic8Role(actorRoles); err != nil {
		return nil, err
	}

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
		ActivityName: strings.TrimSpace(filter.ActivityName),
		Status:       status,
	}

	if err := s.applyScoping(actorID, &params); err != nil {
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

// Correct mengoreksi satu baris absensi kegiatan oleh Admin / Waka Kurikulum
// dengan alasan_koreksi wajib dan optimistic locking updated_at (F8.4).
func (s *ActivityAttendanceService) Correct(ctx context.Context, actorID int64, actorRoles []string, id int64, req dto.CorrectActivityAttendanceRequest) (*dto.ActivityAttendanceResponse, error) {
	if err := s.ensureAllowedEpic8Role(actorRoles); err != nil {
		return nil, err
	}
	if req.UpdatedAt == nil {
		return nil, validationError("updated_at", utils.FieldRequired, "updated_at wajib diisi")
	}

	targetStatus := strings.ToLower(strings.TrimSpace(req.Status))
	if !isValidStudentAttendanceStatus(targetStatus) {
		return nil, validationError("status", utils.FieldInvalidStatus, "status harus hadir, izin, sakit, alpha, atau dispensasi")
	}

	reason := strings.TrimSpace(req.AlasanKoreksi)
	if reason == "" {
		return nil, validationError("alasan_koreksi", utils.FieldRequired, "alasan_koreksi wajib diisi")
	}

	now := s.now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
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
			"status":              targetStatus,
			"note":                reason,
			"source":              models.ActivityAttendanceSourceManualCorrection,
			"recorded_by_user_id": actorID,
			"updated_at":          now,
		}

		rows, err := txAct.Update(id, locked.UpdatedAt, updates)
		if err != nil {
			return err
		}
		if rows == 0 {
			return utils.ErrStaleData
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"id":             id,
			"schedule_id":    locked.ScheduleID,
			"student_id":     locked.StudentID,
			"status_before":  locked.Status,
			"status_after":   targetStatus,
			"source_before":  locked.Source,
			"source_after":   models.ActivityAttendanceSourceManualCorrection,
			"alasan_koreksi": reason,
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
// F8.5 — Rekap & Export Excel (GET /activity-attendance/export)
// =============================================================================

// ExportExcel mengekspor absensi kegiatan ke .xlsx memakai excelize. Jika hasil
// filter kosong (0 baris), mengembalikan nil bytes agar controller mengirim respons
// pesan informatif alih-alih file kosong (F8.5).
func (s *ActivityAttendanceService) ExportExcel(ctx context.Context, actorID int64, actorRoles []string, filter dto.ActivityAttendanceListFilter) ([]byte, string, int, error) {
	if err := s.ensureAllowedEpic8Role(actorRoles); err != nil {
		return nil, "", 0, err
	}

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
		ActivityName: strings.TrimSpace(filter.ActivityName),
		Status:       status,
	}
	if err := s.applyScoping(actorID, &params); err != nil {
		return nil, "", 0, err
	}

	items, err := s.activityAtts.ListAllForExport(params)
	if err != nil {
		return nil, "", 0, utils.ErrInternal
	}

	if len(items) == 0 {
		return nil, "", 0, nil
	}

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	const sheetName = "Absensi Kegiatan"
	defaultSheet := f.GetSheetName(0)
	_ = f.SetSheetName(defaultSheet, sheetName)

	headers := []string{
		"Tanggal",
		"Nama Kegiatan",
		"Kelas",
		"Nama Siswa",
		"Status",
		"Sumber Data",
	}
	for colIdx, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 1)
		_ = f.SetCellValue(sheetName, cell, h)
	}

	for idx, item := range items {
		actName := "-"
		if item.Schedule.ActivityName != nil {
			actName = *item.Schedule.ActivityName
		}
		className := "-"
		if item.Schedule.Class != nil {
			className = item.Schedule.Class.Name
		}
		studentName := "-"
		if item.Student.ID > 0 {
			studentName = item.Student.User.Name
		}

		values := []interface{}{
			item.Schedule.ScheduleDate.Format(dateFormatYYYYMMDD),
			actName,
			className,
			studentName,
			item.Status,
			item.Source,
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
		dateFrom.Format(dateFormatYYYYMMDD),
		dateTo.Format(dateFormatYYYYMMDD),
	)
	return buf.Bytes(), filename, len(items), nil
}

// =============================================================================
// Helpers
// =============================================================================

func (s *ActivityAttendanceService) ensureAllowedEpic8Role(actorRoles []string) error {
	if !hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWakaKesiswaan, models.RoleWaliKelas) {
		return utils.ErrForbidden
	}
	return nil
}

func (s *ActivityAttendanceService) applyScoping(actorID int64, params *repositories.ActivityAttendanceListParams) error {
	canViewAll, err := s.permissions.UserHasPermission(actorID, models.PermissionActivityAttendanceViewAll)
	if err != nil {
		return utils.ErrInternal
	}
	if canViewAll {
		return nil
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

func toActivityAttendanceResponse(rec *models.ActivityAttendance) dto.ActivityAttendanceResponse {
	resp := dto.ActivityAttendanceResponse{
		ID:               rec.ID,
		ScheduleID:       rec.ScheduleID,
		StudentID:        rec.StudentID,
		Status:           rec.Status,
		Note:             rec.Note,
		Source:           rec.Source,
		RecordedByUserID: rec.RecordedByUserID,
		UpdatedAt:        rec.UpdatedAt,
	}
	if rec.Schedule.ID > 0 {
		schedResp := toScheduleResponse(&rec.Schedule)
		resp.Schedule = &schedResp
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
	return resp
}
