package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/utils"
)

const (
	defaultExportSyncThreshold = 5000
	exportStorageDir           = "./storage/exports"
	exportLinkTTL              = 24 * time.Hour
)

// ExportExecutionResult membedakan hasil export sinkron (file), kosong (0 baris),
// atau asinkron (202 Accepted job).
type ExportExecutionResult struct {
	IsAsync     bool
	IsEmpty     bool
	FileContent []byte
	Filename    string
	Job         *dto.ExportJobResponse
}

// ReportingService menangani Epic 11 (Attendance & Journal Reporting + Async export_jobs).
type ReportingService struct {
	db            *gorm.DB
	audit         AuditLogger
	notifier      *NotificationService
	syncThreshold int64
	now           func() time.Time
}

func NewReportingService(db *gorm.DB, audit AuditLogger, notifier *NotificationService) *ReportingService {
	if audit == nil {
		audit = NewNoopAuditLogger()
	}
	thresh := int64(defaultExportSyncThreshold)
	if raw := strings.TrimSpace(os.Getenv("EXPORT_SYNC_THRESHOLD")); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
			thresh = parsed
		}
	}
	return &ReportingService{
		db:            db,
		audit:         audit,
		notifier:      notifier,
		syncThreshold: thresh,
		now:           time.Now,
	}
}

// StartExportCleanupWorker menghapus file fisik export yang telah melewati expires_at.
func (s *ReportingService) StartExportCleanupWorker(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.cleanupExpiredExportFiles(ctx)
			}
		}
	}()
}

func (s *ReportingService) cleanupExpiredExportFiles(ctx context.Context) {
	var expired []models.ExportJob
	if err := s.db.WithContext(ctx).
		Where("status = ? AND expires_at IS NOT NULL AND expires_at <= ? AND file_url IS NOT NULL", models.ExportStatusCompleted, s.now()).
		Find(&expired).Error; err != nil {
		return
	}
	for _, job := range expired {
		if job.FileURL != nil && *job.FileURL != "" {
			_ = os.Remove(*job.FileURL)
		}
	}
}

// GetSummary mengembalikan rekap terpadu lintas sekolah (F11.1).
func (s *ReportingService) GetSummary(ctx context.Context, actorRoles []string, canViewAll bool, req dto.ReportFilterRequest) (*dto.ReportSummaryResponse, error) {
	fromDate, toDate, err := s.parseReportDateRange(req.StartDate, req.EndDate)
	if err != nil {
		return nil, err
	}

	wantDomains, err := resolveRequestedDomains(req.Domains, canViewAll)
	if err != nil {
		return nil, err
	}

	resp := &dto.ReportSummaryResponse{
		StartDate: fromDate.Format(dateFormatYYYYMMDD),
		EndDate:   toDate.Format(dateFormatYYYYMMDD),
	}

	if wantDomains["student_attendance"] {
		stDomain, err := s.queryStudentAttendanceDomain(ctx, fromDate, toDate, req.ClassID, req.StudentID, req.TeacherID, req.SubjectID)
		if err != nil {
			return nil, utils.ErrInternal
		}
		resp.StudentAttendance = stDomain
	}
	if wantDomains["teacher_attendance"] {
		tDomain, err := s.queryTeacherAttendanceDomain(ctx, fromDate, toDate, req.ClassID, req.TeacherID, req.SubjectID)
		if err != nil {
			return nil, utils.ErrInternal
		}
		resp.TeacherAttendance = tDomain
	}
	if wantDomains["teaching_journal"] {
		jDomain, err := s.queryTeachingJournalDomain(ctx, fromDate, toDate, req.ClassID, req.TeacherID, req.SubjectID)
		if err != nil {
			return nil, utils.ErrInternal
		}
		resp.TeachingJournal = jDomain
	}
	if wantDomains["school_activity_attendance"] {
		aDomain, err := s.querySchoolActivityDomain(ctx, fromDate, toDate, req.ClassID, req.StudentID)
		if err != nil {
			return nil, utils.ErrInternal
		}
		resp.SchoolActivity = aDomain
	}

	_ = actorRoles
	return resp, nil
}

