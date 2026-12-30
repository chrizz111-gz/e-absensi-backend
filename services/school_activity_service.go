package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/repositories"
	"e-absensi-backend/utils"
)

// ListSchoolActivities mengambil daftar kegiatan sekolah.
func (s *ScheduleService) ListSchoolActivities(ctx context.Context, filter dto.SchoolActivityListFilter) (*dto.SchoolActivityListResponse, error) {
	page, limit, err := normalizePageLimit(filter.Page, filter.Limit)
	if err != nil {
		return nil, err
	}
	dateFrom, dateTo, err := s.resolveDateRange(filter.DateFrom, filter.DateTo)
	if err != nil {
		return nil, err
	}
	items, total, err := s.activities.List(repositories.SchoolActivityListParams{
		Page:     page,
		Limit:    limit,
		DateFrom: &dateFrom,
		DateTo:   &dateTo,
		ClassID:  filter.ClassID,
		Q:        filter.Q,
	})
	if err != nil {
		return nil, utils.ErrInternal
	}
	respItems := make([]dto.SchoolActivityResponse, 0, len(items))
	actIDs := make([]int64, 0, len(items))
	for i := range items {
		actIDs = append(actIDs, items[i].ID)
	}
	fromScheduleSet := make(map[int64]bool)
	filledCountByAct := make(map[int64]int64)
	totalStudentsByAct := make(map[int64]int64)
	if len(actIDs) > 0 {
		var linkedIDs []int64
		_ = s.db.WithContext(ctx).Table("schedules").
			Where("school_activity_id IN ?", actIDs).
			Distinct("school_activity_id").
			Pluck("school_activity_id", &linkedIDs).Error
		for _, id := range linkedIDs {
			fromScheduleSet[id] = true
		}

		var filledRows []struct {
			ActivityID int64 `gorm:"column:school_activity_id"`
			Total      int64 `gorm:"column:total"`
		}
		_ = s.db.WithContext(ctx).Table("activity_attendances").
			Select("school_activity_id, COUNT(*) AS total").
			Where("school_activity_id IN ?", actIDs).
			Group("school_activity_id").
			Scan(&filledRows).Error
		for _, r := range filledRows {
			filledCountByAct[r.ActivityID] = r.Total
		}

		var targetRows []struct {
			ActivityID int64 `gorm:"column:school_activity_id"`
			Total      int64 `gorm:"column:total"`
		}
		_ = s.db.WithContext(ctx).Table("school_activity_classes sac").
			Select("sac.school_activity_id, COUNT(st.id) AS total").
			Joins("JOIN students st ON st.class_id = sac.class_id").
			Joins("JOIN users u ON u.id = st.user_id AND u.is_active = true").
			Where("sac.school_activity_id IN ?", actIDs).
			Group("sac.school_activity_id").
			Scan(&targetRows).Error
		for _, r := range targetRows {
			totalStudentsByAct[r.ActivityID] = r.Total
		}
	}

	for i := range items {
		r := toSchoolActivityResponse(&items[i])
		if fromScheduleSet[r.ID] {
			r.Source = "from_schedules"
		} else {
			r.Source = "manual"
		}
		filled := filledCountByAct[r.ID]
		target := totalStudentsByAct[r.ID]
		switch {
		case filled == 0:
			r.AttendanceStatus = "belum_diisi"
		case target > 0 && filled >= target:
			r.AttendanceStatus = "selesai"
		default:
			r.AttendanceStatus = "sebagian"
		}
		respItems = append(respItems, r)
	}
	return &dto.SchoolActivityListResponse{
		Items:    respItems,
		DateFrom: dateFrom.Format(dateFormatYYYYMMDD),
		DateTo:   dateTo.Format(dateFormatYYYYMMDD),
		Meta:     buildPaginationMeta(page, limit, total),
	}, nil
}

// GetSchoolActivity mengambil detail kegiatan sekolah.
func (s *ScheduleService) GetSchoolActivity(ctx context.Context, id int64) (*dto.SchoolActivityResponse, error) {
	item, err := s.activities.FindByID(id)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrSchoolActivityNotFound
		}
		return nil, utils.ErrInternal
	}
	resp := toSchoolActivityResponse(item)
	return &resp, nil
}

