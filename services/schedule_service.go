package services

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/repositories"
	"e-absensi-backend/utils"
)

const (
	timeFormatHHMM       = "15:04"
	timeFormatHHMMSS     = "15:04:05"
	importPreviewHoldTTL = 30 * time.Minute
)

var scheduleTemplateHeaders = []string{
	"Hari",
	"Jam Mulai",
	"Jam Selesai",
	"Nama Kelas",
	"Kode Mapel",
	"Email Guru",
}

// ScheduleUsageChecker adalah interface pengecekan keterpakai jadwal oleh
// modul absensi/jurnal/kegiatan (Epic 5, 6, 7, 8).
type ScheduleUsageChecker interface {
	HasActivityAttendance(scheduleID int64) (bool, error)
	HasAnyDependentRecords(scheduleID int64) (bool, error)
}

type cachedTemplateImportBatch struct {
	ActorID        int64
	ExpiresAt      time.Time
	AcademicYearID int64
	Semester       int16
	ValidRows      []models.ScheduleTemplate
	SkippedCount   int
}

type scheduleImportStore struct {
	mu      sync.Mutex
	batches map[string]cachedTemplateImportBatch
}

func newScheduleImportStore() *scheduleImportStore {
	return &scheduleImportStore{batches: make(map[string]cachedTemplateImportBatch)}
}

func (s *scheduleImportStore) put(token string, batch cachedTemplateImportBatch, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.batches {
		if !v.ExpiresAt.After(now) {
			delete(s.batches, k)
		}
	}
	s.batches[token] = batch
}

func (s *scheduleImportStore) take(token string, actorID int64, now time.Time) (cachedTemplateImportBatch, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, ok := s.batches[token]
	if !ok {
		return cachedTemplateImportBatch{}, false
	}
	if !batch.ExpiresAt.After(now) || batch.ActorID != actorID {
		if !batch.ExpiresAt.After(now) {
			delete(s.batches, token)
		}
		return cachedTemplateImportBatch{}, false
	}
	delete(s.batches, token)
	return batch, true
}

// ScheduleService menangani logika bisnis Manajemen Jadwal (Epic 4).
type ScheduleService struct {
	db         *gorm.DB
	schedules  *repositories.ScheduleRepository
	templates  *repositories.ScheduleTemplateRepository
	holidays   *repositories.SchoolHolidayRepository
	activities *repositories.SchoolActivityRepository
	classes    *repositories.ClassRepository
	subjects   *repositories.SubjectRepository
	teachers   *repositories.TeacherRepository
	students   *repositories.StudentRepository
	users      *repositories.UserRepository
	years      *repositories.AcademicYearRepository
	usage      ScheduleUsageChecker
	imports    *scheduleImportStore
	audit      AuditLogger
	notifier   *NotificationService
	now        func() time.Time
}

// SetNotifier menyambungkan NotificationService (Epic 12).
func (s *ScheduleService) SetNotifier(n *NotificationService) {
	s.notifier = n
}

// NewScheduleService membuat ScheduleService baru.
func NewScheduleService(db *gorm.DB, audit AuditLogger) *ScheduleService {
	if audit == nil {
		audit = NewNoopAuditLogger()
	}
	schedRepo := repositories.NewScheduleRepository(db)
	return &ScheduleService{
		db:         db,
		schedules:  schedRepo,
		templates:  repositories.NewScheduleTemplateRepository(db),
		holidays:   repositories.NewSchoolHolidayRepository(db),
		activities: repositories.NewSchoolActivityRepository(db),
		classes:    repositories.NewClassRepository(db),
		subjects:   repositories.NewSubjectRepository(db),
		teachers:   repositories.NewTeacherRepository(db),
		students:   repositories.NewStudentRepository(db),
		users:      repositories.NewUserRepository(db),
		years:      repositories.NewAcademicYearRepository(db),
		usage:      schedRepo,
		imports:    newScheduleImportStore(),
		audit:      audit,
		now:        time.Now,
	}
}

// GenerateTemplate membuat file Excel pola jadwal mingguan (F4.2).
func (s *ScheduleService) GenerateTemplate(ctx context.Context) ([]byte, error) {
	rows := [][]string{
		scheduleTemplateHeaders,
		{"Senin", "07:00", "08:30", "X RPL 1", "MTK-10", "guru@sekolah.sch.id"},
	}
	return utils.BuildXLSX("Pola Jadwal Mingguan", rows)
}