// GetMySummary mengembalikan rekap pribadi Guru Mata Pelajaran (F11.3).
func (s *ReportingService) GetMySummary(ctx context.Context, actorID int64, req dto.ReportFilterRequest) (*dto.ReportMySummaryResponse, error) {
	fromDate, toDate, err := s.parseReportDateRange(req.StartDate, req.EndDate)
	if err != nil {
		return nil, err
	}

	teacherID, err := s.findTeacherIDByUserID(ctx, actorID)
	if err != nil {
		return nil, err
	}

	stDomain, err := s.queryStudentAttendanceDomain(ctx, fromDate, toDate, req.ClassID, nil, &teacherID, req.SubjectID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	jDomain, err := s.queryGuruSelfJournalDomain(ctx, fromDate, toDate, teacherID)
	if err != nil {
		return nil, utils.ErrInternal
	}

	return &dto.ReportMySummaryResponse{
		StartDate:         fromDate.Format(dateFormatYYYYMMDD),
		EndDate:           toDate.Format(dateFormatYYYYMMDD),
		StudentAttendance: *stDomain,
		MyJournals:        *jDomain,
	}, nil
}

// GetClassSummary mengembalikan rekap kelas aktif Wali Kelas (F11.4).
func (s *ReportingService) GetClassSummary(ctx context.Context, actorID int64, req dto.ReportFilterRequest) (*dto.ReportClassSummaryResponse, error) {
	fromDate, toDate, err := s.parseReportDateRange(req.StartDate, req.EndDate)
	if err != nil {
		return nil, err
	}

	cls, err := s.findActiveWaliClass(ctx, actorID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	if cls == nil {
		return &dto.ReportClassSummaryResponse{
			StartDate: fromDate.Format(dateFormatYYYYMMDD),
			EndDate:   toDate.Format(dateFormatYYYYMMDD),
			Class:     nil,
		}, nil
	}

	lessonDomain, err := s.queryStudentAttendanceDomain(ctx, fromDate, toDate, &cls.ID, nil, nil, nil)
	if err != nil {
		return nil, utils.ErrInternal
	}
	actDomain, err := s.querySchoolActivityDomain(ctx, fromDate, toDate, &cls.ID, nil)
	if err != nil {
		return nil, utils.ErrInternal
	}

	return &dto.ReportClassSummaryResponse{
		StartDate: fromDate.Format(dateFormatYYYYMMDD),
		EndDate:   toDate.Format(dateFormatYYYYMMDD),
		Class: &dto.ReportClassInfo{
			ID:         cls.ID,
			Name:       cls.Name,
			GradeLevel: cls.GradeLevel,
		},
		LessonAttendance:   lessonDomain,
		ActivityAttendance: actDomain,
	}, nil
}

// RequestExport menangani export multi-sheet sinkron (200) maupun asinkron (202 Accepted) via export_jobs.
func (s *ReportingService) RequestExport(ctx context.Context, actorID int64, canViewAll, isKesiswaanOnly bool, req dto.ReportFilterRequest) (*ExportExecutionResult, error) {
	fromDate, toDate, err := s.parseReportDateRange(req.StartDate, req.EndDate)
	if err != nil {
		return nil, err
	}

	scope := strings.TrimSpace(req.Scope)
	if scope == "" {
		scope = models.ExportScopeDashboardAdmin
	}

	platformScope := models.ExportPlatformWebOnly
	switch scope {
	case models.ExportScopeGuruSelf:
		platformScope = models.ExportPlatformAll
		tid, err := s.findTeacherIDByUserID(ctx, actorID)
		if err != nil {
			return nil, err
		}
		req.TeacherID = &tid
	case models.ExportScopeWaliKelasSelf:
		platformScope = models.ExportPlatformAll
		cls, err := s.findActiveWaliClass(ctx, actorID)
		if err != nil {
			return nil, utils.ErrInternal
		}
		if cls == nil {
			return nil, validationError("class_id", utils.FieldRequired, "Anda belum mengampu kelas aktif")
		}
		req.ClassID = &cls.ID
	case models.ExportScopeDashboardAdmin,
		models.ExportScopeStudentAttendance,
		models.ExportScopeTeacherAttendance,
		models.ExportScopeTeachingJournal,
		models.ExportScopeSchoolActivityAttendance:
		if isKesiswaanOnly && (scope == models.ExportScopeTeacherAttendance || scope == models.ExportScopeTeachingJournal) {
			return nil, utils.ErrForbidden
		}
	default:
		return nil, validationError("scope", utils.FieldInvalidStatus, "scope export tidak valid")
	}

	wantDomains, err := resolveExportDomains(scope, req.Domains, canViewAll)
	if err != nil {
		return nil, err
	}

	estRows, err := s.estimateExportRows(ctx, fromDate, toDate, req, wantDomains, scope)
	if err != nil {
		return nil, utils.ErrInternal
	}
	if estRows == 0 {
		return &ExportExecutionResult{IsEmpty: true}, nil
	}

	filtersBytes, _ := json.Marshal(req)
	if estRows <= s.syncThreshold {
		content, filename, err := s.buildWorkbook(ctx, fromDate, toDate, req, wantDomains, scope)
		if err != nil {
			return nil, utils.ErrInternal
		}
		now := s.now()
		job := models.ExportJob{
			RequestedByUserID: &actorID,
			Scope:             scope,
			PlatformScope:     platformScope,
			Filters:           filtersBytes,
			Status:            models.ExportStatusProcessing,
			CreatedAt:         now,
		}
		if err := s.db.WithContext(ctx).Create(&job).Error; err == nil {
			if mkErr := os.MkdirAll(exportStorageDir, 0o755); mkErr == nil {
				filePath := filepath.Join(exportStorageDir, fmt.Sprintf("export_%d.xlsx", job.ID))
				if writeErr := os.WriteFile(filePath, content, 0o644); writeErr == nil {
					completedAt := s.now()
					expiresAt := completedAt.Add(exportLinkTTL)
					_ = s.db.WithContext(ctx).Model(&models.ExportJob{}).
						Where("id = ?", job.ID).
						Updates(map[string]interface{}{
							"status":       models.ExportStatusCompleted,
							"file_url":     filePath,
							"expires_at":   expiresAt,
							"completed_at": completedAt,
						}).Error
					s.logExportAudit(ctx, actorID, ActionReportExportRequested, scope, platformScope, job.ID, "")
					s.logExportAudit(ctx, actorID, ActionReportExportCompleted, scope, platformScope, job.ID, "")
				}
			}
		}
		return &ExportExecutionResult{
			IsAsync:     false,
			FileContent: content,
			Filename:    filename,
		}, nil
	}

	now := s.now()
	job := models.ExportJob{
		RequestedByUserID: &actorID,
		Scope:             scope,
		PlatformScope:     platformScope,
		Filters:           filtersBytes,
		Status:            models.ExportStatusPending,
		CreatedAt:         now,
	}
	if err := s.db.WithContext(ctx).Create(&job).Error; err != nil {
		return nil, utils.ErrInternal
	}
	s.logExportAudit(ctx, actorID, ActionReportExportRequested, scope, platformScope, job.ID, "")

	go s.processAsyncExportJob(job.ID, actorID, fromDate, toDate, req, wantDomains, scope, platformScope)

	jobResp := toExportJobResponse(&job, now)
	return &ExportExecutionResult{
		IsAsync: true,
		Job:     &jobResp,
	}, nil
}

func (s *ReportingService) processAsyncExportJob(jobID, actorID int64, fromDate, toDate time.Time, req dto.ReportFilterRequest, wantDomains map[string]bool, scope, platformScope string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	_ = s.db.WithContext(ctx).Model(&models.ExportJob{}).
		Where("id = ?", jobID).
		Update("status", models.ExportStatusProcessing).Error

	failJob := func(errMsg, errCode string) {
		completedAt := s.now()
		_ = s.db.WithContext(ctx).Model(&models.ExportJob{}).
			Where("id = ?", jobID).
			Updates(map[string]interface{}{
				"status":        models.ExportStatusFailed,
				"error_message": errMsg,
				"completed_at":  completedAt,
			}).Error
		s.logExportAudit(ctx, actorID, ActionReportExportFailed, scope, platformScope, jobID, errMsg)
		if s.notifier != nil {
			s.notifier.NotifyExportResult(jobID, actorID, scope, platformScope, nil, errCode)
		}
	}

	content, _, err := s.buildWorkbook(ctx, fromDate, toDate, req, wantDomains, scope)
	if err != nil {
		failJob("Gagal menyusun file Excel laporan", "BUILD_XLSX_FAILED")
		return
	}

	if err := os.MkdirAll(exportStorageDir, 0o755); err != nil {
		failJob("Gagal menyiapkan direktori penyimpanan export", "STORAGE_INIT_FAILED")
		return
	}
	filePath := filepath.Join(exportStorageDir, fmt.Sprintf("export_%d.xlsx", jobID))
	if err := os.WriteFile(filePath, content, 0o644); err != nil {
		failJob("Gagal menulis file export ke storage", "STORAGE_WRITE_FAILED")
		return
	}

	completedAt := s.now()
	expiresAt := completedAt.Add(exportLinkTTL)
	if err := s.db.WithContext(ctx).Model(&models.ExportJob{}).
		Where("id = ?", jobID).
		Updates(map[string]interface{}{
			"status":       models.ExportStatusCompleted,
			"file_url":     filePath,
			"expires_at":   expiresAt,
			"completed_at": completedAt,
		}).Error; err != nil {
		failJob("Gagal memperbarui status export job", "DB_UPDATE_FAILED")
		return
	}

	s.logExportAudit(ctx, actorID, ActionReportExportCompleted, scope, platformScope, jobID, filePath)
	if s.notifier != nil {
		s.notifier.NotifyExportResult(jobID, actorID, scope, platformScope, &expiresAt, "")
	}
}

// ListExportJobs mengembalikan riwayat export milik user login.
func (s *ReportingService) ListExportJobs(ctx context.Context, actorID int64, status string, page, limit int) (*dto.ExportJobListResponse, error) {
	page, limit, err := normalizePageLimit(page, limit)
	if err != nil {
		return nil, err
	}

	q := s.db.WithContext(ctx).Model(&models.ExportJob{}).Where("requested_by_user_id = ?", actorID)
	if st := strings.TrimSpace(status); st != "" {
		q = q.Where("status = ?", st)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, utils.ErrInternal
	}

	var rows []models.ExportJob
	if err := q.Order("created_at DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Find(&rows).Error; err != nil {
		return nil, utils.ErrInternal
	}

	now := s.now()
	items := make([]dto.ExportJobResponse, 0, len(rows))
	for i := range rows {
		items = append(items, toExportJobResponse(&rows[i], now))
	}
	return &dto.ExportJobListResponse{
		Items: items,
		Meta:  buildPaginationMeta(page, limit, total),
	}, nil
}

// GetExportJob mengembalikan detail 1 export job milik user login.
func (s *ReportingService) GetExportJob(ctx context.Context, actorID, jobID int64) (*dto.ExportJobResponse, error) {
	var job models.ExportJob
	if err := s.db.WithContext(ctx).First(&job, "id = ?", jobID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, utils.ErrExportNotFound
		}
		return nil, utils.ErrInternal
	}
	if job.RequestedByUserID == nil || *job.RequestedByUserID != actorID {
		return nil, utils.ErrExportForbidden
	}
	now := s.now()
	if job.Status == models.ExportStatusCompleted && job.ExpiresAt != nil && !job.ExpiresAt.After(now) {
		return nil, utils.ErrExportExpired
	}
	resp := toExportJobResponse(&job, now)
	return &resp, nil
}

// DownloadExportJob memvalidasi kepemilikan, platform, status, dan TTL 24 jam, lalu membaca file.
func (s *ReportingService) DownloadExportJob(ctx context.Context, actorID, jobID int64, clientPlatform string) (pending bool, content []byte, filename string, err error) {
	var job models.ExportJob
	if err := s.db.WithContext(ctx).First(&job, "id = ?", jobID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil, "", utils.ErrExportNotFound
		}
		return false, nil, "", utils.ErrInternal
	}
	if job.RequestedByUserID == nil || *job.RequestedByUserID != actorID {
		return false, nil, "", utils.ErrExportForbidden
	}
	if job.PlatformScope == models.ExportPlatformWebOnly && strings.EqualFold(strings.TrimSpace(clientPlatform), "mobile") {
		return false, nil, "", utils.ErrExportWebOnly
	}
	if job.Status == models.ExportStatusPending || job.Status == models.ExportStatusProcessing {
		return true, nil, "", nil
	}
	if job.Status == models.ExportStatusFailed {
		msg := "Proses export gagal"
		if job.ErrorMessage != nil && *job.ErrorMessage != "" {
			msg = *job.ErrorMessage
		}
		return false, nil, "", utils.ErrExportFailed.WithMessage(msg)
	}
	now := s.now()
	if job.ExpiresAt == nil || !job.ExpiresAt.After(now) {
		return false, nil, "", utils.ErrExportExpired
	}
	if job.FileURL == nil || *job.FileURL == "" {
		return false, nil, "", utils.ErrExportExpired
	}
	data, readErr := os.ReadFile(*job.FileURL)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			return false, nil, "", utils.ErrExportExpired
		}
		return false, nil, "", utils.ErrInternal
	}
	return false, data, fmt.Sprintf("laporan_%s_%d.xlsx", job.Scope, job.ID), nil
}

