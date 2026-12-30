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

// Ambang batas peringatan dini akumulasi hari Alpha dalam 1 tahun ajaran (F5.10).
var alphaWarningThresholds = []int16{
	models.AlphaThresholdWarning3,
	models.AlphaThresholdWarning5,
	models.AlphaThresholdWarning9,
}

// LeaveRequestActivitySyncListener adalah listener decoupled (Epic 8 F8.3)
// untuk menyinkronkan approval/rejection Form Izin/Sakit ke absensi kegiatan.
type LeaveRequestActivitySyncListener interface {
	OnLeaveRequestReviewedTx(ctx context.Context, tx *gorm.DB, leaveReq *models.LeaveRequest, now time.Time) error
}

// StudentAttendanceService mengelola seluruh proses bisnis EPIC 5 (Student Attendance F5.1-F5.10).
type StudentAttendanceService struct {
	db                 *gorm.DB
	attendances        *repositories.StudentAttendanceRepository
	teacherAttendances *repositories.TeacherAttendanceRepository
	teacherAttService  *TeacherAttendanceService
	schedules          *repositories.ScheduleRepository
	classes            *repositories.ClassRepository
	teachers           *repositories.TeacherRepository
	students           *repositories.StudentRepository
	permissions        *repositories.PermissionRepository
	audit              AuditLogger
	notifier           *NotificationService
	leaveListeners     []LeaveRequestActivitySyncListener
	now                func() time.Time
}

// SetNotifier menyambungkan NotificationService (Epic 12).
func (s *StudentAttendanceService) SetNotifier(n *NotificationService) {
	s.notifier = n
}

// RegisterLeaveReviewListener mendaftarkan listener event review izin/sakit (Epic 8 F8.3).
func (s *StudentAttendanceService) RegisterLeaveReviewListener(l LeaveRequestActivitySyncListener) {
	if l != nil {
		s.leaveListeners = append(s.leaveListeners, l)
	}
}

// NewStudentAttendanceService membuat instance StudentAttendanceService.
func NewStudentAttendanceService(db *gorm.DB, audit AuditLogger, teacherAttService *TeacherAttendanceService) *StudentAttendanceService {
	if audit == nil {
		audit = NewNoopAuditLogger()
	}
	if teacherAttService == nil {
		teacherAttService = NewTeacherAttendanceService(db, audit)
	}
	return &StudentAttendanceService{
		db:                 db,
		attendances:        repositories.NewStudentAttendanceRepository(db),
		teacherAttendances: repositories.NewTeacherAttendanceRepository(db),
		teacherAttService:  teacherAttService,
		schedules:          repositories.NewScheduleRepository(db),
		classes:            repositories.NewClassRepository(db),
		teachers:           repositories.NewTeacherRepository(db),
		students:           repositories.NewStudentRepository(db),
		permissions:        repositories.NewPermissionRepository(db),
		audit:              audit,
		now:                time.Now,
	}
}

// =============================================================================
// F5.1 & F5.2 — Form Ceklis Absensi Siswa & Submit Absensi (Guru / Fallback Wali Kelas)
// =============================================================================

// GetAttendanceForm menyiapkan daftar siswa kelas pada suatu jadwal pelajaran,
// melakukan pre-fill otomatis dari pengajuan izin/sakit yang sudah disetujui
// Wali Kelas (F5.7), serta memverifikasi gerbang kehadiran guru (F5.1 / F5.2).
func (s *StudentAttendanceService) GetAttendanceForm(ctx context.Context, actorID int64, actorRoles []string, scheduleID int64) (*dto.ScheduleAttendanceFormResponse, error) {
	_ = s.teacherAttService.SyncExpiredUnconfirmedSchedules(ctx)

	schedule, err := s.schedules.FindByID(scheduleID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrScheduleNotFound
		}
		return nil, utils.ErrInternal
	}
	if schedule.ScheduleType != models.ScheduleTypeLesson {
		return nil, utils.ErrScheduleTypeNotSupported
	}

	teacherAtt, err := s.teacherAttendances.FindByScheduleID(scheduleID)
	if err != nil && !errors.Is(err, repositories.ErrNotFound) {
		return nil, utils.ErrInternal
	}

	formMode, canSubmitGate, err := s.resolveScheduleFormAccess(actorID, actorRoles, schedule, teacherAtt, true)
	if err != nil {
		return nil, err
	}

	alreadySubmitted, err := s.attendances.HasManualChecklistSubmission(scheduleID)
	if err != nil {
		return nil, utils.ErrInternal
	}

	classStudents, err := s.students.ListByClassID(schedule.ClassID)
	if err != nil {
		return nil, utils.ErrInternal
	}

	existingAttendances, err := s.attendances.FindAttendancesByScheduleID(scheduleID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	attByStudent := make(map[int64]models.StudentAttendance, len(existingAttendances))
	for _, att := range existingAttendances {
		attByStudent[att.StudentID] = att
	}

	leaveRequests, err := s.attendances.FindLeaveRequestsByClassAndDate(schedule.ClassID, schedule.ScheduleDate)
	if err != nil {
		return nil, utils.ErrInternal
	}
	leaveByStudent := make(map[int64]models.LeaveRequest, len(leaveRequests))
	for _, lr := range leaveRequests {
		leaveByStudent[lr.StudentID] = lr
	}

	dispByStudent := make(map[int64]string)
	if dispRows, dispErr := repositories.NewDispensationRepository(s.db).FindActiveByClassAndDate(schedule.ClassID, schedule.ScheduleDate); dispErr == nil {
		for _, d := range dispRows {
			dispByStudent[d.StudentID] = d.Status
		}
	}

	leaveTimeByStudent := make(map[int64]string)
	if letterRows, lErr := s.attendances.FindPermissionLettersByClassAndDate(schedule.ClassID, schedule.ScheduleDate); lErr == nil {
		for _, pl := range letterRows {
			if pl.LeaveTime != nil && strings.TrimSpace(*pl.LeaveTime) != "" {
				if _, exists := leaveTimeByStudent[pl.StudentID]; !exists {
					leaveTimeByStudent[pl.StudentID] = normalizeTimeDB(*pl.LeaveTime)
				}
			}
		}
	}

	studentItems := make([]dto.AttendanceFormStudentItem, 0, len(classStudents))
	for _, st := range classStudents {
		item := dto.AttendanceFormStudentItem{
			StudentID: st.ID,
			UserID:    st.UserID,
			Name:      st.User.Name,
			NISN:      st.NISN,
			Status:    models.StudentAttendanceStatusHadir,
		}
		if dStatus, hasDisp := dispByStudent[st.ID]; hasDisp {
			stCopy := dStatus
			item.DispensationStatus = &stCopy
		}
		if lt, hasLeaveTime := leaveTimeByStudent[st.ID]; hasLeaveTime {
			ltCopy := lt
			item.LeaveTime = &ltCopy
		}

		if lr, hasLeave := leaveByStudent[st.ID]; hasLeave {
			lrID := lr.ID
			lrStatus := lr.Status
			item.LeaveRequestID = &lrID
			item.LeaveRequestStatus = &lrStatus
			if lr.Status == models.LeaveRequestStatusDisetujui {
				item.Status = lr.Type // izin atau sakit
				src := models.StudentAttendanceSourceAutoFromLeaveRequest
				item.Source = &src
				item.IsLockedByLeaveRequest = true
			}
		}

		if att, hasAtt := attByStudent[st.ID]; hasAtt {
			attID := att.ID
			src := att.Source
			upd := att.UpdatedAt
			item.AttendanceID = &attID
			item.Status = att.Status
			item.Source = &src
			item.Note = att.Note
			item.UpdatedAt = &upd
			if att.Source == models.StudentAttendanceSourceAutoFromLeaveRequest && item.LeaveRequestStatus != nil && *item.LeaveRequestStatus == models.LeaveRequestStatusDisetujui {
				item.IsLockedByLeaveRequest = true
			}
		}

		studentItems = append(studentItems, item)
	}

	var teacherAttResp *dto.TeacherAttendanceResponse
	if teacherAtt != nil {
		converted := toTeacherAttendanceResponse(teacherAtt)
		teacherAttResp = &converted
	}

	return &dto.ScheduleAttendanceFormResponse{
		Schedule:          toScheduleResponse(schedule),
		TeacherAttendance: teacherAttResp,
		FormMode:          formMode,
		IsAlreadyRecorded: alreadySubmitted,
		CanSubmit:         canSubmitGate && !alreadySubmitted,
		Students:          studentItems,
	}, nil
}

// SubmitScheduleAttendances menyimpan hasil ceklis absensi siswa untuk satu
// jadwal pelajaran oleh Guru Mapel (F5.1) atau Fallback Wali Kelas (F5.2),
// lalu menjalankan perhitungan ulang akumulasi Alpha harian (F5.10).
func (s *StudentAttendanceService) SubmitScheduleAttendances(ctx context.Context, actorID int64, actorRoles []string, scheduleID int64, req dto.SubmitScheduleAttendancesRequest) (*dto.SubmitScheduleAttendancesResponse, error) {
	return s.submitScheduleAttendances(ctx, actorID, actorRoles, scheduleID, req, false)
}

// SubmitScheduleAttendancesFallback menangani POST /api/v1/schedules/:id/attendances/fallback
// (F5.2). Hanya Wali Kelas pemilik jadwal yang boleh mengisi, setelah jam pelajaran
// selesai, guru tidak hadir, dan masih dalam batas 7 hari kalender.
func (s *StudentAttendanceService) SubmitScheduleAttendancesFallback(ctx context.Context, actorID int64, actorRoles []string, scheduleID int64, req dto.SubmitScheduleAttendancesRequest) (*dto.SubmitScheduleAttendancesResponse, error) {
	return s.submitScheduleAttendances(ctx, actorID, actorRoles, scheduleID, req, true)
}