// List mengambil daftar jadwal dengan pencarian, filter, dan metadata hari libur.
func (s *ScheduleService) List(ctx context.Context, actorID int64, actorRoles []string, filter dto.ScheduleListFilter) (*dto.ScheduleListResponse, error) {
	page, limit, err := normalizePageLimit(filter.Page, filter.Limit)
	if err != nil {
		return nil, err
	}

	dateFrom, dateTo, err := s.resolveDateRange(filter.DateFrom, filter.DateTo)
	if err != nil {
		return nil, err
	}

	schedType := strings.ToLower(strings.TrimSpace(filter.Type))
	if schedType != "" && schedType != models.ScheduleTypeLesson && schedType != models.ScheduleTypeActivity {
		return nil, validationError("type", utils.FieldInvalidScheduleType, "type harus pelajaran atau kegiatan")
	}

	params := repositories.ScheduleListParams{
		Page:      page,
		Limit:     limit,
		DateFrom:  dateFrom,
		DateTo:    dateTo,
		ClassID:   filter.ClassID,
		TeacherID: filter.TeacherID,
		SubjectID: filter.SubjectID,
		Type:      schedType,
	}

	if err := s.applyRoleScoping(actorID, actorRoles, &params); err != nil {
		return nil, err
	}

	items, total, err := s.schedules.List(params)
	if err != nil {
		return nil, utils.ErrInternal
	}

	respItems := make([]dto.ScheduleResponse, 0, len(items))
	for i := range items {
		respItems = append(respItems, toScheduleResponse(&items[i]))
	}

	holidayRows, err := s.holidays.FindActiveInRange(dateFrom, dateTo)
	if err != nil {
		return nil, utils.ErrInternal
	}
	holidays := make([]dto.ScheduleHolidaySummary, 0, len(holidayRows))
	for i := range holidayRows {
		holidays = append(holidays, dto.ScheduleHolidaySummary{
			ID:     holidayRows[i].ID,
			Date:   holidayRows[i].Date.Format(dateFormatYYYYMMDD),
			Name:   holidayRows[i].Name,
			Source: holidayRows[i].Source,
		})
	}

	resp := &dto.ScheduleListResponse{
		Items:    respItems,
		DateFrom: dateFrom.Format(dateFormatYYYYMMDD),
		DateTo:   dateTo.Format(dateFormatYYYYMMDD),
		Holidays: holidays,
		Meta:     buildPaginationMeta(page, limit, total),
	}
	if len(holidays) > 0 {
		h := holidays[0]
		resp.Holiday = &h
		resp.IsHoliday = true
	}
	return resp, nil
}

// Get mengambil detail satu jadwal dengan validasi cakupan akses sesuai role (F4.3).
func (s *ScheduleService) Get(ctx context.Context, actorID int64, actorRoles []string, id int64) (*dto.ScheduleResponse, error) {
	schedule, err := s.schedules.FindByID(id)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrScheduleNotFound
		}
		return nil, utils.ErrInternal
	}

	if err := s.authorizeScheduleView(actorID, actorRoles, schedule); err != nil {
		return nil, err
	}

	resp := toScheduleResponse(schedule)
	return &resp, nil
}

