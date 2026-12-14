package services

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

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
	for i := range items {
		respItems = append(respItems, toSchoolActivityResponse(&items[i]))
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
	return &dto.CreateSchoolActivityResponse{
		Activity:           toSchoolActivityResponse(item),
		ConvertedSchedules: converted,
	}, nil
}

// DeleteSchoolActivity membatalkan kegiatan dan mengembalikan jadwal terkait
// menjadi pelajaran bila belum ada absensi kegiatan.
func (s *ScheduleService) DeleteSchoolActivity(ctx context.Context, actorID, id int64) (*dto.DeleteSchoolActivityResponse, error) {
	var reverted int64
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

		reverted, err = s.schedules.WithTx(tx).RevertActivitySchedules(id)
		if err != nil {
			return err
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
	return &dto.DeleteSchoolActivityResponse{ID: id, RevertedSchedules: reverted}, nil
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