func (s *StudentAttendanceService) submitScheduleAttendances(ctx context.Context, actorID int64, actorRoles []string, scheduleID int64, req dto.SubmitScheduleAttendancesRequest, requireFallback bool) (*dto.SubmitScheduleAttendancesResponse, error) {
	_ = s.teacherAttService.SyncExpiredUnconfirmedSchedules(ctx)

	if len(req.Items) == 0 {
		return nil, validationError("items", utils.FieldRequired, "items absensi siswa tidak boleh kosong")
	}

	schedule, err := s.schedules.FindByID(scheduleID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrScheduleNotFound
		}
		return nil, utils.ErrInternal
	}
	if schedule.ScheduleType != models.ScheduleTypeLesson {
		return nil, utils.ErrScheduleTypeNotSupported
	}

	teacherAtt, err := s.teacherAttendances.FindByScheduleID(scheduleID)
	if err != nil && !errors.Is(err, repositories.ErrNotFound) {
		return nil, utils.ErrInternal
	}

	source, canSubmit, err := s.resolveScheduleFormAccess(actorID, actorRoles, schedule, teacherAtt, !requireFallback && hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum))
	if err != nil {
		return nil, err
	}
	if !canSubmit {
		return nil, utils.ErrAttendanceFormNotAvailable
	}
	if requireFallback && source != models.StudentAttendanceSourceFallbackWaliKelas {
		return nil, utils.ErrForbidden.WithMessage("Endpoint fallback hanya dapat digunakan oleh Wali Kelas setelah jam pelajaran selesai tanpa kehadiran guru")
	}

	correctionReason := strings.TrimSpace(req.CorrectionReason)
	if source == models.StudentAttendanceSourceManualEdit && correctionReason == "" {
		return nil, validationError("correction_reason", utils.FieldRequired, "correction_reason wajib diisi untuk input absensi oleh Admin/Waka Kurikulum")
	}

	alreadySubmitted, err := s.attendances.HasManualChecklistSubmission(scheduleID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	if alreadySubmitted {
		return nil, utils.ErrAttendanceAlreadyRecorded
	}

	classObj, err := s.classes.FindByID(schedule.ClassID)
	if err != nil {
		return nil, utils.ErrInternal
	}

	classStudents, err := s.students.ListByClassID(schedule.ClassID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	classStudentMap := make(map[int64]models.Student, len(classStudents))
	for _, st := range classStudents {
		classStudentMap[st.ID] = st
	}

	// Validasi seluruh item yang dikirim.
	submittedByStudent := make(map[int64]dto.SubmitStudentAttendanceItem, len(req.Items))
	for idx, item := range req.Items {
		if _, ok := classStudentMap[item.StudentID]; !ok {
			return nil, utils.ErrStudentOutOfScope.WithField(
				fmt.Sprintf("items[%d].student_id", idx),
				utils.CodeStudentOutOfScope,
				"Siswa tidak terdaftar pada kelas jadwal ini",
			)
		}
		if _, dup := submittedByStudent[item.StudentID]; dup {
			return nil, validationError(
				fmt.Sprintf("items[%d].student_id", idx),
				utils.FieldInvalidID,
				"student_id duplikat pada daftar absensi",
			)
		}
		stStatus := strings.ToLower(strings.TrimSpace(item.Status))
		if !isValidStudentAttendanceStatus(stStatus) {
			return nil, validationError(
				fmt.Sprintf("items[%d].status", idx),
				utils.FieldInvalidStatus,
				"status harus hadir, izin, sakit, alpha, atau dispensasi",
			)
		}
		if item.Note != nil && len([]rune(strings.TrimSpace(*item.Note))) > 500 {
			return nil, validationError(
				fmt.Sprintf("items[%d].note", idx),
				utils.FieldTooLong,
				"note maksimal 500 karakter",
			)
		}
		item.Status = stStatus
		submittedByStudent[item.StudentID] = item
	}

	// Wajib seluruh siswa aktif di kelas memiliki status absensi (F5.1).
	for _, st := range classStudents {
		if _, ok := submittedByStudent[st.ID]; !ok {
			return nil, validationError("items", utils.FieldRequired, fmt.Sprintf("Status absensi untuk siswa %s wajib diisi", st.User.Name))
		}
	}

	// Muat pengajuan izin/sakit yang sudah disetujui Wali Kelas pada tanggal jadwal ini.
	leaveRequests, err := s.attendances.FindLeaveRequestsByClassAndDate(schedule.ClassID, schedule.ScheduleDate)
	if err != nil {
		return nil, utils.ErrInternal
	}
	approvedLeaveByStudent := make(map[int64]models.LeaveRequest)
	for _, lr := range leaveRequests {
		if lr.Status == models.LeaveRequestStatusDisetujui {
			approvedLeaveByStudent[lr.StudentID] = lr
		}
	}

	now := s.now()
	affectedStudentIDs := make([]int64, 0, len(classStudents))

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txAtt := s.attendances.WithTx(tx)

		// Pastikan seluruh siswa di kelas jadwal ini tercatat (default hadir bila tidak disebut eksplisit),
		// sementara siswa dengan izin/sakit disetujui tetap terkunci sesuai pengajuannya (F5.1 & F5.7).
		for _, st := range classStudents {
			status := models.StudentAttendanceStatusHadir
			recSource := source
			var notePtr *string

			if subItem, ok := submittedByStudent[st.ID]; ok {
				status = subItem.Status
				if subItem.Note != nil {
					trimmed := strings.TrimSpace(*subItem.Note)
					if trimmed != "" {
						notePtr = &trimmed
					}
				}
			} else if approvedLR, hasApproved := approvedLeaveByStudent[st.ID]; hasApproved {
				status = approvedLR.Type
				recSource = models.StudentAttendanceSourceAutoFromLeaveRequest
			}

			rec := &models.StudentAttendance{
				ScheduleID: schedule.ID,
				StudentID:  st.ID,
				Status:     status,
				Source:     recSource,
				CreatedBy:  actorID,
				UpdatedBy:  actorID,
				Note:       notePtr,
				UpdatedAt:  now,
			}
			if err := txAtt.UpsertStudentAttendance(rec); err != nil {
				return err
			}
			affectedStudentIDs = append(affectedStudentIDs, st.ID)
		}

		// Jika submitted hanya berisi siswa yang tidak ada di classStudents (tidak mungkin karena sudah dicek),
		// atau jika classStudents kosong tapi req.Items ada (sudah tertolak di atas).
		for _, studentID := range affectedStudentIDs {
			if err := s.recomputeStudentAlphaOnDateTx(ctx, tx, studentID, schedule.ClassID, classObj.AcademicYearID, schedule.ScheduleDate, now); err != nil {
				return err
			}
		}

		snapshotData := map[string]interface{}{
			"schedule_id":    schedule.ID,
			"class_id":       schedule.ClassID,
			"date":           schedule.ScheduleDate.Format(dateFormatYYYYMMDD),
			"source":         source,
			"recorded_count": len(affectedStudentIDs),
		}
		if correctionReason != "" {
			snapshotData["correction_reason"] = correctionReason
		}
		snapshot, err := marshalAuditSnapshot(snapshotData)
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeStudentAttendance,
			TargetID:   schedule.ID,
			Action:     ActionAttendanceRecorded,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	savedRecords, err := s.attendances.FindAttendancesByScheduleID(schedule.ID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	respItems := make([]dto.StudentAttendanceResponse, 0, len(savedRecords))
	for i := range savedRecords {
		respItems = append(respItems, toStudentAttendanceResponse(&savedRecords[i]))
	}

	return &dto.SubmitScheduleAttendancesResponse{
		ScheduleID:    schedule.ID,
		Source:        source,
		RecordedCount: len(respItems),
		Items:         respItems,
	}, nil
}

// resolveScheduleFormAccess memeriksa gerbang antara Epic 6 dan Epic 5:
//   - F5.1 (Guru Mapel): hanya terbuka bila teacher_attendances untuk schedule_id
//     sudah berstatus hadir/guru_pengganti DAN confirmed_teacher_id == teacher.ID pemanggil.
//   - F5.2 (Wali Kelas Fallback): hanya terbuka untuk Wali Kelas dari schedule.ClassID
//     SETELAH jam selesai pelajaran lewat DAN guru tidak hadir (belum ada konfirmasi hadir/pengganti).
func (s *StudentAttendanceService) resolveScheduleFormAccess(
	actorID int64,
	actorRoles []string,
	schedule *models.Schedule,
	teacherAtt *models.TeacherAttendance,
	allowReadOnlyAdmin bool,
) (string, bool, error) {
	isConfirmedPresent := teacherAtt != nil &&
		(teacherAtt.Status == models.TeacherAttendanceStatusHadir || teacherAtt.Status == models.TeacherAttendanceStatusGuruPengganti) &&
		teacherAtt.ConfirmedTeacherID != nil

	// 1. Cek apakah pemanggil adalah Guru Mapel yang mengonfirmasi kehadiran pada jadwal ini (F5.1).
	if hasAnyRole(actorRoles, models.RoleGuruMapel) {
		teacher, err := s.teachers.FindByUserID(actorID)
		if err == nil && isConfirmedPresent && *teacherAtt.ConfirmedTeacherID == teacher.ID {
			if !s.isWithinFallbackWindow(schedule) {
				return "", false, utils.ErrFallbackWindowExpired
			}
			return models.StudentAttendanceSourceCeklisGuru, true, nil
		}
	}

	// 2. Cek apakah pemanggil adalah Wali Kelas untuk F5.2 Fallback.
	if hasAnyRole(actorRoles, models.RoleWaliKelas) {
		waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
		if err != nil {
			return "", false, utils.ErrInternal
		}
		if containsInt64(waliClassIDs, schedule.ClassID) {
			if isConfirmedPresent {
				return "", false, utils.ErrAttendanceFormNotAvailable.WithMessage("Guru pengampu sudah mengonfirmasi kehadiran; input absensi dilakukan oleh guru tersebut")
			}
			if !s.hasScheduleEnded(schedule) {
				return "", false, utils.ErrAttendanceFormNotAvailable.WithMessage("Input absensi fallback Wali Kelas baru terbuka setelah jam pelajaran selesai tanpa kehadiran guru")
			}
			if !s.isWithinFallbackWindow(schedule) {
				return "", false, utils.ErrFallbackWindowExpired
			}
			return models.StudentAttendanceSourceFallbackWaliKelas, true, nil
		}
	}

	// 3. Admin / Waka Kurikulum: dapat melihat form read-only, atau mengisi absensi terlewat > 7 hari / fallback (FP-06).
	if allowReadOnlyAdmin && hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum) {
		if !s.isWithinFallbackWindow(schedule) {
			return models.StudentAttendanceSourceManualEdit, true, nil
		}
		mode := models.StudentAttendanceSourceCeklisGuru
		if !isConfirmedPresent {
			mode = models.StudentAttendanceSourceFallbackWaliKelas
		}
		return mode, false, nil
	}

	return "", false, utils.ErrAttendanceFormNotAvailable
}

// isWithinFallbackWindow memastikan tanggal jadwal tidak lebih lama dari 7 hari
// kalender ke belakang (hari ini dan maksimal H-7 masih diperbolehkan).
func (s *StudentAttendanceService) isWithinFallbackWindow(schedule *models.Schedule) bool {
	now := s.now().In(jakartaLocation())
	todayDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())
	schedDate := time.Date(schedule.ScheduleDate.Year(), schedule.ScheduleDate.Month(), schedule.ScheduleDate.Day(), 0, 0, 0, 0, jakartaLocation())
	return !schedDate.Before(todayDate.AddDate(0, 0, -7))
}