func (s *ReportingService) parseReportDateRange(startStr, endStr string) (time.Time, time.Time, error) {
	if strings.TrimSpace(startStr) == "" {
		return time.Time{}, time.Time{}, validationError("start_date", utils.FieldRequired, "start_date wajib diisi")
	}
	if strings.TrimSpace(endStr) == "" {
		return time.Time{}, time.Time{}, validationError("end_date", utils.FieldRequired, "end_date wajib diisi")
	}
	from, err := parseDateField("start_date", startStr)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	to, err := parseDateField("end_date", endStr)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if to.Before(from) {
		return time.Time{}, time.Time{}, utils.ErrInvalidDateRange.WithField("end_date", utils.FieldInvalidDateRange, "end_date tidak boleh lebih awal dari start_date")
	}
	if to.Sub(from) > 366*24*time.Hour {
		return time.Time{}, time.Time{}, validationError("end_date", utils.FieldInvalidDateRange, "Rentang laporan maksimal 1 tahun ajaran (366 hari)")
	}
	return from, to, nil
}

func resolveRequestedDomains(domains []string, canViewAll bool) (map[string]bool, error) {
	out := make(map[string]bool)
	if len(domains) == 0 {
		out["student_attendance"] = true
		out["school_activity_attendance"] = true
		if canViewAll {
			out["teacher_attendance"] = true
			out["teaching_journal"] = true
		}
		return out, nil
	}
	for _, raw := range domains {
		for _, part := range strings.Split(raw, ",") {
			d := strings.TrimSpace(strings.ToLower(part))
			if d == "" {
				continue
			}
			switch d {
			case "student_attendance", "school_activity_attendance":
				out[d] = true
			case "teacher_attendance", "teaching_journal":
				if !canViewAll {
					return nil, utils.ErrForbidden
				}
				out[d] = true
			default:
				return nil, validationError("domains", utils.FieldInvalidStatus, "Domain laporan tidak dikenal: "+d)
			}
		}
	}
	return out, nil
}