// Update memperbarui baris jadwal (Admin & Waka Kurikulum) dengan optimistic
// locking (updated_at) dan pengecekan bentrok slot (F4.4).
func (s *ScheduleService) Update(ctx context.Context, actorID, id int64, req dto.UpdateScheduleRequest) (*dto.ScheduleResponse, error) {
	if req.UpdatedAt == nil {
		return nil, validationError("updated_at", utils.FieldRequired, "updated_at wajib diisi")
	}

	now := s.now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txSchedules := s.schedules.WithTx(tx)
		txClasses := s.classes.WithTx(tx)
		txSubjects := s.subjects.WithTx(tx)
		txTeachers := s.teachers.WithTx(tx)
		txUsers := s.users.WithTx(tx)

		locked, err := txSchedules.FindByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrScheduleNotFound
			}
			return utils.ErrInternal
		}

		if !sameTimestamp(*req.UpdatedAt, locked.UpdatedAt) {
			return utils.ErrStaleData
		}

		if locked.SchoolActivityID != nil || locked.ScheduleType == models.ScheduleTypeActivity {
			return utils.ErrScheduleTypeNotSupported.WithMessage("Jadwal kegiatan dikelola melalui endpoint kegiatan sekolah")
		}

		if s.usage != nil {
			inUse, err := s.usage.HasAnyDependentRecords(id)
			if err != nil {
				return utils.ErrInternal
			}
			if inUse {
				return utils.ErrScheduleInUse
			}
		}

		currentFull, err := txSchedules.FindByID(id)
		if err != nil {
			return utils.ErrInternal
		}
		before := toScheduleResponse(currentFull)

		effectiveDate := locked.ScheduleDate
		effectiveStart := normalizeTimeDB(locked.StartTime)
		effectiveEnd := normalizeTimeDB(locked.EndTime)
		effectiveClassID := locked.ClassID
		effectiveTeacherID := locked.TeacherID

		updates := make(map[string]interface{})

		if req.Date != nil {
			parsedDate, err := parseDateField("date", *req.Date)
			if err != nil {
				return err
			}
			effectiveDate = parsedDate
			if !sameDate(parsedDate, locked.ScheduleDate) {
				updates["date"] = parsedDate
			}
		}

		if req.StartTime != nil {
			normStart, ok := normalizeTimeHHMM(*req.StartTime)
			if !ok {
				return validationError("start_time", utils.FieldInvalidTime, "start_time harus berformat HH:MM")
			}
			if normStart != effectiveStart {
				updates["start_time"] = normStart
			}
			effectiveStart = normStart
		}

		if req.EndTime != nil {
			normEnd, ok := normalizeTimeHHMM(*req.EndTime)
			if !ok {
				return validationError("end_time", utils.FieldInvalidTime, "end_time harus berformat HH:MM")
			}
			if normEnd != effectiveEnd {
				updates["end_time"] = normEnd
			}
			effectiveEnd = normEnd
		}

		if effectiveStart >= effectiveEnd {
			return validationError("end_time", utils.FieldInvalidTimeRange, "start_time harus lebih awal dari end_time")
		}

		if req.ClassID != nil {
			classObj, err := txClasses.FindByID(*req.ClassID)
			if err != nil {
				if errors.Is(err, repositories.ErrNotFound) {
					return utils.ErrClassNotFound
				}
				return utils.ErrInternal
			}
			if !classObj.IsActive {
				return validationError("class_id", utils.FieldClassInactive, "Kelas harus berstatus aktif")
			}
			if *req.ClassID != locked.ClassID {
				updates["class_id"] = *req.ClassID
			}
			effectiveClassID = *req.ClassID
		}

		if req.SubjectID != nil {
			subjObj, err := txSubjects.FindByID(*req.SubjectID)
			if err != nil {
				if errors.Is(err, repositories.ErrNotFound) {
					return utils.ErrSubjectNotFound
				}
				return utils.ErrInternal
			}
			if !subjObj.IsActive {
				return validationError("subject_id", utils.FieldSubjectInactive, "Mata pelajaran harus berstatus aktif")
			}
			if *req.SubjectID != locked.SubjectID {
				updates["subject_id"] = *req.SubjectID
			}
		}

		if req.TeacherID != nil {
			teacherObj, err := txTeachers.FindByID(*req.TeacherID)
			if err != nil {
				if errors.Is(err, repositories.ErrNotFound) {
					return utils.ErrTeacherNotFound
				}
				return utils.ErrInternal
			}
			if !teacherObj.User.IsActive {
				return validationError("teacher_id", utils.FieldInvalidStatus, "Akun guru sedang tidak aktif")
			}
			roles, err := txUsers.GetRoles(teacherObj.UserID)
			if err != nil {
				return utils.ErrInternal
			}
			if !hasRole(roles, models.RoleGuruMapel) {
				return utils.ErrAccountNotTeacherRole.WithField("teacher_id", utils.CodeAccountNotTeacherRole, "Akun guru harus memiliki role guru_mapel")
			}
			if *req.TeacherID != locked.TeacherID {
				updates["teacher_id"] = *req.TeacherID
			}
			effectiveTeacherID = *req.TeacherID
		}

		if len(updates) == 0 {
			return nil
		}

		conflict, err := txSchedules.HasSlotConflict(effectiveClassID, effectiveTeacherID, effectiveDate, effectiveStart, effectiveEnd, id)
		if err != nil {
			return utils.ErrInternal
		}
		if conflict {
			return utils.ErrScheduleSlotConflict
		}

		updates["updated_at"] = now
		rows, err := txSchedules.Update(id, locked.UpdatedAt, updates)
		if err != nil {
			return err
		}
		if rows == 0 {
			return utils.ErrStaleData
		}

		updatedFull, err := txSchedules.FindByID(id)
		if err != nil {
			return utils.ErrInternal
		}
		after := toScheduleResponse(updatedFull)
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{"before": before, "after": after})
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeSchedule,
			TargetID:   id,
			Action:     ActionScheduleUpdated,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		if mapped := mapScheduleWriteError(err); mapped != nil {
			return nil, mapped
		}
		return nil, utils.ErrInternal
	}

	return s.Get(ctx, actorID, []string{models.RoleAdmin}, id)
}