func (s *StudentAttendanceService) hasScheduleEnded(schedule *models.Schedule) bool {
	now := s.now().In(jakartaLocation())
	todayDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())
	schedDate := time.Date(schedule.ScheduleDate.Year(), schedule.ScheduleDate.Month(), schedule.ScheduleDate.Day(), 0, 0, 0, 0, jakartaLocation())

	if schedDate.Before(todayDate) {
		return true
	}
	if schedDate.After(todayDate) {
		return false
	}
	nowHHMM := now.Format("15:04")
	endHHMM := normalizeTimeDB(schedule.EndTime)
	return nowHHMM > endHHMM
}

// =============================================================================
// F5.3 — Ubah Status Absensi Siswa (PATCH /api/v1/attendances/{id})
// =============================================================================

// UpdateAttendance mengubah status absensi siswa pada satu jadwal dengan
// optimistic locking updated_at, validasi cakupan role & batas hari, serta
// menghitung ulang akumulasi Alpha harian (F5.3 & F5.10).
func (s *StudentAttendanceService) UpdateAttendance(ctx context.Context, actorID int64, actorRoles []string, id int64, req dto.UpdateStudentAttendanceRequest) (*dto.StudentAttendanceResponse, error) {
	if req.UpdatedAt == nil {
		return nil, validationError("updated_at", utils.FieldRequired, "updated_at wajib diisi")
	}

	targetStatus := strings.ToLower(strings.TrimSpace(req.Status))
	if !isValidStudentAttendanceStatus(targetStatus) {
		return nil, validationError("status", utils.FieldInvalidStatus, "status harus hadir, izin, sakit, alpha, atau dispensasi")
	}

	var notePtr *string
	if req.Note != nil {
		trimmed := strings.TrimSpace(*req.Note)
		if len([]rune(trimmed)) > 500 {
			return nil, validationError("note", utils.FieldTooLong, "note maksimal 500 karakter")
		}
		if trimmed != "" {
			notePtr = &trimmed
		}
	}

	now := s.now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txAtt := s.attendances.WithTx(tx)
		txSchedules := s.schedules.WithTx(tx)

		locked, err := txAtt.FindAttendanceByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrAttendanceNotFound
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

		if err := s.authorizeAttendanceEdit(actorID, actorRoles, locked, schedule); err != nil {
			return err
		}

		nextSource := models.StudentAttendanceSourceManualEdit
		if locked.Source == models.AttendanceSourceManualGuru &&
			locked.CreatedBy == actorID &&
			!hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWaliKelas) {
			nextSource = models.AttendanceSourceManualGuru
		}
		updates := map[string]interface{}{
			"status":     targetStatus,
			"source":     nextSource,
			"updated_by": actorID,
			"updated_at": now,
		}
		if req.Note != nil {
			updates["note"] = notePtr
		}

		rows, err := txAtt.UpdateAttendance(id, locked.UpdatedAt, updates)
		if err != nil {
			return err
		}
		if rows == 0 {
			return utils.ErrStaleData
		}

		if err := s.recomputeStudentAlphaOnDateTx(ctx, tx, locked.StudentID, locked.ClassID, locked.AcademicYearID, schedule.ScheduleDate, now); err != nil {
			return err
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"id":            id,
			"schedule_id":   locked.ScheduleID,
			"student_id":    locked.StudentID,
			"class_id":      locked.ClassID,
			"status_before": locked.Status,
			"status_after":  targetStatus,
			"source_before": locked.Source,
			"source_after":  models.StudentAttendanceSourceManualEdit,
			"note_before":   locked.Note,
			"note_after":    updates["note"],
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeStudentAttendance,
			TargetID:   id,
			Action:     ActionAttendanceUpdated,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	updated, err := s.attendances.FindAttendanceByID(id)
	if err != nil {
		return nil, utils.ErrInternal
	}
	resp := toStudentAttendanceResponse(updated)
	return &resp, nil
}

func (s *StudentAttendanceService) authorizeAttendanceEdit(actorID int64, actorRoles []string, rec *models.StudentAttendance, schedule *models.Schedule) error {
	// Admin & Waka Kurikulum dapat mengedit seluruh sekolah tanpa batas hari.
	if hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum) {
		return nil
	}

	// Wali Kelas dapat mengedit absensi siswa di kelas perwaliannya dalam semester aktif.
	if hasAnyRole(actorRoles, models.RoleWaliKelas) {
		waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
		if err != nil {
			return utils.ErrInternal
		}
		if containsInt64(waliClassIDs, rec.ClassID) {
			return nil
		}
	}

	// Guru Mapel hanya dapat mengedit ceklis yang ia input sendiri (created_by) DAN pada hari yang sama.
	if hasAnyRole(actorRoles, models.RoleGuruMapel) {
		if rec.CreatedBy != actorID {
			return utils.ErrForbidden.WithMessage("Guru Mapel hanya dapat mengubah absensi yang diinput oleh dirinya sendiri")
		}
		now := s.now().In(jakartaLocation())
		todayDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())
		if !sameDate(schedule.ScheduleDate, todayDate) {
			return utils.ErrForbidden.WithMessage("Guru Mapel hanya dapat mengubah status absensi pada hari yang sama")
		}
		return nil
	}

	return utils.ErrForbidden
}

// =============================================================================
// F5.4 & F5.5 — Lihat Absensi, Rekap, & Export Excel
// =============================================================================

// ListAttendances mengambil daftar absensi siswa berhalaman beserta ringkasan
// statistik hariannya dengan scoping sesuai role (F5.4).
func (s *StudentAttendanceService) ListAttendances(ctx context.Context, actorID int64, actorRoles []string, filter dto.StudentAttendanceListFilter) (*dto.StudentAttendanceListResponse, error) {
	page, limit, err := normalizePageLimit(filter.Page, filter.Limit)
	if err != nil {
		return nil, err
	}

	dateFrom, dateTo, err := s.resolveStudentAttendanceDateRange(filter.Date, filter.DateFrom, filter.DateTo, filter.Preset)
	if err != nil {
		return nil, err
	}

	status := strings.ToLower(strings.TrimSpace(filter.Status))
	if status != "" && !isValidStudentAttendanceStatus(status) {
		return nil, validationError("status", utils.FieldInvalidStatus, "status harus hadir, izin, sakit, alpha, atau dispensasi")
	}

	source := strings.ToLower(strings.TrimSpace(filter.Source))
	if source != "" &&
		source != models.StudentAttendanceSourceCeklisGuru &&
		source != models.StudentAttendanceSourceFallbackWaliKelas &&
		source != models.StudentAttendanceSourceAutoFromLeaveRequest &&
		source != models.StudentAttendanceSourceManualEdit {
		return nil, validationError("source", utils.FieldInvalidStatus, "source tidak valid")
	}

	params := repositories.StudentAttendanceListParams{
		Page:       page,
		Limit:      limit,
		DateFrom:   dateFrom,
		DateTo:     dateTo,
		ClassID:    filter.ClassID,
		ScheduleID: filter.ScheduleID,
		StudentID:  filter.StudentID,
		SubjectID:  filter.SubjectID,
		Status:     status,
		Source:     source,
	}

	if err := s.applyStudentAttendanceScoping(actorID, actorRoles, &params); err != nil {
		return nil, err
	}

	items, total, counts, err := s.attendances.ListAttendances(params)
	if err != nil {
		return nil, utils.ErrInternal
	}

	respItems := make([]dto.StudentAttendanceResponse, 0, len(items))
	for i := range items {
		respItems = append(respItems, toStudentAttendanceResponse(&items[i]))
	}

	totalAll := counts.Hadir + counts.Izin + counts.Sakit + counts.Alpha + counts.Dispensasi
	return &dto.StudentAttendanceListResponse{
		Items: respItems,
		Summary: dto.StudentAttendanceSummaryStats{
			Total:      totalAll,
			Hadir:      counts.Hadir,
			Izin:       counts.Izin,
			Sakit:      counts.Sakit,
			Alpha:      counts.Alpha,
			Dispensasi: counts.Dispensasi,
		},
		DateFrom: dateFrom.Format(dateFormatYYYYMMDD),
		DateTo:   dateTo.Format(dateFormatYYYYMMDD),
		Meta:     buildPaginationMeta(page, limit, total),
	}, nil
}