func resolveExportDomains(scope string, reqDomains []string, canViewAll bool) (map[string]bool, error) {
	switch scope {
	case models.ExportScopeGuruSelf:
		return map[string]bool{"student_attendance": true, "teaching_journal": true}, nil
	case models.ExportScopeWaliKelasSelf:
		return map[string]bool{"student_attendance": true, "school_activity_attendance": true}, nil
	case models.ExportScopeStudentAttendance:
		return map[string]bool{"student_attendance": true}, nil
	case models.ExportScopeTeacherAttendance:
		return map[string]bool{"teacher_attendance": true}, nil
	case models.ExportScopeTeachingJournal:
		return map[string]bool{"teaching_journal": true}, nil
	case models.ExportScopeSchoolActivityAttendance:
		return map[string]bool{"school_activity_attendance": true}, nil
	default:
		return resolveRequestedDomains(reqDomains, canViewAll)
	}
}

func (s *ReportingService) findTeacherIDByUserID(ctx context.Context, userID int64) (int64, error) {
	var id int64
	if err := s.db.WithContext(ctx).Table("teachers").Where("user_id = ?", userID).Pluck("id", &id).Error; err != nil {
		return 0, utils.ErrInternal
	}
	if id == 0 {
		return 0, utils.ErrForbidden
	}
	return id, nil
}

func (s *ReportingService) findActiveWaliClass(ctx context.Context, userID int64) (*models.Class, error) {
	var cls models.Class
	err := s.db.WithContext(ctx).Where("wali_kelas_user_id = ? AND is_active = true", userID).First(&cls).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &cls, nil
}