// CreateSchoolActivity membuat kegiatan terpusat dan mengonversi jadwal
// pelajaran yang beririsan menjadi type kegiatan tanpa menghapus subject_id
// maupun teacher_id.
func (s *ScheduleService) CreateSchoolActivity(ctx context.Context, actorID int64, req dto.CreateSchoolActivityRequest) (*dto.CreateSchoolActivityResponse, error) {
	date, err := parseDateField("date", req.Date)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, validationError("name", utils.FieldRequired, "name wajib diisi")
	}
	start, ok := normalizeTimeHHMM(req.StartTime)
	if !ok {
		return nil, validationError("start_time", utils.FieldInvalidTime, "start_time harus berformat HH:MM")
	}
	end, ok := normalizeTimeHHMM(req.EndTime)
	if !ok {
		return nil, validationError("end_time", utils.FieldInvalidTime, "end_time harus berformat HH:MM")
	}
	if start >= end {
		return nil, validationError("end_time", utils.FieldInvalidTimeRange, "start_time harus lebih awal dari end_time")
	}

	classIDs, err := s.resolveActivityClassIDs(ctx, req.ClassIDs, req.AllActiveClasses)
	if err != nil {
		return nil, err
	}
	if len(classIDs) == 0 {
		return nil, validationError("class_ids", utils.FieldRequired, "Pilih minimal satu kelas atau aktifkan all_active_classes")
	}

	now := s.now()
	createdBy := actorID
	var activityID int64
	var converted int64
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txActivities := s.activities.WithTx(tx)
		txSchedules := s.schedules.WithTx(tx)

		activity := models.SchoolActivity{
			Date:      date,
			Name:      name,
			StartTime: start,
			EndTime:   end,
			CreatedBy: &createdBy,
			UpdatedAt: now,
		}
		if err := txActivities.Create(&activity, classIDs); err != nil {
			return err
		}
		activityID = activity.ID

		overlapping, err := txSchedules.FindLessonSchedulesOverlappingForClasses(date, classIDs, start, end, true)
		if err != nil {
			return err
		}
		if len(overlapping) > 0 {
			ids := make([]int64, 0, len(overlapping))
			for i := range overlapping {
				inUse, err := txSchedules.HasAnyDependentRecords(overlapping[i].ID)
				if err != nil {
					return err
				}
				if inUse {
					return utils.ErrScheduleInUse.WithMessage("Kegiatan tidak dapat dibuat karena salah satu jadwal yang beririsan sudah memiliki absensi/jurnal")
				}
				ids = append(ids, overlapping[i].ID)
			}
			converted, err = txSchedules.ConvertSchedulesToActivity(ids, activity.ID)
			if err != nil {
				return err
			}
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"activity":            activity,
			"class_ids":           classIDs,
			"converted_schedules": converted,
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeSchoolActivity,
			TargetID:   activity.ID,
			Action:     ActionSchoolActivityCreated,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	item, err := s.activities.FindByID(activityID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	if s.notifier != nil {
		s.notifier.NotifySchoolActivity(activityID, date.Format(dateFormatYYYYMMDD), name, classIDs, false)
	}
	return &dto.CreateSchoolActivityResponse{
		Activity:           toSchoolActivityResponse(item),
		ConvertedSchedules: converted,
	}, nil
}

// DeleteSchoolActivity membatalkan kegiatan dan mengembalikan jadwal terkait
// menjadi pelajaran bila belum ada absensi kegiatan.
func (s *ScheduleService) DeleteSchoolActivity(ctx context.Context, actorID, id int64) (*dto.DeleteSchoolActivityResponse, error) {
	var reverted int64
	var actName, actDate string
	var classIDs []int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txActivities := s.activities.WithTx(tx)
		locked, err := txActivities.FindByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrSchoolActivityNotFound
			}
			return utils.ErrInternal
		}
		hasAttendance, err := txActivities.HasAttendance(id)
		if err != nil {
			return err
		}
		if hasAttendance {
			return utils.ErrSchoolActivityInUse
		}

		actName = locked.Name
		actDate = locked.Date.Format(dateFormatYYYYMMDD)
		if err := tx.Table("school_activity_classes").
			Where("school_activity_id = ?", id).
			Pluck("class_id", &classIDs).Error; err != nil {
			return err
		}

		reverted, err = s.schedules.WithTx(tx).RevertActivitySchedules(id)
		if err != nil {
			return err
		}
		if s.notifier != nil {
			if err := s.notifier.DeleteSchoolActivityNotificationsTx(tx, id); err != nil {
				return err
			}
		}
		if _, err := txActivities.Delete(id); err != nil {
			return err
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"activity":           locked,
			"reverted_schedules": reverted,
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeSchoolActivity,
			TargetID:   id,
			Action:     ActionSchoolActivityDeleted,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}
	if s.notifier != nil {
		s.notifier.NotifySchoolActivity(id, actDate, actName, classIDs, true)
	}
	return &dto.DeleteSchoolActivityResponse{ID: id, RevertedSchedules: reverted}, nil
}