// RecapAttendances mengambil rekap absensi per siswa dalam rentang tanggal
// beserta total hari Alpha dan ambang peringatan dini (F5.5 & F5.10).
func (s *StudentAttendanceService) RecapAttendances(ctx context.Context, actorID int64, actorRoles []string, filter dto.StudentAttendanceListFilter) (*dto.StudentAttendanceRecapResponse, error) {
	page, limit, err := normalizePageLimit(filter.Page, filter.Limit)
	if err != nil {
		return nil, err
	}

	dateFrom, dateTo, err := s.resolveStudentAttendanceDateRange(filter.Date, filter.DateFrom, filter.DateTo, filter.Preset)
	if err != nil {
		return nil, err
	}

	params := repositories.StudentAttendanceListParams{
		Page:      page,
		Limit:     limit,
		DateFrom:  dateFrom,
		DateTo:    dateTo,
		ClassID:   filter.ClassID,
		StudentID: filter.StudentID,
	}
	if err := s.applyStudentAttendanceScoping(actorID, actorRoles, &params); err != nil {
		return nil, err
	}

	rows, total, counts, err := s.attendances.RecapByStudents(params)
	if err != nil {
		return nil, utils.ErrInternal
	}

	items := make([]dto.StudentAttendanceRecapItem, 0, len(rows))
	for _, row := range rows {
		totalSessions := row.HadirSessions + row.IzinSessions + row.SakitSessions + row.AlphaSessions + row.DispensasiSessions
		var rate float64
		if totalSessions > 0 {
			rate = float64(row.HadirSessions+row.DispensasiSessions) * 100.0 / float64(totalSessions)
		}
		items = append(items, dto.StudentAttendanceRecapItem{
			StudentID:                  row.StudentID,
			UserID:                     row.UserID,
			StudentName:                row.StudentName,
			NISN:                       row.NISN,
			ClassID:                    row.ClassID,
			ClassName:                  row.ClassName,
			HadirSessions:              row.HadirSessions,
			IzinSessions:               row.IzinSessions,
			SakitSessions:              row.SakitSessions,
			AlphaSessions:              row.AlphaSessions,
			DispensasiSessions:         row.DispensasiSessions,
			TotalSessions:              totalSessions,
			AttendanceRatePercent:      roundTwoDecimals(rate),
			AlphaDaysInRange:           row.AlphaDaysInRange,
			TotalAlphaDaysAcademicYear: row.TotalAlphaDaysAcademicYear,
			LatestWarningThreshold:     row.LatestWarningThreshold,
		})
	}

	totalAll := counts.Hadir + counts.Izin + counts.Sakit + counts.Alpha + counts.Dispensasi
	return &dto.StudentAttendanceRecapResponse{
		Items: items,
		Summary: dto.StudentAttendanceSummaryStats{
			Total:      totalAll,
			Hadir:      counts.Hadir,
			Izin:       counts.Izin,
			Sakit:      counts.Sakit,
			Alpha:      counts.Alpha,
			Dispensasi: counts.Dispensasi,
		},
		DateFrom: dateFrom.Format(dateFormatYYYYMMDD),
		DateTo:   dateTo.Format(dateFormatYYYYMMDD),
		Meta:     buildPaginationMeta(page, limit, total),
	}, nil
}

// ExportAttendances mengekspor rekap absensi siswa ke file Excel (.xlsx) dan
// mencatat event ATTENDANCE_EXPORTED ke activity_logs (F5.5).
func (s *StudentAttendanceService) ExportAttendances(ctx context.Context, actorID int64, actorRoles []string, filter dto.StudentAttendanceListFilter) ([]byte, string, error) {
	dateFrom, dateTo, err := s.resolveStudentAttendanceDateRange(filter.Date, filter.DateFrom, filter.DateTo, filter.Preset)
	if err != nil {
		return nil, "", err
	}

	params := repositories.StudentAttendanceListParams{
		Page:      1,
		Limit:     0, // tanpa batas halaman untuk export
		DateFrom:  dateFrom,
		DateTo:    dateTo,
		ClassID:   filter.ClassID,
		StudentID: filter.StudentID,
	}
	if err := s.applyStudentAttendanceScoping(actorID, actorRoles, &params); err != nil {
		return nil, "", err
	}

	rows, _, _, err := s.attendances.RecapByStudents(params)
	if err != nil {
		return nil, "", utils.ErrInternal
	}

	excelRows := make([][]string, 0, len(rows)+1)
	excelRows = append(excelRows, []string{
		"No",
		"NISN",
		"Nama Siswa",
		"Kelas",
		"Sesi Hadir",
		"Sesi Izin",
		"Sesi Sakit",
		"Sesi Alpha",
		"Sesi Dispensasi",
		"Total Sesi",
		"Persentase Kehadiran (%)",
		"Hari Alpha (Periode)",
		"Total Hari Alpha (Tahun Ajaran)",
		"Status Peringatan Dini",
	})

	for idx, rRow := range rows {
		totalSessions := rRow.HadirSessions + rRow.IzinSessions + rRow.SakitSessions + rRow.AlphaSessions + rRow.DispensasiSessions
		var rate float64
		if totalSessions > 0 {
			rate = float64(rRow.HadirSessions+rRow.DispensasiSessions) * 100.0 / float64(totalSessions)
		}
		warningLabel := "-"
		if rRow.LatestWarningThreshold != nil {
			warningLabel = fmt.Sprintf("Peringatan %d Hari Alpha", *rRow.LatestWarningThreshold)
		}

		excelRows = append(excelRows, []string{
			fmt.Sprintf("%d", idx+1),
			rRow.NISN,
			rRow.StudentName,
			rRow.ClassName,
			fmt.Sprintf("%d", rRow.HadirSessions),
			fmt.Sprintf("%d", rRow.IzinSessions),
			fmt.Sprintf("%d", rRow.SakitSessions),
			fmt.Sprintf("%d", rRow.AlphaSessions),
			fmt.Sprintf("%d", rRow.DispensasiSessions),
			fmt.Sprintf("%d", totalSessions),
			fmt.Sprintf("%.2f", roundTwoDecimals(rate)),
			fmt.Sprintf("%d", rRow.AlphaDaysInRange),
			fmt.Sprintf("%d", rRow.TotalAlphaDaysAcademicYear),
			warningLabel,
		})
	}

	content, err := utils.BuildXLSX("Rekap Absensi Siswa", excelRows)
	if err != nil {
		return nil, "", utils.ErrInternal
	}

	_ = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"date_from":     dateFrom.Format(dateFormatYYYYMMDD),
			"date_to":       dateTo.Format(dateFormatYYYYMMDD),
			"class_id":      filter.ClassID,
			"student_count": len(rows),
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeStudentAttendance,
			TargetID:   0,
			Action:     ActionAttendanceExported,
			Snapshot:   snapshot,
		})
	})

	filename := fmt.Sprintf("rekap_absensi_siswa_%s_sd_%s.xlsx",
		dateFrom.Format(dateFormatYYYYMMDD),
		dateTo.Format(dateFormatYYYYMMDD),
	)
	return content, filename, nil
}

// =============================================================================
// F5.6, F5.7, F5.9 — Pengajuan & Verifikasi Izin/Sakit Siswa
// =============================================================================