func (s *ReportingService) queryStudentAttendanceDomain(ctx context.Context, fromDate, toDate time.Time, classID, studentID, teacherID, subjectID *int64) (*dto.ReportStudentAttendanceDomain, error) {
	q := s.db.WithContext(ctx).Table("student_attendances sa").
		Joins("JOIN schedules sc ON sc.id = sa.schedule_id").
		Where("sc.type = ? AND sc.date >= ? AND sc.date <= ?", models.ScheduleTypeLesson, fromDate.Format(dateFormatYYYYMMDD), toDate.Format(dateFormatYYYYMMDD))
	if classID != nil {
		q = q.Where("sc.class_id = ?", *classID)
	}
	if studentID != nil {
		q = q.Where("sa.student_id = ?", *studentID)
	}
	if teacherID != nil {
		q = q.Where("sc.teacher_id = ?", *teacherID)
	}
	if subjectID != nil {
		q = q.Where("sc.subject_id = ?", *subjectID)
	}

	var agg struct {
		Total      int64 `gorm:"column:total"`
		Hadir      int64 `gorm:"column:hadir"`
		Izin       int64 `gorm:"column:izin"`
		Sakit      int64 `gorm:"column:sakit"`
		Alpha      int64 `gorm:"column:alpha"`
		Dispensasi int64 `gorm:"column:dispensasi"`
	}
	if err := q.Select(`
		COUNT(*) AS total,
		COUNT(*) FILTER (WHERE sa.status = 'hadir') AS hadir,
		COUNT(*) FILTER (WHERE sa.status = 'izin') AS izin,
		COUNT(*) FILTER (WHERE sa.status = 'sakit') AS sakit,
		COUNT(*) FILTER (WHERE sa.status = 'alpha') AS alpha,
		COUNT(*) FILTER (WHERE sa.status = 'dispensasi') AS dispensasi
	`).Scan(&agg).Error; err != nil {
		return nil, err
	}

	pct := 0.0
	if agg.Total > 0 {
		pct = float64(agg.Hadir+agg.Dispensasi) * 100 / float64(agg.Total)
	}
	return &dto.ReportStudentAttendanceDomain{
		TotalRecords:      agg.Total,
		HadirCount:        agg.Hadir,
		IzinCount:         agg.Izin,
		SakitCount:        agg.Sakit,
		AlphaCount:        agg.Alpha,
		DispensasiCount:   agg.Dispensasi,
		AttendancePercent: pct,
	}, nil
}

func (s *ReportingService) queryTeacherAttendanceDomain(ctx context.Context, fromDate, toDate time.Time, classID, teacherID, subjectID *int64) (*dto.ReportTeacherAttendanceDomain, error) {
	q := s.db.WithContext(ctx).Table("teacher_attendances ta").
		Joins("JOIN schedules sc ON sc.id = ta.schedule_id").
		Where("sc.type = ? AND sc.date >= ? AND sc.date <= ?", models.ScheduleTypeLesson, fromDate.Format(dateFormatYYYYMMDD), toDate.Format(dateFormatYYYYMMDD))
	if classID != nil {
		q = q.Where("sc.class_id = ?", *classID)
	}
	if teacherID != nil {
		q = q.Where("(sc.teacher_id = ? OR ta.confirmed_teacher_id = ?)", *teacherID, *teacherID)
	}
	if subjectID != nil {
		q = q.Where("sc.subject_id = ?", *subjectID)
	}

	var agg struct {
		Total         int64 `gorm:"column:total"`
		Hadir         int64 `gorm:"column:hadir"`
		GuruPengganti int64 `gorm:"column:guru_pengganti"`
		TidakHadir    int64 `gorm:"column:tidak_hadir"`
		SelfConfirmed int64 `gorm:"column:self_confirmed"`
	}
	if err := q.Select(`
		COUNT(*) AS total,
		COUNT(*) FILTER (WHERE ta.status = 'hadir') AS hadir,
		COUNT(*) FILTER (WHERE ta.status = 'guru_pengganti') AS guru_pengganti,
		COUNT(*) FILTER (WHERE ta.status = 'tidak_hadir') AS tidak_hadir,
		COUNT(*) FILTER (WHERE ta.is_self_confirmed = true) AS self_confirmed
	`).Scan(&agg).Error; err != nil {
		return nil, err
	}
	return &dto.ReportTeacherAttendanceDomain{
		TotalSchedules:     agg.Total,
		HadirCount:         agg.Hadir,
		GuruPenggantiCount: agg.GuruPengganti,
		TidakHadirCount:    agg.TidakHadir,
		SelfConfirmedCount: agg.SelfConfirmed,
	}, nil
}

func (s *ReportingService) queryTeachingJournalDomain(ctx context.Context, fromDate, toDate time.Time, classID, teacherID, subjectID *int64) (*dto.ReportTeachingJournalDomain, error) {
	q := s.db.WithContext(ctx).Table("schedules sc").
		Joins("LEFT JOIN teaching_journals tj ON tj.schedule_id = sc.id").
		Joins("LEFT JOIN teacher_attendances ta ON ta.schedule_id = sc.id").
		Joins("LEFT JOIN school_holidays sh ON sh.date = sc.date AND sh.is_active = true").
		Where("sc.type = ? AND sh.id IS NULL AND sc.date >= ? AND sc.date <= ?", models.ScheduleTypeLesson, fromDate.Format(dateFormatYYYYMMDD), toDate.Format(dateFormatYYYYMMDD))
	if classID != nil {
		q = q.Where("sc.class_id = ?", *classID)
	}
	if teacherID != nil {
		q = q.Where("((ta.status = 'guru_pengganti' AND ta.confirmed_teacher_id = ?) OR (COALESCE(ta.status, '') <> 'guru_pengganti' AND sc.teacher_id = ?) OR tj.filled_by_teacher_id = ?)", *teacherID, *teacherID, *teacherID)
	}
	if subjectID != nil {
		q = q.Where("sc.subject_id = ?", *subjectID)
	}

	var agg struct {
		Total  int64 `gorm:"column:total"`
		Filled int64 `gorm:"column:filled"`
	}
	if err := q.Select(`
		COUNT(*) AS total,
		COUNT(tj.id) AS filled
	`).Scan(&agg).Error; err != nil {
		return nil, err
	}
	pct := 0.0
	if agg.Total > 0 {
		pct = float64(agg.Filled) * 100 / float64(agg.Total)
	}
	return &dto.ReportTeachingJournalDomain{
		TotalRequiredSchedules: agg.Total,
		TotalFilled:            agg.Filled,
		TotalUnfilled:          agg.Total - agg.Filled,
		CompletionPercent:      pct,
	}, nil
}