// Delete menghapus jadwal secara permanen (khusus Admin, F4.5). Jika jadwal
// sudah memiliki data terkait (absensi/jurnal/kegiatan), ditolak 409 SCHEDULE_IN_USE.
func (s *ScheduleService) Delete(ctx context.Context, actorID, id int64) error {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txSchedules := s.schedules.WithTx(tx)

		locked, err := txSchedules.FindByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrScheduleNotFound
			}
			return utils.ErrInternal
		}

		if locked.SchoolActivityID != nil || locked.ScheduleType == models.ScheduleTypeActivity {
			return utils.ErrScheduleTypeNotSupported.WithMessage("Jadwal kegiatan dihapus melalui endpoint kegiatan sekolah")
		}

		if s.usage != nil {
			inUse, err := s.usage.HasAnyDependentRecords(id)
			if err != nil {
				return utils.ErrInternal
			}
			if inUse {
				return utils.ErrScheduleInUse
			}
		}

		currentFull, err := txSchedules.FindByID(id)
		if err != nil {
			return utils.ErrInternal
		}
		snapshot, err := marshalAuditSnapshot(toScheduleResponse(currentFull))
		if err != nil {
			return utils.ErrInternal
		}
		if err := s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeSchedule,
			TargetID:   id,
			Action:     ActionScheduleDeleted,
			Snapshot:   snapshot,
		}); err != nil {
			return err
		}

		rows, err := txSchedules.Delete(id)
		if err != nil {
			return err
		}
		if rows == 0 {
			return utils.ErrScheduleNotFound
		}
		return nil
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return appErr
		}
		if isForeignKeyViolation(err) {
			return utils.ErrScheduleInUse
		}
		return utils.ErrInternal
	}
	return nil
}

// applyRoleScoping menerapkan pembatasan cakupan jadwal berdasarkan role user.
func (s *ScheduleService) applyRoleScoping(actorID int64, actorRoles []string, params *repositories.ScheduleListParams) error {
	hasSchoolWide := false
	hasGuru := false
	hasWali := false
	hasStudent := false

	for _, r := range actorRoles {
		switch r {
		case models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWakaKesiswaan:
			hasSchoolWide = true
		case models.RoleGuruMapel:
			hasGuru = true
		case models.RoleWaliKelas:
			hasWali = true
		case models.RoleSiswa, models.RoleSiswaInti:
			hasStudent = true
		}
	}

	if hasSchoolWide {
		return nil
	}

	if hasStudent {
		student, err := s.students.FindByUserID(actorID)
		if err != nil || student.ClassID == nil {
			if params.ClassID != nil {
				return utils.ErrForbidden
			}
			params.DenyAll = true
			return nil
		}
		if params.ClassID != nil && *params.ClassID != *student.ClassID {
			return utils.ErrForbidden
		}
		params.ClassID = student.ClassID
		params.RestrictToClassIDs = []int64{*student.ClassID}
		return nil
	}

	var myTeacherID *int64
	if hasGuru {
		teacher, err := s.teachers.FindByUserID(actorID)
		if err == nil {
			id := teacher.ID
			myTeacherID = &id
		}
	}

	var myWaliClassIDs []int64
	if hasWali {
		ids, err := s.classes.FindIDsByWaliKelas(actorID)
		if err != nil {
			return utils.ErrInternal
		}
		myWaliClassIDs = ids
	}

	switch {
	case hasGuru && !hasWali:
		if myTeacherID == nil {
			params.DenyAll = true
			return nil
		}
		if params.TeacherID != nil && *params.TeacherID != *myTeacherID {
			return utils.ErrForbidden
		}
		params.TeacherID = myTeacherID
		params.RestrictToTeacherID = myTeacherID
		return nil

	case hasWali && !hasGuru:
		if params.ClassID != nil && !containsInt64(myWaliClassIDs, *params.ClassID) {
			return utils.ErrForbidden
		}
		if len(myWaliClassIDs) == 0 {
			params.DenyAll = true
			return nil
		}
		params.RestrictToClassIDs = myWaliClassIDs
		return nil

	case hasGuru && hasWali:
		if params.ClassID != nil && !containsInt64(myWaliClassIDs, *params.ClassID) {
			if myTeacherID == nil {
				return utils.ErrForbidden
			}
			params.TeacherID = myTeacherID
			params.RestrictToTeacherID = myTeacherID
			return nil
		}
		if myTeacherID == nil && len(myWaliClassIDs) == 0 {
			params.DenyAll = true
			return nil
		}
		params.TeacherID = nil
		params.RestrictToTeacherID = myTeacherID
		params.RestrictToClassIDs = myWaliClassIDs
		return nil

	default:
		return utils.ErrForbidden
	}
}