// SubmitLeaveRequest mencatat pengajuan izin/sakit baru oleh Siswa atau Siswa Inti
// untuk dirinya sendiri pada hari ini sebelum pukul 09:00 WIB (F5.6).
func (s *StudentAttendanceService) SubmitLeaveRequest(ctx context.Context, actorID int64, req dto.SubmitLeaveRequestPayload) (*dto.LeaveRequestResponse, error) {
	student, err := s.students.FindByUserID(actorID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrForbidden.WithMessage("Akun Anda tidak terdaftar sebagai siswa")
		}
		return nil, utils.ErrInternal
	}
	if student.ClassID == nil {
		return nil, utils.ErrForbidden.WithMessage("Akun siswa belum ditempatkan pada kelas aktif")
	}

	leaveType := strings.ToLower(strings.TrimSpace(req.Type))
	if leaveType != models.LeaveRequestTypeIzin && leaveType != models.LeaveRequestTypeSakit {
		return nil, validationError("type", utils.FieldInvalidStatus, "type harus izin atau sakit")
	}

	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return nil, validationError("reason", utils.FieldRequired, "Alasan izin/sakit wajib diisi")
	}
	if len([]rune(reason)) > 500 {
		return nil, validationError("reason", utils.FieldTooLong, "Alasan izin/sakit maksimal 500 karakter")
	}

	evidenceURL := strings.TrimSpace(req.EvidenceFileURL)
	if evidenceURL == "" {
		return nil, utils.ErrEvidenceFileRequired.WithField("evidence_file", utils.CodeEvidenceFileRequired, "Bukti foto atau dokumen PDF wajib dilampirkan")
	}
	if !isValidUploadedEvidencePath(evidenceURL) {
		return nil, utils.ErrEvidenceFileInvalid.WithField("evidence_file", utils.CodeEvidenceFileInvalid, "Bukti wajib berupa file gambar/PDF yang diunggah ke server")
	}

	now := s.now().In(jakartaLocation())
	todayDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())

	rawStart := strings.TrimSpace(req.Date)
	if rawStart == "" {
		rawStart = strings.TrimSpace(req.StartDate)
	}
	targetDate := todayDate
	if rawStart != "" {
		parsedDate, err := parseDateField("date", rawStart)
		if err != nil {
			return nil, err
		}
		targetDate = parsedDate
	}

	var endDatePtr *time.Time
	var startTimePtr, endTimePtr *string

	if leaveType == models.LeaveRequestTypeIzin {
		// FP-02: Izin boleh diajukan mulai H-1 (hari ini atau tanggal mendatang).
		if targetDate.Before(todayDate) {
			return nil, validationError("date", utils.FieldInvalidDate, "Pengajuan izin tidak boleh untuk tanggal yang sudah lewat")
		}
		if sameDate(targetDate, todayDate) && now.Hour() >= 9 {
			return nil, utils.ErrLeaveRequestDeadlinePassed
		}
		stTrim := strings.TrimSpace(req.StartTime)
		etTrim := strings.TrimSpace(req.EndTime)
		if stTrim != "" || etTrim != "" {
			stNorm, okS := normalizeTimeHHMM(stTrim)
			if !okS {
				return nil, validationError("start_time", utils.FieldInvalidTime, "start_time harus berformat HH:MM")
			}
			etNorm, okE := normalizeTimeHHMM(etTrim)
			if !okE {
				return nil, validationError("end_time", utils.FieldInvalidTime, "end_time harus berformat HH:MM")
			}
			if stNorm >= etNorm {
				return nil, validationError("end_time", utils.FieldInvalidTimeRange, "end_time harus lebih besar dari start_time")
			}
			stDB := stNorm + ":00"
			etDB := etNorm + ":00"
			startTimePtr = &stDB
			endTimePtr = &etDB
		}
		if rawEnd := strings.TrimSpace(req.EndDate); rawEnd != "" {
			parsedEnd, err := parseDateField("end_date", rawEnd)
			if err != nil {
				return nil, err
			}
			if parsedEnd.Before(targetDate) {
				return nil, validationError("end_date", utils.FieldInvalidDateRange, "end_date tidak boleh lebih awal dari tanggal mulai")
			}
			endDatePtr = &parsedEnd
		}
	} else {
		// FP-03: Sakit terkunci mulai hari ini, durasi inklusif maksimal 3 hari kalender.
		if !sameDate(targetDate, todayDate) {
			return nil, validationError("date", utils.FieldInvalidDate, "Pengajuan izin sakit harus dimulai pada tanggal hari ini")
		}
		if now.Hour() >= 9 {
			return nil, utils.ErrLeaveRequestDeadlinePassed
		}
		endDate := targetDate
		if rawEnd := strings.TrimSpace(req.EndDate); rawEnd != "" {
			parsedEnd, err := parseDateField("end_date", rawEnd)
			if err != nil {
				return nil, err
			}
			if parsedEnd.Before(targetDate) {
				return nil, validationError("end_date", utils.FieldInvalidDateRange, "end_date tidak boleh lebih awal dari tanggal mulai")
			}
			endDate = parsedEnd
		}
		inclusiveDays := int(endDate.Sub(targetDate).Hours()/24) + 1
		if inclusiveDays > 3 {
			return nil, validationError("end_date", utils.FieldInvalidDateRange, "Pengajuan izin sakit maksimal 3 hari berturut-turut")
		}
		if !sameDate(endDate, targetDate) {
			endCopy := endDate
			endDatePtr = &endCopy
		}
	}

	// F5.6: Pengajuan hanya dapat dilakukan bila ada jadwal KBM aktif atau
	// kegiatan sekolah wajib. Hari libur aktif tidak dianggap hari KBM, namun
	// kegiatan sekolah wajib pada hari libur tetap memperbolehkan pengajuan.
	isHoliday, err := s.attendances.IsSchoolHoliday(targetDate)
	if err != nil {
		return nil, utils.ErrInternal
	}
	lessonSchedules, err := s.attendances.FindLessonSchedulesByClassAndDate(*student.ClassID, targetDate)
	if err != nil {
		return nil, utils.ErrInternal
	}
	hasActivity, err := s.attendances.HasMandatorySchoolActivityOnDate(*student.ClassID, targetDate)
	if err != nil {
		return nil, utils.ErrInternal
	}
	hasActiveLesson := !isHoliday && len(lessonSchedules) > 0
	if !hasActiveLesson && !hasActivity {
		return nil, utils.ErrNoActiveScheduleOnDate
	}

	existing, err := s.attendances.FindActiveLeaveRequestForStudentDate(student.ID, targetDate)
	if err != nil && !errors.Is(err, repositories.ErrNotFound) {
		return nil, utils.ErrInternal
	}
	if existing != nil {
		if existing.Status == models.LeaveRequestStatusDisetujui {
			return nil, utils.ErrLeaveRequestAlreadyApproved
		}
		return nil, utils.ErrLeaveRequestAlreadyActive
	}

	record := &models.LeaveRequest{
		StudentID:       student.ID,
		ClassID:         *student.ClassID,
		Type:            leaveType,
		Date:            targetDate,
		EndDate:         endDatePtr,
		StartTime:       startTimePtr,
		EndTime:         endTimePtr,
		Reason:          reason,
		EvidenceFileURL: evidenceURL,
		Status:          models.LeaveRequestStatusDraft,
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txAtt := s.attendances.WithTx(tx)
		if err := txAtt.CreateLeaveRequest(record); err != nil {
			return err
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"id":                record.ID,
			"student_id":        record.StudentID,
			"class_id":          record.ClassID,
			"type":              record.Type,
			"date":              record.Date.Format(dateFormatYYYYMMDD),
			"status":            record.Status,
			"evidence_file_url": record.EvidenceFileURL,
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeLeaveRequest,
			TargetID:   record.ID,
			Action:     ActionLeaveRequestSubmitted,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		if isUniqueViolation(err) {
			return nil, utils.ErrLeaveRequestAlreadyActive
		}
		return nil, utils.ErrInternal
	}

	full, err := s.attendances.FindLeaveRequestByID(record.ID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	resp := toLeaveRequestResponse(full, false)
	return &resp, nil
}

// ApproveLeaveRequest menyetujui pengajuan izin/sakit (status = disetujui) oleh
// Wali Kelas, otomatis mengisi absensi siswa pada seluruh jadwal pelajaran kelas
// di tanggal tersebut dengan source = auto_from_leave_request, dan menghitung
// ulang Alpha harian (F5.7 & F5.10).
func (s *StudentAttendanceService) ApproveLeaveRequest(ctx context.Context, actorID int64, actorRoles []string, id int64) (*dto.LeaveRequestResponse, error) {
	return s.reviewLeaveRequest(ctx, actorID, actorRoles, id, models.LeaveRequestStatusDisetujui)
}

// RejectLeaveRequest menolak pengajuan izin/sakit (status = ditolak) oleh Wali Kelas,
// otomatis mengisi absensi siswa pada seluruh jadwal pelajaran kelas di tanggal
// tersebut menjadi alpha dengan source = auto_from_leave_request, dan menghitung
// ulang Alpha harian (F5.7 & F5.10).
func (s *StudentAttendanceService) RejectLeaveRequest(ctx context.Context, actorID int64, actorRoles []string, id int64) (*dto.LeaveRequestResponse, error) {
	return s.reviewLeaveRequest(ctx, actorID, actorRoles, id, models.LeaveRequestStatusDitolak)
}

func (s *StudentAttendanceService) reviewLeaveRequest(ctx context.Context, actorID int64, actorRoles []string, id int64, decision string) (*dto.LeaveRequestResponse, error) {
	waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
	if err != nil {
		return nil, utils.ErrInternal
	}

	now := s.now()
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txAtt := s.attendances.WithTx(tx)
		txClasses := s.classes.WithTx(tx)

		locked, err := txAtt.FindLeaveRequestByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrLeaveRequestNotFound
			}
			return utils.ErrInternal
		}

		// Hanya Wali Kelas dari kelas pengajuan yang boleh memverifikasi (F5.7).
		if !containsInt64(waliClassIDs, locked.ClassID) {
			return utils.ErrForbidden.WithMessage("Anda hanya dapat memverifikasi pengajuan izin/sakit siswa di kelas perwalian Anda")
		}

		if locked.Status != models.LeaveRequestStatusDraft {
			return utils.ErrLeaveRequestAlreadyReviewed
		}

		if err := txAtt.UpdateLeaveRequestStatus(id, decision, actorID, now); err != nil {
			return err
		}

		classObj, err := txClasses.FindByID(locked.ClassID)
		if err != nil {
			return utils.ErrInternal
		}

		attendanceStatus := locked.Type // izin atau sakit jika disetujui
		if decision == models.LeaveRequestStatusDitolak {
			attendanceStatus = models.StudentAttendanceStatusAlpha
		}

		endDate := locked.Date
		if locked.EndDate != nil && locked.EndDate.After(locked.Date) {
			endDate = *locked.EndDate
		}

		totalAutoFilled := 0
		for d := locked.Date; !d.After(endDate); d = d.AddDate(0, 0, 1) {
			lessonSchedules, err := txAtt.FindLessonSchedulesByClassAndDate(locked.ClassID, d)
			if err != nil {
				return err
			}
			for _, sched := range lessonSchedules {
				if !scheduleOverlapsLeaveTime(sched, locked.StartTime, locked.EndTime) {
					continue
				}
				rec := &models.StudentAttendance{
					ScheduleID: sched.ID,
					StudentID:  locked.StudentID,
					Status:     attendanceStatus,
					Source:     models.StudentAttendanceSourceAutoFromLeaveRequest,
					CreatedBy:  actorID,
					UpdatedBy:  actorID,
					UpdatedAt:  now,
				}
				if err := txAtt.UpsertStudentAttendanceFromLeave(rec); err != nil {
					return err
				}
				totalAutoFilled++
			}

			if err := s.recomputeStudentAlphaOnDateTx(ctx, tx, locked.StudentID, locked.ClassID, classObj.AcademicYearID, d, now); err != nil {
				return err
			}
		}

		// Emit event internal LEAVE_REQUEST_APPROVED / LEAVE_REQUEST_REJECTED secara decoupled (Epic 8 F8.3).
		reviewedCopy := *locked
		reviewedCopy.Status = decision
		for _, listener := range s.leaveListeners {
			if err := listener.OnLeaveRequestReviewedTx(ctx, tx, &reviewedCopy, now); err != nil {
				return err
			}
		}

		action := ActionLeaveRequestApproved
		if decision == models.LeaveRequestStatusDitolak {
			action = ActionLeaveRequestRejected
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"id":                      id,
			"student_id":              locked.StudentID,
			"class_id":                locked.ClassID,
			"type":                    locked.Type,
			"date":                    locked.Date.Format(dateFormatYYYYMMDD),
			"status_before":           locked.Status,
			"status_after":            decision,
			"auto_filled_schedules":   totalAutoFilled,
			"auto_filled_with_status": attendanceStatus,
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeLeaveRequest,
			TargetID:   id,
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

	updated, err := s.attendances.FindLeaveRequestByID(id)
	if err != nil {
		return nil, utils.ErrInternal
	}
	if s.notifier != nil {
		s.notifier.NotifyLeaveReviewed(updated.ID, updated.Student.UserID, updated.Date.Format(dateFormatYYYYMMDD), updated.Type, decision)
	}
	resp := toLeaveRequestResponse(updated, false)
	return &resp, nil
}