func (s *ReportingService) queryGuruSelfJournalDomain(ctx context.Context, fromDate, toDate time.Time, teacherID int64) (*dto.ReportTeachingJournalDomain, error) {
	return s.queryTeachingJournalDomain(ctx, fromDate, toDate, nil, &teacherID, nil)
}

func (s *ReportingService) querySchoolActivityDomain(ctx context.Context, fromDate, toDate time.Time, classID, studentID *int64) (*dto.ReportSchoolActivityDomain, error) {
	actCountQ := s.db.WithContext(ctx).Table("school_activities sa").
		Where("sa.date >= ? AND sa.date <= ?", fromDate.Format(dateFormatYYYYMMDD), toDate.Format(dateFormatYYYYMMDD))
	if classID != nil {
		actCountQ = actCountQ.Joins("JOIN school_activity_classes sac ON sac.school_activity_id = sa.id").
			Where("sac.class_id = ?", *classID)
	}
	var totalAct int64
	if err := actCountQ.Distinct("sa.id").Count(&totalAct).Error; err != nil {
		return nil, err
	}

	q := s.db.WithContext(ctx).Table("activity_attendances aa").
		Joins("JOIN school_activities sa ON sa.id = aa.school_activity_id").
		Where("sa.date >= ? AND sa.date <= ?", fromDate.Format(dateFormatYYYYMMDD), toDate.Format(dateFormatYYYYMMDD))
	if classID != nil {
		q = q.Where("aa.class_id = ?", *classID)
	}
	if studentID != nil {
		q = q.Where("aa.student_id = ?", *studentID)
	}

	var agg struct {
		Total      int64 `gorm:"column:total"`
		Hadir      int64 `gorm:"column:hadir"`
		Izin       int64 `gorm:"column:izin"`
		Sakit      int64 `gorm:"column:sakit"`
		Alpha      int64 `gorm:"column:alpha"`
		Dispensasi int64 `gorm:"column:dispensasi"`
	}
	if err := q.Select(`
		COUNT(*) AS total,
		COUNT(*) FILTER (WHERE aa.status = 'hadir') AS hadir,
		COUNT(*) FILTER (WHERE aa.status = 'izin') AS izin,
		COUNT(*) FILTER (WHERE aa.status = 'sakit') AS sakit,
		COUNT(*) FILTER (WHERE aa.status = 'alpha') AS alpha,
		COUNT(*) FILTER (WHERE aa.status = 'dispensasi') AS dispensasi
	`).Scan(&agg).Error; err != nil {
		return nil, err
	}

	pct := 0.0
	if agg.Total > 0 {
		pct = float64(agg.Hadir+agg.Dispensasi) * 100 / float64(agg.Total)
	}
	return &dto.ReportSchoolActivityDomain{
		TotalActivities:   totalAct,
		TotalRecords:      agg.Total,
		HadirCount:        agg.Hadir,
		IzinCount:         agg.Izin,
		SakitCount:        agg.Sakit,
		AlphaCount:        agg.Alpha,
		DispensasiCount:   agg.Dispensasi,
		AttendancePercent: pct,
	}, nil
}

func (s *ReportingService) estimateExportRows(ctx context.Context, fromDate, toDate time.Time, req dto.ReportFilterRequest, wantDomains map[string]bool, scope string) (int64, error) {
	var total int64
	if wantDomains["student_attendance"] {
		d, err := s.queryStudentAttendanceDomain(ctx, fromDate, toDate, req.ClassID, req.StudentID, req.TeacherID, req.SubjectID)
		if err != nil {
			return 0, err
		}
		total += d.TotalRecords
	}
	if wantDomains["teacher_attendance"] {
		d, err := s.queryTeacherAttendanceDomain(ctx, fromDate, toDate, req.ClassID, req.TeacherID, req.SubjectID)
		if err != nil {
			return 0, err
		}
		total += d.TotalSchedules
	}
	if wantDomains["teaching_journal"] {
		d, err := s.queryTeachingJournalDomain(ctx, fromDate, toDate, req.ClassID, req.TeacherID, req.SubjectID)
		if err != nil {
			return 0, err
		}
		total += d.TotalRequiredSchedules
	}
	if wantDomains["school_activity_attendance"] {
		d, err := s.querySchoolActivityDomain(ctx, fromDate, toDate, req.ClassID, req.StudentID)
		if err != nil {
			return 0, err
		}
		total += d.TotalRecords
	}
	_ = scope
	return total, nil
}