// authorizeScheduleView memverifikasi apakah user boleh melihat detail satu jadwal.
func (s *ScheduleService) authorizeScheduleView(actorID int64, actorRoles []string, schedule *models.Schedule) error {
	for _, r := range actorRoles {
		switch r {
		case models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWakaKesiswaan:
			return nil
		}
	}

	hasGuru := false
	hasWali := false
	hasStudent := false
	for _, r := range actorRoles {
		switch r {
		case models.RoleGuruMapel:
			hasGuru = true
		case models.RoleWaliKelas:
			hasWali = true
		case models.RoleSiswa, models.RoleSiswaInti:
			hasStudent = true
		}
	}

	if hasStudent {
		student, err := s.students.FindByUserID(actorID)
		if err != nil || student.ClassID == nil || *student.ClassID != schedule.ClassID {
			return utils.ErrForbidden
		}
		return nil
	}

	if hasGuru {
		teacher, err := s.teachers.FindByUserID(actorID)
		if err == nil && teacher.ID == schedule.TeacherID {
			return nil
		}
	}

	if hasWali {
		waliClassIDs, err := s.classes.FindIDsByWaliKelas(actorID)
		if err == nil && containsInt64(waliClassIDs, schedule.ClassID) {
			return nil
		}
	}

	return utils.ErrForbidden
}

// resolveDateRange memvalidasi date_from dan date_to, atau mengisi default
// 1 minggu berjalan (Senin s.d. Minggu) bila kosong.
func (s *ScheduleService) resolveDateRange(rawFrom, rawTo string) (time.Time, time.Time, error) {
	fromStr := strings.TrimSpace(rawFrom)
	toStr := strings.TrimSpace(rawTo)

	if fromStr == "" && toStr == "" {
		now := s.now()
		weekday := int(now.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		monday := time.Date(now.Year(), now.Month(), now.Day()-(weekday-1), 0, 0, 0, 0, time.UTC)
		sunday := monday.AddDate(0, 0, 6)
		return monday, sunday, nil
	}

	if fromStr == "" {
		toDate, err := parseDateField("date_to", toStr)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		return toDate.AddDate(0, 0, -6), toDate, nil
	}

	fromDate, err := parseDateField("date_from", fromStr)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}

	if toStr == "" {
		return fromDate, fromDate.AddDate(0, 0, 6), nil
	}

	toDate, err := parseDateField("date_to", toStr)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}

	if toDate.Before(fromDate) {
		return time.Time{}, time.Time{}, validationError("date_to", utils.FieldInvalidDateRange, "date_to tidak boleh sebelum date_from")
	}

	return fromDate, toDate, nil
}