// ListLeaveRequests mengambil daftar pengajuan izin/sakit sesuai cakupan role.
// Untuk Guru Mapel dan Siswa Inti yang melihat data kelas (bukan miliknya sendiri),
// field sensitif reason dan evidence_file_url disembunyikan sesuai privasi F5.9.
func (s *StudentAttendanceService) ListLeaveRequests(ctx context.Context, actorID int64, actorRoles []string, filter dto.LeaveRequestListFilter) (*dto.LeaveRequestListResponse, error) {
	page, limit, err := normalizePageLimit(filter.Page, filter.Limit)
	if err != nil {
		return nil, err
	}

	dateFrom, dateTo, err := s.resolveOptionalDateFilter(filter.Date, filter.DateFrom, filter.DateTo)
	if err != nil {
		return nil, err
	}

	tp := strings.ToLower(strings.TrimSpace(filter.Type))
	if tp != "" && tp != models.LeaveRequestTypeIzin && tp != models.LeaveRequestTypeSakit {
		return nil, validationError("type", utils.FieldInvalidStatus, "type harus izin atau sakit")
	}

	st := strings.ToLower(strings.TrimSpace(filter.Status))
	if st != "" && st != models.LeaveRequestStatusDraft && st != models.LeaveRequestStatusDisetujui && st != models.LeaveRequestStatusDitolak {
		return nil, validationError("status", utils.FieldInvalidStatus, "status harus draft, disetujui, atau ditolak")
	}

	params := repositories.LeaveRequestListParams{
		Page:      page,
		Limit:     limit,
		DateFrom:  dateFrom,
		DateTo:    dateTo,
		ClassID:   filter.ClassID,
		StudentID: filter.StudentID,
		Type:      tp,
		Status:    st,
	}

	maskSensitive, myStudentID, err := s.applyLeaveRequestScoping(actorID, actorRoles, &params)
	if err != nil {
		return nil, err
	}

	items, total, err := s.attendances.ListLeaveRequests(params)
	if err != nil {
		return nil, utils.ErrInternal
	}

	respItems := make([]dto.LeaveRequestResponse, 0, len(items))
	for i := range items {
		hideDetails := maskSensitive && (myStudentID == nil || items[i].StudentID != *myStudentID)
		respItems = append(respItems, toLeaveRequestResponse(&items[i], hideDetails))
	}

	return &dto.LeaveRequestListResponse{
		Items: respItems,
		Meta:  buildPaginationMeta(page, limit, total),
	}, nil
}

// GetClassTodayLeaveSummary mengambil ringkasan status izin/sakit kelas hari ini
// untuk Siswa Inti, Guru Mapel, Wali Kelas, dan Admin/Waka tanpa mengekspos alasan
// pribadi maupun file bukti siswa (F5.9).
func (s *StudentAttendanceService) GetClassTodayLeaveSummary(ctx context.Context, actorID int64, actorRoles []string, classID *int64, dateStr string) (*dto.ClassTodayLeaveSummaryResponse, error) {
	now := s.now().In(jakartaLocation())
	targetDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())
	isStaffOrWali := hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWakaKesiswaan, models.RoleGuruMapel, models.RoleWaliKelas)
	if isStaffOrWali && strings.TrimSpace(dateStr) != "" {
		parsed, err := parseDateField("date", dateStr)
		if err != nil {
			return nil, err
		}
		targetDate = parsed
	}

	params := repositories.LeaveRequestListParams{
		Page:     1,
		Limit:    200,
		DateFrom: targetDate,
		DateTo:   targetDate,
		ClassID:  classID,
	}

	if hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWakaKesiswaan, models.RoleGuruMapel) {
		// Boleh melihat kelas yang diminta (atau semua kelas pada tanggal tersebut).
	} else if hasAnyRole(actorRoles, models.RoleWaliKelas) {
		waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
		if err != nil {
			return nil, utils.ErrInternal
		}
		if classID != nil && !containsInt64(waliClassIDs, *classID) {
			return nil, utils.ErrForbidden
		}
		params.RestrictToClassIDs = waliClassIDs
	} else if hasAnyRole(actorRoles, models.RoleSiswaInti, models.RoleSiswa) {
		student, err := s.students.FindByUserID(actorID)
		if err != nil || student.ClassID == nil {
			return nil, utils.ErrForbidden
		}
		if classID != nil && *classID != *student.ClassID {
			return nil, utils.ErrForbidden
		}
		params.RestrictToClassIDs = []int64{*student.ClassID}
	} else {
		return nil, utils.ErrForbidden
	}

	items, _, err := s.attendances.ListLeaveRequests(params)
	if err != nil {
		return nil, utils.ErrInternal
	}

	respItems := make([]dto.LeaveRequestResponse, 0, len(items))
	var totalDraft, totalIzin, totalSakit int
	for i := range items {
		if items[i].Status == models.LeaveRequestStatusDraft {
			totalDraft++
		}
		if items[i].Type == models.LeaveRequestTypeIzin {
			totalIzin++
		} else if items[i].Type == models.LeaveRequestTypeSakit {
			totalSakit++
		}
		// Selalu sembunyikan reason & evidence_file_url pada widget publik kelas F5.9.
		respItems = append(respItems, toLeaveRequestResponse(&items[i], true))
	}

	return &dto.ClassTodayLeaveSummaryResponse{
		Date:       targetDate.Format(dateFormatYYYYMMDD),
		TotalItems: len(respItems),
		TotalDraft: totalDraft,
		TotalIzin:  totalIzin,
		TotalSakit: totalSakit,
		Items:      respItems,
	}, nil
}

// =============================================================================
// F5.8 — Upload & Lihat Surat Izin Pulang (Tatib) & Surat Dispensasi
// =============================================================================

// UploadPermissionLetter menyimpan bukti surat izin pulang dari Tatib atau
// surat dispensasi yang diunggah oleh Siswa Inti untuk siswa di kelasnya (F5.8).
func (s *StudentAttendanceService) UploadPermissionLetter(ctx context.Context, actorID int64, req dto.UploadPermissionLetterPayload) (*dto.PermissionLetterResponse, error) {
	if req.StudentID <= 0 {
		return nil, validationError("student_id", utils.FieldRequired, "student_id wajib diisi")
	}

	letterType := strings.ToLower(strings.TrimSpace(req.Type))
	if letterType != models.PermissionLetterTypePulangTatib && letterType != models.PermissionLetterTypeDispensasi {
		return nil, validationError("type", utils.FieldInvalidStatus, "type harus pulang_tatib atau dispensasi")
	}

	evidenceURL := strings.TrimSpace(req.EvidenceFileURL)
	if evidenceURL == "" {
		return nil, utils.ErrEvidenceFileRequired.WithField("evidence_file", utils.CodeEvidenceFileRequired, "File bukti surat izin wajib dilampirkan")
	}
	if !isValidUploadedEvidencePath(evidenceURL) {
		return nil, utils.ErrEvidenceFileInvalid.WithField("evidence_file", utils.CodeEvidenceFileInvalid, "Bukti surat wajib berupa file gambar/PDF yang diunggah ke server")
	}

	var notePtr *string
	if req.Note != nil {
		trimmed := strings.TrimSpace(*req.Note)
		if len([]rune(trimmed)) > 500 {
			return nil, validationError("note", utils.FieldTooLong, "note maksimal 500 karakter")
		}
		if trimmed != "" {
			notePtr = &trimmed
		}
	}

	uploaderStudent, err := s.students.FindByUserID(actorID)
	if err != nil || uploaderStudent.ClassID == nil {
		return nil, utils.ErrForbidden.WithMessage("Akun Siswa Inti belum ditempatkan pada kelas aktif")
	}

	targetStudent, err := s.students.FindByID(req.StudentID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrStudentNotFound
		}
		return nil, utils.ErrInternal
	}
	if targetStudent.ClassID == nil || *targetStudent.ClassID != *uploaderStudent.ClassID {
		return nil, utils.ErrStudentOutOfScope.WithMessage("Siswa Inti hanya dapat mengunggah surat izin untuk siswa di kelas yang sama")
	}

	now := s.now().In(jakartaLocation())
	letterDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())
	if strings.TrimSpace(req.LetterDate) != "" {
		parsedDate, err := parseDateField("letter_date", req.LetterDate)
		if err != nil {
			return nil, err
		}
		letterDate = parsedDate
	}

	var leaveTimePtr *string
	if rawTime := strings.TrimSpace(req.LeaveTime); rawTime != "" {
		ltNorm, ok := normalizeTimeHHMM(rawTime)
		if !ok {
			return nil, validationError("leave_time", utils.FieldInvalidTime, "leave_time harus berformat HH:MM")
		}
		ltDB := ltNorm + ":00"
		leaveTimePtr = &ltDB
	}

	record := &models.PermissionLetter{
		StudentID:       targetStudent.ID,
		ClassID:         *targetStudent.ClassID,
		Type:            letterType,
		LetterDate:      letterDate,
		LeaveTime:       leaveTimePtr,
		UploadedBy:      actorID,
		EvidenceFileURL: evidenceURL,
		Note:            notePtr,
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txAtt := s.attendances.WithTx(tx)
		if err := txAtt.CreatePermissionLetter(record); err != nil {
			return err
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"id":                record.ID,
			"student_id":        record.StudentID,
			"class_id":          *targetStudent.ClassID,
			"type":              record.Type,
			"letter_date":       record.LetterDate.Format(dateFormatYYYYMMDD),
			"leave_time":        record.LeaveTime,
			"uploaded_by":       record.UploadedBy,
			"evidence_file_url": record.EvidenceFileURL,
			"note":              record.Note,
		})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypePermissionLetter,
			TargetID:   record.ID,
			Action:     ActionPermissionLetterUploaded,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	full, err := s.attendances.FindPermissionLetterByID(record.ID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	resp := toPermissionLetterResponse(full)
	return &resp, nil
}