func (s *ReportingService) buildWorkbook(ctx context.Context, fromDate, toDate time.Time, req dto.ReportFilterRequest, wantDomains map[string]bool, scope string) ([]byte, string, error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	defaultSheet := f.GetSheetName(0)
	firstSheetUsed := false

	addSheet := func(name string, headers []string, rows [][]interface{}) error {
		if !firstSheetUsed {
			_ = f.SetSheetName(defaultSheet, name)
			firstSheetUsed = true
		} else {
			_, _ = f.NewSheet(name)
		}
		for cIdx, h := range headers {
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, 1)
			_ = f.SetCellValue(name, cell, h)
		}
		for rIdx, r := range rows {
			for cIdx, v := range r {
				cell, _ := excelize.CoordinatesToCellName(cIdx+1, rIdx+2)
				_ = f.SetCellValue(name, cell, v)
			}
		}
		return nil
	}

	fromStr := fromDate.Format(dateFormatYYYYMMDD)
	toStr := toDate.Format(dateFormatYYYYMMDD)

	if wantDomains["student_attendance"] {
		sheetName := "Absensi Siswa"
		if scope == models.ExportScopeGuruSelf {
			sheetName = "Absensi Siswa yang Diajar"
		} else if scope == models.ExportScopeWaliKelasSelf {
			sheetName = "Absensi Pelajaran"
		}
		var rows []struct {
			Date      string `gorm:"column:date"`
			ClassName string `gorm:"column:class_name"`
			Subject   string `gorm:"column:subject_name"`
			Student   string `gorm:"column:student_name"`
			NISN      string `gorm:"column:nisn"`
			Status    string `gorm:"column:status"`
			Source    string `gorm:"column:source"`
		}
		q := s.db.WithContext(ctx).Table("student_attendances sa").
			Select("to_char(sc.date, 'YYYY-MM-DD') AS date, cl.name AS class_name, sub.name AS subject_name, u.name AS student_name, st.nisn, sa.status, sa.source").
			Joins("JOIN schedules sc ON sc.id = sa.schedule_id").
			Joins("JOIN classes cl ON cl.id = sc.class_id").
			Joins("JOIN subjects sub ON sub.id = sc.subject_id").
			Joins("JOIN students st ON st.id = sa.student_id").
			Joins("JOIN users u ON u.id = st.user_id").
			Where("sc.type = ? AND sc.date >= ? AND sc.date <= ?", models.ScheduleTypeLesson, fromStr, toStr)
		if req.ClassID != nil {
			q = q.Where("sc.class_id = ?", *req.ClassID)
		}
		if req.StudentID != nil {
			q = q.Where("sa.student_id = ?", *req.StudentID)
		}
		if req.TeacherID != nil {
			q = q.Where("sc.teacher_id = ?", *req.TeacherID)
		}
		if req.SubjectID != nil {
			q = q.Where("sc.subject_id = ?", *req.SubjectID)
		}
		_ = q.Order("sc.date ASC, cl.name ASC, u.name ASC").Scan(&rows).Error

		data := make([][]interface{}, 0, len(rows))
		for _, r := range rows {
			data = append(data, []interface{}{r.Date, r.ClassName, r.Subject, r.Student, r.NISN, r.Status, r.Source})
		}
		_ = addSheet(sheetName, []string{"Tanggal", "Kelas", "Mata Pelajaran", "Nama Siswa", "NISN", "Status", "Sumber"}, data)
	}

	if wantDomains["teacher_attendance"] {
		var rows []struct {
			Date          string `gorm:"column:date"`
			ClassName     string `gorm:"column:class_name"`
			Subject       string `gorm:"column:subject_name"`
			TeacherName   string `gorm:"column:teacher_name"`
			Status        string `gorm:"column:status"`
			SelfConfirmed bool   `gorm:"column:is_self_confirmed"`
			Method        string `gorm:"column:method"`
		}
		q := s.db.WithContext(ctx).Table("teacher_attendances ta").
			Select("to_char(sc.date, 'YYYY-MM-DD') AS date, cl.name AS class_name, sub.name AS subject_name, u.name AS teacher_name, ta.status, ta.is_self_confirmed, COALESCE(ta.confirmation_method::text, '-') AS method").
			Joins("JOIN schedules sc ON sc.id = ta.schedule_id").
			Joins("JOIN classes cl ON cl.id = sc.class_id").
			Joins("JOIN subjects sub ON sub.id = sc.subject_id").
			Joins("JOIN teachers t ON t.id = sc.teacher_id").
			Joins("JOIN users u ON u.id = t.user_id").
			Where("sc.type = ? AND sc.date >= ? AND sc.date <= ?", models.ScheduleTypeLesson, fromStr, toStr)
		if req.ClassID != nil {
			q = q.Where("sc.class_id = ?", *req.ClassID)
		}
		if req.TeacherID != nil {
			q = q.Where("(sc.teacher_id = ? OR ta.confirmed_teacher_id = ?)", *req.TeacherID, *req.TeacherID)
		}
		if req.SubjectID != nil {
			q = q.Where("sc.subject_id = ?", *req.SubjectID)
		}
		_ = q.Order("sc.date ASC, cl.name ASC").Scan(&rows).Error

		data := make([][]interface{}, 0, len(rows))
		for _, r := range rows {
			selfStr := "Tidak"
			if r.SelfConfirmed {
				selfStr = "Ya"
			}
			data = append(data, []interface{}{r.Date, r.ClassName, r.Subject, r.TeacherName, r.Status, selfStr, r.Method})
		}
		_ = addSheet("Kehadiran Guru", []string{"Tanggal", "Kelas", "Mata Pelajaran", "Guru Terjadwal", "Status", "Konfirmasi Mandiri", "Metode"}, data)
	}

	if wantDomains["teaching_journal"] {
		sheetName := "Jurnal Mengajar"
		if scope == models.ExportScopeGuruSelf {
			sheetName = "Jurnal Saya"
		}
		var rows []struct {
			Date        string `gorm:"column:date"`
			ClassName   string `gorm:"column:class_name"`
			Subject     string `gorm:"column:subject_name"`
			TeacherName string `gorm:"column:teacher_name"`
			Materi      string `gorm:"column:materi"`
			Filled      bool   `gorm:"column:filled"`
		}
		q := s.db.WithContext(ctx).Table("schedules sc").
			Select("to_char(sc.date, 'YYYY-MM-DD') AS date, cl.name AS class_name, sub.name AS subject_name, u.name AS teacher_name, COALESCE(tj.materi, '-') AS materi, (tj.id IS NOT NULL) AS filled").
			Joins("JOIN classes cl ON cl.id = sc.class_id").
			Joins("JOIN subjects sub ON sub.id = sc.subject_id").
			Joins("JOIN teachers t ON t.id = sc.teacher_id").
			Joins("JOIN users u ON u.id = t.user_id").
			Joins("LEFT JOIN teaching_journals tj ON tj.schedule_id = sc.id").
			Joins("LEFT JOIN teacher_attendances ta ON ta.schedule_id = sc.id").
			Joins("LEFT JOIN school_holidays sh ON sh.date = sc.date AND sh.is_active = true").
			Where("sc.type = ? AND sh.id IS NULL AND sc.date >= ? AND sc.date <= ?", models.ScheduleTypeLesson, fromStr, toStr)
		if req.ClassID != nil {
			q = q.Where("sc.class_id = ?", *req.ClassID)
		}
		if req.TeacherID != nil {
			q = q.Where("((ta.status = 'guru_pengganti' AND ta.confirmed_teacher_id = ?) OR (COALESCE(ta.status, '') <> 'guru_pengganti' AND sc.teacher_id = ?) OR tj.filled_by_teacher_id = ?)", *req.TeacherID, *req.TeacherID, *req.TeacherID)
		}
		if req.SubjectID != nil {
			q = q.Where("sc.subject_id = ?", *req.SubjectID)
		}
		_ = q.Order("sc.date ASC, cl.name ASC").Scan(&rows).Error

		data := make([][]interface{}, 0, len(rows))
		for _, r := range rows {
			st := "Belum Diisi"
			if r.Filled {
				st = "Terisi"
			}
			data = append(data, []interface{}{r.Date, r.ClassName, r.Subject, r.TeacherName, st, r.Materi})
		}
		_ = addSheet(sheetName, []string{"Tanggal", "Kelas", "Mata Pelajaran", "Guru", "Status", "Materi"}, data)
	}

	if wantDomains["school_activity_attendance"] {
		sheetName := "Kegiatan Sekolah"
		if scope == models.ExportScopeWaliKelasSelf {
			sheetName = "Absensi Kegiatan"
		}
		var rows []struct {
			Date         string `gorm:"column:date"`
			ActivityName string `gorm:"column:activity_name"`
			ClassName    string `gorm:"column:class_name"`
			StudentName  string `gorm:"column:student_name"`
			Status       string `gorm:"column:status"`
			Source       string `gorm:"column:source"`
		}
		q := s.db.WithContext(ctx).Table("activity_attendances aa").
			Select("to_char(sa.date, 'YYYY-MM-DD') AS date, sa.name AS activity_name, cl.name AS class_name, u.name AS student_name, aa.status, aa.source").
			Joins("JOIN school_activities sa ON sa.id = aa.school_activity_id").
			Joins("JOIN classes cl ON cl.id = aa.class_id").
			Joins("JOIN students st ON st.id = aa.student_id").
			Joins("JOIN users u ON u.id = st.user_id").
			Where("sa.date >= ? AND sa.date <= ?", fromStr, toStr)
		if req.ClassID != nil {
			q = q.Where("aa.class_id = ?", *req.ClassID)
		}
		if req.StudentID != nil {
			q = q.Where("aa.student_id = ?", *req.StudentID)
		}
		_ = q.Order("sa.date ASC, sa.name ASC, cl.name ASC, u.name ASC").Scan(&rows).Error

		data := make([][]interface{}, 0, len(rows))
		for _, r := range rows {
			data = append(data, []interface{}{r.Date, r.ActivityName, r.ClassName, r.StudentName, r.Status, r.Source})
		}
		_ = addSheet(sheetName, []string{"Tanggal", "Nama Kegiatan", "Kelas", "Nama Siswa", "Status", "Sumber"}, data)
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, "", err
	}
	filename := fmt.Sprintf("laporan_%s_%s_sd_%s.xlsx", scope, fromStr, toStr)
	return buf.Bytes(), filename, nil
}