func isValidScheduleHeader(header []string) bool {
	if len(header) < 6 {
		return false
	}
	expected := []struct {
		prefixes []string
	}{
		{[]string{"hari"}},
		{[]string{"jam mulai"}},
		{[]string{"jam selesai"}},
		{[]string{"nama kelas"}},
		{[]string{"kode mapel", "kode mata pelajaran"}},
		{[]string{"email guru"}},
	}
	for i, item := range expected {
		cell := strings.ToLower(strings.TrimSpace(header[i]))
		ok := false
		for _, prefix := range item.prefixes {
			if strings.HasPrefix(cell, prefix) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func padCells(row []string, minLen int) []string {
	if len(row) >= minLen {
		return row
	}
	padded := make([]string, minLen)
	copy(padded, row)
	return padded
}

func isBlankRow(cells []string) bool {
	for _, c := range cells {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func normalizeTimeHHMM(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	if t, err := time.Parse(timeFormatHHMM, trimmed); err == nil {
		return t.Format(timeFormatHHMM), true
	}
	if t, err := time.Parse(timeFormatHHMMSS, trimmed); err == nil {
		return t.Format(timeFormatHHMM), true
	}
	return "", false
}

func normalizeTimeDB(raw string) string {
	if norm, ok := normalizeTimeHHMM(raw); ok {
		return norm
	}
	return strings.TrimSpace(raw)
}

func toScheduleResponse(schedule *models.Schedule) dto.ScheduleResponse {
	var classSummary *dto.ScheduleClassSummary
	if schedule.Class != nil && schedule.Class.ID > 0 {
		classSummary = &dto.ScheduleClassSummary{
			ID:         schedule.Class.ID,
			Name:       schedule.Class.Name,
			GradeLevel: schedule.Class.GradeLevel,
			IsActive:   schedule.Class.IsActive,
		}
	}

	var subjectSummary *dto.ScheduleSubjectSummary
	if schedule.Subject != nil && schedule.Subject.ID > 0 {
		subjectSummary = &dto.ScheduleSubjectSummary{
			ID:       schedule.Subject.ID,
			Code:     schedule.Subject.Code,
			Name:     schedule.Subject.Name,
			IsActive: schedule.Subject.IsActive,
		}
	}

	var teacherSummary *dto.ScheduleTeacherSummary
	if schedule.Teacher != nil && schedule.Teacher.ID > 0 {
		teacherSummary = &dto.ScheduleTeacherSummary{
			ID:       schedule.Teacher.ID,
			UserID:   schedule.Teacher.UserID,
			Name:     schedule.Teacher.User.Name,
			Email:    schedule.Teacher.User.Email,
			NIP:      schedule.Teacher.NIP,
			IsActive: schedule.Teacher.User.IsActive,
		}
	}

	var activity *dto.ScheduleActivitySummary
	if schedule.SchoolActivity != nil {
		activity = &dto.ScheduleActivitySummary{
			ID:        schedule.SchoolActivity.ID,
			Date:      schedule.SchoolActivity.Date.Format(dateFormatYYYYMMDD),
			Name:      schedule.SchoolActivity.Name,
			StartTime: normalizeTimeDB(schedule.SchoolActivity.StartTime),
			EndTime:   normalizeTimeDB(schedule.SchoolActivity.EndTime),
		}
	}
	activityName := schedule.ActivityName
	if activityName == nil && activity != nil {
		name := activity.Name
		activityName = &name
	}

	return dto.ScheduleResponse{
		ID:               schedule.ID,
		Date:             schedule.ScheduleDate.Format(dateFormatYYYYMMDD),
		StartTime:        normalizeTimeDB(schedule.StartTime),
		EndTime:          normalizeTimeDB(schedule.EndTime),
		ClassID:          schedule.ClassID,
		Class:            classSummary,
		SubjectID:        schedule.SubjectID,
		Subject:          subjectSummary,
		TeacherID:        schedule.TeacherID,
		Teacher:          teacherSummary,
		Type:             schedule.ScheduleType,
		TemplateID:       schedule.TemplateID,
		SchoolActivityID: schedule.SchoolActivityID,
		SchoolActivity:   activity,
		ActivityName:     activityName,
		CreatedBy:        schedule.CreatedBy,
		UpdatedAt:        schedule.UpdatedAt,
	}
}

func mapScheduleWriteError(err error) *utils.AppError {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return nil
	}
	if pgErr.Code == "23505" || pgErr.Code == "23P01" {
		switch pgErr.ConstraintName {
		case "uq_schedules_class_slot", "uq_schedules_teacher_slot", "ex_schedules_class_overlap", "ex_schedules_teacher_overlap":
			return utils.ErrScheduleSlotConflict
		}
		return utils.ErrScheduleSlotConflict
	}
	return nil
}

// ensure uuid is used even if future import implementations change.
var _ = uuid.NewString