// ListPermissionLetters mengambil daftar surat izin pulang/dispensasi dengan scoping role (F5.8).
func (s *StudentAttendanceService) ListPermissionLetters(ctx context.Context, actorID int64, actorRoles []string, filter dto.PermissionLetterListFilter) (*dto.PermissionLetterListResponse, error) {
	page, limit, err := normalizePageLimit(filter.Page, filter.Limit)
	if err != nil {
		return nil, err
	}

	var letterDate time.Time
	if strings.TrimSpace(filter.LetterDate) != "" {
		parsed, err := parseDateField("letter_date", filter.LetterDate)
		if err != nil {
			return nil, err
		}
		letterDate = parsed
	}

	dateFrom, dateTo, err := s.resolveOptionalDateFilter("", filter.DateFrom, filter.DateTo)
	if err != nil {
		return nil, err
	}

	tp := strings.ToLower(strings.TrimSpace(filter.Type))
	if tp != "" && tp != models.PermissionLetterTypePulangTatib && tp != models.PermissionLetterTypeDispensasi {
		return nil, validationError("type", utils.FieldInvalidStatus, "type harus pulang_tatib atau dispensasi")
	}

	params := repositories.PermissionLetterListParams{
		Page:       page,
		Limit:      limit,
		LetterDate: letterDate,
		DateFrom:   dateFrom,
		DateTo:     dateTo,
		ClassID:    filter.ClassID,
		StudentID:  filter.StudentID,
		Type:       tp,
	}

	canViewAll, err := s.permissions.UserHasPermission(actorID, models.PermissionPermissionLetterViewAll)
	if err != nil {
		return nil, utils.ErrInternal
	}

	if canViewAll || hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWakaKesiswaan) {
		// Dapat melihat surat izin lintas kelas sesuai filter (termasuk Waka Kurikulum via permission_letter.view_all).
	} else if hasAnyRole(actorRoles, models.RoleWaliKelas, models.RoleGuruMapel) {
		allowedSet := make(map[int64]bool)
		if hasAnyRole(actorRoles, models.RoleWaliKelas) {
			waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
			if err != nil {
				return nil, utils.ErrInternal
			}
			for _, cid := range waliClassIDs {
				allowedSet[cid] = true
			}
		}
		if hasAnyRole(actorRoles, models.RoleGuruMapel) {
			teacher, err := s.teachers.FindByUserID(actorID)
			if err == nil {
				var taughtClassIDs []int64
				if err := s.db.Table("schedules").Where("teacher_id = ?", teacher.ID).Distinct("class_id").Pluck("class_id", &taughtClassIDs).Error; err == nil {
					for _, cid := range taughtClassIDs {
						allowedSet[cid] = true
					}
				}
				var tmplClassIDs []int64
				if err := s.db.Table("schedule_templates").Where("teacher_id = ? AND is_active = true", teacher.ID).Distinct("class_id").Pluck("class_id", &tmplClassIDs).Error; err == nil {
					for _, cid := range tmplClassIDs {
						allowedSet[cid] = true
					}
				}
			}
		}
		allowedClassIDs := make([]int64, 0, len(allowedSet))
		for cid := range allowedSet {
			allowedClassIDs = append(allowedClassIDs, cid)
		}
		if filter.ClassID != nil && !containsInt64(allowedClassIDs, *filter.ClassID) {
			return nil, utils.ErrForbidden
		}
		if len(allowedClassIDs) == 0 {
			params.DenyAll = true
		} else {
			params.RestrictToClassIDs = allowedClassIDs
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

	items, total, err := s.attendances.ListPermissionLetters(params)
	if err != nil {
		return nil, utils.ErrInternal
	}

	respItems := make([]dto.PermissionLetterResponse, 0, len(items))
	for i := range items {
		respItems = append(respItems, toPermissionLetterResponse(&items[i]))
	}

	return &dto.PermissionLetterListResponse{
		Items: respItems,
		Meta:  buildPaginationMeta(page, limit, total),
	}, nil
}

// =============================================================================
// F5.10 — Akumulasi Alpha & Peringatan Dini (3 / 5 / 9 Hari)
// =============================================================================

// ListAlphaWarnings mengambil daftar log peringatan dini Alpha (3, 5, 9 hari) (F5.10).
func (s *StudentAttendanceService) ListAlphaWarnings(ctx context.Context, actorID int64, actorRoles []string, filter dto.AlphaWarningListFilter) (*dto.AlphaWarningListResponse, error) {
	page, limit, err := normalizePageLimit(filter.Page, filter.Limit)
	if err != nil {
		return nil, err
	}

	if filter.Threshold != nil && *filter.Threshold != 3 && *filter.Threshold != 5 && *filter.Threshold != 9 {
		return nil, validationError("threshold", utils.FieldInvalidStatus, "threshold harus 3, 5, atau 9")
	}

	params := repositories.AlphaWarningListParams{
		Page:           page,
		Limit:          limit,
		AcademicYearID: filter.AcademicYearID,
		ClassID:        filter.ClassID,
		StudentID:      filter.StudentID,
		Threshold:      filter.Threshold,
	}

	if hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWakaKesiswaan) {
		// Seluruh sekolah.
	} else if hasAnyRole(actorRoles, models.RoleWaliKelas) {
		waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
		if err != nil {
			return nil, utils.ErrInternal
		}
		if filter.ClassID != nil && !containsInt64(waliClassIDs, *filter.ClassID) {
			return nil, utils.ErrForbidden
		}
		params.RestrictToClassIDs = waliClassIDs
	} else if hasAnyRole(actorRoles, models.RoleSiswa, models.RoleSiswaInti) {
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

	items, total, err := s.attendances.ListAlphaWarnings(params)
	if err != nil {
		return nil, utils.ErrInternal
	}

	respItems := make([]dto.AlphaWarningItem, 0, len(items))
	for i := range items {
		var stSummary *dto.StudentSummary
		if items[i].Student.ID > 0 {
			stSummary = &dto.StudentSummary{
				ID:       items[i].Student.ID,
				UserID:   items[i].Student.UserID,
				Name:     items[i].Student.User.Name,
				NISN:     items[i].Student.NISN,
				ClassID:  items[i].Student.ClassID,
				IsActive: items[i].Student.User.IsActive,
			}
		}
		respItems = append(respItems, dto.AlphaWarningItem{
			ID:             items[i].ID,
			StudentID:      items[i].StudentID,
			Student:        stSummary,
			AcademicYearID: items[i].AcademicYearID,
			Threshold:      items[i].Threshold,
			TriggeredAt:    items[i].TriggeredAt,
		})
	}

	return &dto.AlphaWarningListResponse{
		Items: respItems,
		Meta:  buildPaginationMeta(page, limit, total),
	}, nil
}

// recomputeStudentAlphaOnDateTx menghitung ulang status Alpha harian siswa (>75% jam
// pelajaran terjadwal pada hari tersebut berstatus alpha murni) dan memicu log
// ALPHA_WARNING_TRIGGERED ketika total hari Alpha dalam 1 tahun ajaran melewati
// ambang 3, 5, atau 9 hari (F5.10).
func (s *StudentAttendanceService) recomputeStudentAlphaOnDateTx(
	ctx context.Context,
	tx *gorm.DB,
	studentID, classID, academicYearID int64,
	date time.Time,
	now time.Time,
) error {
	txAtt := s.attendances.WithTx(tx)

	beforeAlphaDays, err := txAtt.CountStudentAlphaDaysInAcademicYear(studentID, academicYearID)
	if err != nil {
		return err
	}

	lessonTotal, err := txAtt.CountClassLessonSchedulesOnDate(classID, date)
	if err != nil {
		return err
	}

	lessonAlpha, err := txAtt.CountStudentAlphaLessonsOnDate(studentID, classID, date)
	if err != nil {
		return err
	}

	if lessonAlpha > lessonTotal {
		lessonAlpha = lessonTotal
	}

	// Aturan PRD F5.10 & 023_alpha_tracking.sql:
	// is_alpha = TRUE bila > 75% jam pelajaran hari itu berstatus alpha murni (lesson_alpha * 4 > lesson_total * 3).
	isAlpha := lessonTotal > 0 && (int(lessonAlpha)*4 > int(lessonTotal)*3)

	summary := &models.AlphaDailySummary{
		StudentID:      studentID,
		ClassID:        classID,
		AcademicYearID: academicYearID,
		Date:           date,
		LessonTotal:    lessonTotal,
		LessonAlpha:    lessonAlpha,
		IsAlpha:        isAlpha,
		UpdatedAt:      now,
	}
	if err := txAtt.UpsertAlphaDailySummary(summary); err != nil {
		return err
	}

	afterAlphaDays, err := txAtt.CountStudentAlphaDaysInAcademicYear(studentID, academicYearID)
	if err != nil {
		return err
	}

	// F5.10: Ambang peringatan baku >= 3, >= 5, >= 9 hari dalam 1 Tahun Ajaran aktif (maks 1x per ambang tanpa re-trigger).
	for _, threshold := range alphaWarningThresholds {
		if afterAlphaDays >= threshold {
			warnID, err := txAtt.CreateAlphaWarningLogIfAbsent(studentID, academicYearID, threshold, now)
			if err != nil {
				return err
			}
			if warnID == 0 {
				continue
			}

			snapshot, err := marshalAuditSnapshot(map[string]interface{}{
				"warning_id":        warnID,
				"student_id":        studentID,
				"class_id":          classID,
				"academic_year_id":  academicYearID,
				"threshold":         threshold,
				"alpha_days_before": beforeAlphaDays,
				"alpha_days_after":  afterAlphaDays,
				"triggered_on_date": date.Format(dateFormatYYYYMMDD),
			})
			if err != nil {
				return err
			}
			if err := s.audit.LogTx(ctx, tx, AuditEvent{
				IsSystemActor:     true,
				TargetType:        TargetTypeAlphaWarning,
				TargetID:          warnID,
				TargetDescription: fmt.Sprintf("Peringatan Alpha %d hari (Student#%d)", threshold, studentID),
				Action:            ActionAlphaWarningTriggered,
				EpicSource:        EpicSourceAbsensiSiswa,
				Snapshot:          snapshot,
				IdempotencyKey:    fmt.Sprintf("alpha_warning:%d:%d:%d", studentID, academicYearID, threshold),
			}); err != nil {
				return err
			}
			if s.notifier != nil {
				var stInfo struct {
					Name            string `gorm:"column:name"`
					WaliKelasUserID *int64 `gorm:"column:wali_kelas_user_id"`
					ClassID         *int64 `gorm:"column:class_id"`
				}
				_ = tx.Table("students s").
					Select("u.name, c.wali_kelas_user_id, s.class_id").
					Joins("JOIN users u ON u.id = s.user_id").
					Joins("LEFT JOIN classes c ON c.id = s.class_id AND c.is_active = true").
					Where("s.id = ?", studentID).
					Scan(&stInfo).Error
				if stInfo.ClassID != nil && stInfo.WaliKelasUserID != nil {
					s.notifier.NotifyAlphaWarning(studentID, stInfo.Name, *stInfo.ClassID, *stInfo.WaliKelasUserID, academicYearID, int(threshold))
				}
			}
		}
	}

	return nil
}

// =============================================================================
// Scoping & Conversion Helpers
// =============================================================================

func (s *StudentAttendanceService) applyStudentAttendanceScoping(actorID int64, actorRoles []string, params *repositories.StudentAttendanceListParams) error {
	if hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWakaKesiswaan) {
		return nil
	}

	// Siswa & Siswa Inti hanya boleh melihat absensi dirinya sendiri pada GET /attendances & GET /attendances/recap (F5.4).
	if hasAnyRole(actorRoles, models.RoleSiswa, models.RoleSiswaInti) {
		student, err := s.students.FindByUserID(actorID)
		if err != nil {
			params.DenyAll = true
			return nil
		}
		if params.StudentID != nil && *params.StudentID != student.ID {
			return utils.ErrForbidden.WithMessage("Siswa hanya dapat melihat data absensi miliknya sendiri")
		}
		if params.ClassID != nil && (student.ClassID == nil || *params.ClassID != *student.ClassID) {
			return utils.ErrForbidden.WithMessage("Anda tidak memiliki akses ke kelas lain")
		}
		sid := student.ID
		params.RestrictToStudent = &sid
		return nil
	}

	hasWali := hasAnyRole(actorRoles, models.RoleWaliKelas)
	hasGuru := hasAnyRole(actorRoles, models.RoleGuruMapel)

	var waliClassIDs []int64
	if hasWali {
		ids, err := s.classes.FindIDsByWaliKelas(actorID)
		if err != nil {
			return utils.ErrInternal
		}
		waliClassIDs = ids
	}

	var myTeacherID *int64
	if hasGuru {
		teacher, err := s.teachers.FindByUserID(actorID)
		if err == nil {
			tid := teacher.ID
			myTeacherID = &tid
		}
	}

	switch {
	case hasWali && !hasGuru:
		if params.ClassID != nil && !containsInt64(waliClassIDs, *params.ClassID) {
			return utils.ErrForbidden.WithMessage("Wali Kelas hanya dapat mengakses data absensi kelas perwaliannya")
		}
		if len(waliClassIDs) == 0 {
			params.DenyAll = true
			return nil
		}
		params.RestrictToClassIDs = waliClassIDs
		return nil

	case hasGuru && !hasWali:
		if myTeacherID == nil {
			params.DenyAll = true
			return nil
		}
		params.RestrictToTeacher = myTeacherID
		return nil

	case hasWali && hasGuru:
		if params.ClassID != nil && !containsInt64(waliClassIDs, *params.ClassID) {
			if myTeacherID == nil {
				return utils.ErrForbidden
			}
			params.RestrictToTeacher = myTeacherID
			return nil
		}
		if len(waliClassIDs) == 0 && myTeacherID == nil {
			params.DenyAll = true
			return nil
		}
		params.RestrictToClassIDs = waliClassIDs
		params.RestrictToTeacher = myTeacherID
		return nil

	default:
		return utils.ErrForbidden
	}
}