// CreateSchoolActivityFromSchedules membuat kegiatan sekolah dari daftar jadwal pelajaran (F4.6 Jalur A).
func (s *ScheduleService) CreateSchoolActivityFromSchedules(ctx context.Context, actorID int64, req dto.CreateSchoolActivityFromSchedulesRequest) (*dto.CreateSchoolActivityResponse, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, validationError("name", utils.FieldRequired, "name wajib diisi")
	}
	if len(req.ScheduleIDs) == 0 {
		return nil, validationError("schedule_ids", utils.FieldRequired, "schedule_ids wajib diisi")
	}

	now := s.now()
	createdBy := actorID
	var activityID int64
	var converted int64

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txActivities := s.activities.WithTx(tx)
		txSchedules := s.schedules.WithTx(tx)

		var schedules []models.Schedule
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id IN ?", req.ScheduleIDs).
			Order("start_time ASC, id ASC").
			Find(&schedules).Error; err != nil {
			return utils.ErrInternal
		}
		if len(schedules) != len(req.ScheduleIDs) {
			return utils.ErrScheduleNotFound
		}

		date := schedules[0].ScheduleDate
		minStart := schedules[0].StartTime
		maxEnd := schedules[0].EndTime
		classSet := make(map[int64]bool)
		classIDs := make([]int64, 0, len(schedules))

		for _, sc := range schedules {
			if sc.ScheduleType != models.ScheduleTypeLesson {
				return utils.ErrScheduleAlreadyActivity
			}
			if sc.ScheduleDate.Format(dateFormatYYYYMMDD) != date.Format(dateFormatYYYYMMDD) {
				return validationError("schedule_ids", utils.FieldInvalidDate, "Semua jadwal yang dikonversi harus berada pada tanggal yang sama")
			}
			inUse, err := txSchedules.HasAnyDependentRecords(sc.ID)
			if err != nil {
				return err
			}
			if inUse {
				return utils.ErrScheduleInUse
			}
			if sc.StartTime < minStart {
				minStart = sc.StartTime
			}
			if sc.EndTime > maxEnd {
				maxEnd = sc.EndTime
			}
			if !classSet[sc.ClassID] {
				classSet[sc.ClassID] = true
				classIDs = append(classIDs, sc.ClassID)
			}
		}

		activity := models.SchoolActivity{
			Date:      date,
			Name:      name,
			StartTime: minStart,
			EndTime:   maxEnd,
			CreatedBy: &createdBy,
			UpdatedAt: now,
		}
		if err := txActivities.Create(&activity, classIDs); err != nil {
			return err
		}
		activityID = activity.ID

		var convertErr error
		converted, convertErr = txSchedules.ConvertSchedulesToActivity(req.ScheduleIDs, activity.ID)
		if convertErr != nil {
			return convertErr
		}

		snap, _ := marshalAuditSnapshot(map[string]interface{}{
			"activity":            activity,
			"class_ids":           classIDs,
			"converted_schedules": converted,
		})
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeSchoolActivity,
			TargetID:   activity.ID,
			Action:     ActionSchoolActivityCreated,
			Snapshot:   snap,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	item, err := s.activities.FindByID(activityID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	if s.notifier != nil {
		cIDs := make([]int64, 0, len(item.Classes))
		for _, cl := range item.Classes {
			cIDs = append(cIDs, cl.ID)
		}
		s.notifier.NotifySchoolActivity(activityID, item.Date.Format(dateFormatYYYYMMDD), item.Name, cIDs, false)
	}
	return &dto.CreateSchoolActivityResponse{
		Activity:           toSchoolActivityResponse(item),
		ConvertedSchedules: converted,
	}, nil
}