func (s *ReportingService) logExportAudit(ctx context.Context, actorID int64, action, scope, platformScope string, jobID int64, detail string) {
	snap, _ := marshalAuditSnapshot(map[string]interface{}{
		"job_id":         jobID,
		"scope":          scope,
		"platform_scope": platformScope,
		"detail":         detail,
	})
	_ = s.audit.LogTx(ctx, s.db, AuditEvent{
		ActorID:       actorID,
		IsSystemActor: action != ActionReportExportRequested,
		TargetType:    "EXPORT_JOB",
		TargetID:      jobID,
		Action:        action,
		EpicSource:    EpicSourceRekapExport,
		Snapshot:      snap,
	})
}

func toExportJobResponse(job *models.ExportJob, now time.Time) dto.ExportJobResponse {
	isExpired := job.Status == models.ExportStatusCompleted && job.ExpiresAt != nil && !job.ExpiresAt.After(now)
	var downloadURL *string
	if job.Status == models.ExportStatusCompleted && !isExpired {
		u := fmt.Sprintf("/api/v1/reports/export/%d/download", job.ID)
		downloadURL = &u
	}
	return dto.ExportJobResponse{
		ID:            job.ID,
		Scope:         job.Scope,
		PlatformScope: job.PlatformScope,
		Status:        job.Status,
		Filters:       job.Filters,
		DownloadURL:   downloadURL,
		ErrorMessage:  job.ErrorMessage,
		IsExpired:     isExpired,
		ExpiresAt:     job.ExpiresAt,
		CreatedAt:     job.CreatedAt,
		CompletedAt:   job.CompletedAt,
	}
}

var _ = log.Print