func (s *StudentAttendanceService) applyLeaveRequestScoping(actorID int64, actorRoles []string, params *repositories.LeaveRequestListParams) (bool, *int64, error) {
	if hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWakaKesiswaan) {
		return false, nil, nil
	}

	if hasAnyRole(actorRoles, models.RoleWaliKelas) {
		waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
		if err != nil {
			return false, nil, utils.ErrInternal
		}
		if params.ClassID != nil && !containsInt64(waliClassIDs, *params.ClassID) {
			return false, nil, utils.ErrForbidden
		}
		params.RestrictToClassIDs = waliClassIDs
		return false, nil, nil
	}

	if hasAnyRole(actorRoles, models.RoleGuruMapel) {
		// Guru Mapel boleh melihat status izin/sakit siswa namun alasan & bukti pribadi disamarkan (F5.9).
		return true, nil, nil
	}

	if hasAnyRole(actorRoles, models.RoleSiswaInti) {
		student, err := s.students.FindByUserID(actorID)
		if err != nil || student.ClassID == nil {
			params.DenyAll = true
			return true, nil, nil
		}
		if params.ClassID != nil && *params.ClassID != *student.ClassID {
			return true, nil, utils.ErrForbidden
		}
		params.RestrictToClassIDs = []int64{*student.ClassID}
		sid := student.ID
		// Siswa Inti melihat detail penuh untuk pengajuannya sendiri, dan ter-masking untuk teman sekelasnya (F5.9).
		return true, &sid, nil
	}

	if hasAnyRole(actorRoles, models.RoleSiswa) {
		student, err := s.students.FindByUserID(actorID)
		if err != nil {
			params.DenyAll = true
			return false, nil, nil
		}
		if params.StudentID != nil && *params.StudentID != student.ID {
			return false, nil, utils.ErrForbidden
		}
		sid := student.ID
		params.RestrictToStudent = &sid
		return false, &sid, nil
	}

	return true, nil, utils.ErrForbidden
}

func (s *StudentAttendanceService) resolveStudentAttendanceDateRange(dateStr, fromStr, toStr, preset string) (time.Time, time.Time, error) {
	if strings.TrimSpace(dateStr) != "" {
		d, err := parseDateField("date", dateStr)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		return d, d, nil
	}

	now := s.now().In(jakartaLocation())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())

	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "today":
		return today, today, nil
	case "this_week":
		weekday := int(today.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		monday := today.AddDate(0, 0, -(weekday - 1))
		sunday := monday.AddDate(0, 0, 6)
		return monday, sunday, nil
	case "this_month":
		firstOfMonth := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, jakartaLocation())
		lastOfMonth := firstOfMonth.AddDate(0, 1, -1)
		return firstOfMonth, lastOfMonth, nil
	}

	fromStr = strings.TrimSpace(fromStr)
	toStr = strings.TrimSpace(toStr)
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

func (s *StudentAttendanceService) resolveOptionalDateFilter(dateStr, fromStr, toStr string) (time.Time, time.Time, error) {
	if strings.TrimSpace(dateStr) != "" {
		d, err := parseDateField("date", dateStr)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		return d, d, nil
	}
	var (
		fromDate time.Time
		toDate   time.Time
		err      error
	)
	if strings.TrimSpace(fromStr) != "" {
		fromDate, err = parseDateField("date_from", fromStr)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	if strings.TrimSpace(toStr) != "" {
		toDate, err = parseDateField("date_to", toStr)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	if !fromDate.IsZero() && !toDate.IsZero() && fromDate.After(toDate) {
		return time.Time{}, time.Time{}, validationError("date_to", utils.FieldInvalidDateRange, "date_from tidak boleh lebih besar dari date_to")
	}
	return fromDate, toDate, nil
}

func isValidStudentAttendanceStatus(st string) bool {
	switch st {
	case models.StudentAttendanceStatusHadir,
		models.StudentAttendanceStatusIzin,
		models.StudentAttendanceStatusSakit,
		models.StudentAttendanceStatusAlpha,
		models.StudentAttendanceStatusDispensasi:
		return true
	default:
		return false
	}
}

func toStudentAttendanceResponse(rec *models.StudentAttendance) dto.StudentAttendanceResponse {
	resp := dto.StudentAttendanceResponse{
		ID:             rec.ID,
		ScheduleID:     rec.ScheduleID,
		StudentID:      rec.StudentID,
		ClassID:        rec.ClassID,
		AcademicYearID: rec.AcademicYearID,
		Status:         rec.Status,
		Source:         rec.Source,
		CreatedBy:      rec.CreatedBy,
		UpdatedBy:      rec.UpdatedBy,
		Note:           rec.Note,
		UpdatedAt:      rec.UpdatedAt,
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

func scheduleOverlapsLeaveTime(sched models.Schedule, startTime, endTime *string) bool {
	if startTime == nil || endTime == nil || strings.TrimSpace(*startTime) == "" || strings.TrimSpace(*endTime) == "" {
		return true
	}
	sStart := normalizeTimeDB(sched.StartTime)
	sEnd := normalizeTimeDB(sched.EndTime)
	lStart := normalizeTimeDB(*startTime)
	lEnd := normalizeTimeDB(*endTime)
	return sStart < lEnd && sEnd > lStart
}

func isValidUploadedEvidencePath(raw string) bool {
	if len(raw) == 0 || len(raw) > 1000 || !strings.HasPrefix(raw, "/uploads/") {
		return false
	}
	lower := strings.ToLower(raw)
	for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp", ".pdf"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

func toLeaveRequestResponse(rec *models.LeaveRequest, maskSensitive bool) dto.LeaveRequestResponse {
	resp := dto.LeaveRequestResponse{
		ID:         rec.ID,
		ClassID:    rec.ClassID,
		Type:       rec.Type,
		Date:       rec.Date.Format(dateFormatYYYYMMDD),
		Status:     rec.Status,
		ReviewedBy: rec.ReviewedBy,
		ReviewedAt: rec.ReviewedAt,
		CreatedAt:  rec.CreatedAt,
	}
	if rec.EndDate != nil {
		ed := rec.EndDate.Format(dateFormatYYYYMMDD)
		resp.EndDate = &ed
	}
	if rec.StartTime != nil && strings.TrimSpace(*rec.StartTime) != "" {
		st := normalizeTimeDB(*rec.StartTime)
		resp.StartTime = &st
	}
	if rec.EndTime != nil && strings.TrimSpace(*rec.EndTime) != "" {
		et := normalizeTimeDB(*rec.EndTime)
		resp.EndTime = &et
	}
	if !maskSensitive {
		resp.StudentID = rec.StudentID
		resp.Reason = rec.Reason
		resp.EvidenceFileURL = rec.EvidenceFileURL
	}
	if rec.Student.ID > 0 {
		summary := &dto.StudentSummary{
			Name:     rec.Student.User.Name,
			IsActive: rec.Student.User.IsActive,
		}
		if !maskSensitive {
			summary.ID = rec.Student.ID
			summary.UserID = rec.Student.UserID
			summary.NISN = rec.Student.NISN
			summary.ClassID = rec.Student.ClassID
		}
		resp.Student = summary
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

func toPermissionLetterResponse(rec *models.PermissionLetter) dto.PermissionLetterResponse {
	resp := dto.PermissionLetterResponse{
		ID:              rec.ID,
		StudentID:       rec.StudentID,
		ClassID:         rec.ClassID,
		Type:            rec.Type,
		LetterDate:      rec.LetterDate.Format(dateFormatYYYYMMDD),
		UploadedBy:      rec.UploadedBy,
		EvidenceFileURL: rec.EvidenceFileURL,
		Note:            rec.Note,
		CreatedAt:       rec.CreatedAt,
	}
	if rec.LeaveTime != nil && strings.TrimSpace(*rec.LeaveTime) != "" {
		lt := normalizeTimeDB(*rec.LeaveTime)
		resp.LeaveTime = &lt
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
	if rec.Uploader.ID > 0 {
		resp.UploaderName = rec.Uploader.Name
	}
	return resp
}