// UpdateSchoolActivity memperbarui metadata kegiatan sekolah dengan optimistic locking (F4.6).
func (s *ScheduleService) UpdateSchoolActivity(ctx context.Context, actorID, id int64, req dto.UpdateSchoolActivityRequest) (*dto.SchoolActivityResponse, error) {
	if req.UpdatedAt == nil {
		return nil, validationError("updated_at", utils.FieldRequired, "updated_at wajib diisi")
	}
	now := s.now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txActivities := s.activities.WithTx(tx)
		locked, err := txActivities.FindByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrSchoolActivityNotFound
			}
			return utils.ErrInternal
		}
		if !sameTimestamp(*req.UpdatedAt, locked.UpdatedAt) {
			return utils.ErrStaleData
		}

		newName := locked.Name
		if req.Name != nil {
			trimmed := strings.TrimSpace(*req.Name)
			if trimmed == "" {
				return validationError("name", utils.FieldRequired, "name tidak boleh kosong")
			}
			newName = trimmed
		}
		newStart := locked.StartTime
		if req.StartTime != nil {
			t, ok := normalizeTimeHHMM(*req.StartTime)
			if !ok {
				return validationError("start_time", utils.FieldInvalidTime, "start_time harus berformat HH:MM")
			}
			newStart = t
		}
		newEnd := locked.EndTime
		if req.EndTime != nil {
			t, ok := normalizeTimeHHMM(*req.EndTime)
			if !ok {
				return validationError("end_time", utils.FieldInvalidTime, "end_time harus berformat HH:MM")
			}
			newEnd = t
		}
		if newStart >= newEnd {
			return validationError("end_time", utils.FieldInvalidTimeRange, "start_time harus lebih awal dari end_time")
		}

		before := toSchoolActivityResponse(locked)

		res := tx.Model(&models.SchoolActivity{}).
			Where("id = ? AND updated_at = ?", id, locked.UpdatedAt).
			Updates(map[string]interface{}{
				"name":       newName,
				"start_time": newStart,
				"end_time":   newEnd,
				"updated_at": now,
			})
		if res.Error != nil {
			return utils.ErrInternal
		}
		if res.RowsAffected == 0 {
			return utils.ErrStaleData
		}

		var updatedSchedulesCount int64
		if normalizeTimeDB(newStart) != normalizeTimeDB(locked.StartTime) || normalizeTimeDB(newEnd) != normalizeTimeDB(locked.EndTime) {
			schedRes := tx.Model(&models.Schedule{}).
				Where("school_activity_id = ?", id).
				Updates(map[string]interface{}{
					"start_time": newStart,
					"end_time":   newEnd,
					"updated_at": now,
				})
			if schedRes.Error != nil {
				if mapped := mapScheduleWriteError(schedRes.Error); mapped != nil {
					return mapped
				}
				return utils.ErrInternal
			}
			updatedSchedulesCount = schedRes.RowsAffected
		}

		after := before
		after.Name = newName
		after.StartTime = normalizeTimeDB(newStart)
		after.EndTime = normalizeTimeDB(newEnd)
		after.UpdatedAt = now
		snap, _ := marshalAuditSnapshot(map[string]interface{}{
			"before":                  before,
			"after":                   after,
			"updated_schedules_count": updatedSchedulesCount,
		})
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeSchoolActivity,
			TargetID:   id,
			Action:     ActionSchoolActivityUpdated,
			Snapshot:   snap,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}
	return s.GetSchoolActivity(ctx, id)
}

// StartNationalHolidaySyncWorker menjalankan worker berkala F4.7 untuk sinkronisasi kalender libur nasional.
func (s *ScheduleService) StartNationalHolidaySyncWorker(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 24 * time.Hour
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = s.SyncNationalHolidays(ctx, 0, dto.SyncNationalHolidaysRequest{})
			}
		}
	}()
}

func (s *ScheduleService) resolveActivityClassIDs(ctx context.Context, requested []int64, allActive bool) ([]int64, error) {
	ids := make([]int64, 0)
	if allActive {
		query := s.db.WithContext(ctx).Model(&models.Class{}).Where("is_active = true")
		if year, err := s.years.FindActive(); err == nil && year != nil {
			query = query.Where("academic_year_id = ?", year.ID)
		}
		var classes []models.Class
		if err := query.Order("grade_level ASC, name ASC, id ASC").Find(&classes).Error; err != nil {
			return nil, utils.ErrInternal
		}
		for i := range classes {
			ids = append(ids, classes[i].ID)
		}
	}
	for _, id := range requested {
		ids = append(ids, id)
	}
	seen := make(map[int64]struct{}, len(ids))
	unique := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		classObj, err := s.classes.FindByID(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return nil, utils.ErrClassNotFound
			}
			return nil, utils.ErrInternal
		}
		if !classObj.IsActive {
			return nil, validationError("class_ids", utils.FieldClassInactive, "Semua kelas yang dipilih harus aktif")
		}
		unique = append(unique, id)
	}
	return unique, nil
}

func toSchoolActivityResponse(item *models.SchoolActivity) dto.SchoolActivityResponse {
	classes := make([]dto.ScheduleClassSummary, 0, len(item.Classes))
	classIDs := make([]int64, 0, len(item.Classes))
	for i := range item.Classes {
		classes = append(classes, dto.ScheduleClassSummary{
			ID:         item.Classes[i].ID,
			Name:       item.Classes[i].Name,
			GradeLevel: item.Classes[i].GradeLevel,
			IsActive:   item.Classes[i].IsActive,
		})
		classIDs = append(classIDs, item.Classes[i].ID)
	}
	return dto.SchoolActivityResponse{
		ID:        item.ID,
		Date:      item.Date.Format(dateFormatYYYYMMDD),
		Name:      item.Name,
		StartTime: normalizeTimeDB(item.StartTime),
		EndTime:   normalizeTimeDB(item.EndTime),
		CreatedBy: item.CreatedBy,
		UpdatedAt: item.UpdatedAt,
		ClassIDs:  classIDs,
		Classes:   classes,
	}
}
