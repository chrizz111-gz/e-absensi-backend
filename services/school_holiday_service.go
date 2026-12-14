package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/repositories"
	"e-absensi-backend/utils"
)

// ListHolidays mengambil daftar hari libur.
func (s *ScheduleService) ListHolidays(ctx context.Context, filter dto.SchoolHolidayListFilter) (*dto.SchoolHolidayListResponse, error) {
	page, limit, err := normalizePageLimit(filter.Page, filter.Limit)
	if err != nil {
		return nil, err
	}
	source := strings.ToLower(strings.TrimSpace(filter.Source))
	if source != "" && source != models.SchoolHolidaySourceNational && source != models.SchoolHolidaySourceSchool {
		return nil, validationError("source", utils.FieldInvalidStatus, "source harus nasional atau sekolah")
	}
	var dateFrom, dateTo *time.Time
	if strings.TrimSpace(filter.DateFrom) != "" {
		parsed, err := parseDateField("date_from", filter.DateFrom)
		if err != nil {
			return nil, err
		}
		dateFrom = &parsed
	}
	if strings.TrimSpace(filter.DateTo) != "" {
		parsed, err := parseDateField("date_to", filter.DateTo)
		if err != nil {
			return nil, err
		}
		dateTo = &parsed
	}
	if dateFrom != nil && dateTo != nil && dateTo.Before(*dateFrom) {
		return nil, validationError("date_to", utils.FieldInvalidDateRange, "date_to tidak boleh sebelum date_from")
	}

	items, total, err := s.holidays.List(repositories.SchoolHolidayListParams{
		Page:     page,
		Limit:    limit,
		Year:     filter.Year,
		Month:    filter.Month,
		Source:   source,
		IsActive: filter.IsActive,
		Q:        filter.Q,
		DateFrom: dateFrom,
		DateTo:   dateTo,
	})
	if err != nil {
		return nil, utils.ErrInternal
	}
	respItems := make([]dto.SchoolHolidayResponse, 0, len(items))
	for i := range items {
		respItems = append(respItems, toSchoolHolidayResponse(&items[i]))
	}
	return &dto.SchoolHolidayListResponse{
		Items: respItems,
		Meta:  buildPaginationMeta(page, limit, total),
	}, nil
}

// CreateHoliday menambah hari libur dan menghapus jadwal pelajaran tanpa
// transaksi pada tanggal tersebut jika hari libur aktif.
func (s *ScheduleService) CreateHoliday(ctx context.Context, actorID int64, req dto.CreateSchoolHolidayRequest) (*dto.SchoolHolidayResponse, error) {
	date, err := parseDateField("date", req.Date)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, validationError("name", utils.FieldRequired, "name wajib diisi")
	}
	source := strings.ToLower(strings.TrimSpace(req.Source))
	if source != models.SchoolHolidaySourceNational && source != models.SchoolHolidaySourceSchool {
		return nil, validationError("source", utils.FieldInvalidStatus, "source harus nasional atau sekolah")
	}
	active := true
	if req.IsActive != nil {
		active = *req.IsActive
	}
	now := s.now()
	createdBy := actorID

	var createdID int64
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txHolidays := s.holidays.WithTx(tx)
		if existing, err := txHolidays.FindByDate(date); err == nil && existing.ID > 0 {
			return utils.ErrSchoolHolidayConflict
		} else if err != nil && !errors.Is(err, repositories.ErrNotFound) {
			return utils.ErrInternal
		}
		item := models.SchoolHoliday{
			Date:      date,
			Name:      name,
			Source:    source,
			IsActive:  active,
			CreatedBy: &createdBy,
			UpdatedAt: now,
		}
		if err := txHolidays.Create(&item); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return utils.ErrSchoolHolidayConflict
			}
			return err
		}
		createdID = item.ID
		removed := int64(0)
		if item.IsActive {
			removed, err = s.schedules.WithTx(tx).DeleteUnusedLessonsByDate(date)
			if err != nil {
				return err
			}
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"holiday":           item,
			"removed_schedules": removed,
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeSchoolHoliday,
			TargetID:   item.ID,
			Action:     ActionSchoolHolidayCreated,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}
	item, err := s.holidays.FindByID(createdID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	resp := toSchoolHolidayResponse(item)
	return &resp, nil
}

// UpdateHoliday memperbarui hari libur dan menyinkronkan jadwal pada tanggal
// lama/baru sesuai perubahan status aktif.
func (s *ScheduleService) UpdateHoliday(ctx context.Context, actorID, id int64, req dto.UpdateSchoolHolidayRequest) (*dto.SchoolHolidayResponse, error) {
	if req.UpdatedAt == nil {
		return nil, validationError("updated_at", utils.FieldRequired, "updated_at wajib diisi")
	}
	now := s.now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txHolidays := s.holidays.WithTx(tx)
		locked, err := txHolidays.FindByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrSchoolHolidayNotFound
			}
			return utils.ErrInternal
		}
		if !sameTimestamp(*req.UpdatedAt, locked.UpdatedAt) {
			return utils.ErrStaleData
		}
		oldDate := truncateDate(locked.Date)
		oldActive := locked.IsActive

		effective := *locked
		updates := make(map[string]interface{})
		if req.Date != nil {
			parsed, err := parseDateField("date", *req.Date)
			if err != nil {
				return err
			}
			effective.Date = parsed
			updates["date"] = parsed
		}
		if req.Name != nil {
			name := strings.TrimSpace(*req.Name)
			if name == "" {
				return validationError("name", utils.FieldRequired, "name wajib diisi")
			}
			effective.Name = name
			updates["name"] = name
		}
		if req.Source != nil {
			source := strings.ToLower(strings.TrimSpace(*req.Source))
			if source != models.SchoolHolidaySourceNational && source != models.SchoolHolidaySourceSchool {
				return validationError("source", utils.FieldInvalidStatus, "source harus nasional atau sekolah")
			}
			effective.Source = source
			updates["source"] = source
		}
		if req.IsActive != nil {
			effective.IsActive = *req.IsActive
			updates["is_active"] = *req.IsActive
		}
		newDate := truncateDate(effective.Date)
		dateChanged := !sameDate(oldDate, newDate)
		if dateChanged {
			if existing, err := txHolidays.FindByDate(effective.Date); err == nil && existing.ID != id {
				return utils.ErrSchoolHolidayConflict
			} else if err != nil && !errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrInternal
			}
		}
		if len(updates) > 0 {
			updates["updated_at"] = now
			rows, err := txHolidays.Update(id, locked.UpdatedAt, updates)
			if err != nil {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) && pgErr.Code == "23505" {
					return utils.ErrSchoolHolidayConflict
				}
				return err
			}
			if rows == 0 {
				return utils.ErrStaleData
			}
		}

		if oldActive && (!effective.IsActive || dateChanged) {
			if _, err := s.regenerateDateTx(ctx, tx, oldDate, actorID); err != nil {
				return err
			}
		}
		if effective.IsActive && (!oldActive || dateChanged) {
			if _, err := s.schedules.WithTx(tx).DeleteUnusedLessonsByDate(newDate); err != nil {
				return err
			}
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"before": locked,
			"after":  effective,
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeSchoolHoliday,
			TargetID:   id,
			Action:     ActionSchoolHolidayUpdated,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}
	item, err := s.holidays.FindByID(id)
	if err != nil {
		return nil, utils.ErrInternal
	}
	resp := toSchoolHolidayResponse(item)
	return &resp, nil
}

// DeleteHoliday menghapus hari libur; jika sebelumnya aktif, jadwal pelajaran
// pada tanggal tersebut diregenerasi dari pola aktif.
func (s *ScheduleService) DeleteHoliday(ctx context.Context, actorID, id int64) error {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txHolidays := s.holidays.WithTx(tx)
		locked, err := txHolidays.FindByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrSchoolHolidayNotFound
			}
			return utils.ErrInternal
		}
		if locked.Source == models.SchoolHolidaySourceNational {
			return validationError("id", utils.FieldInvalidStatus, "Hari libur nasional tidak dapat dihapus; nonaktifkan melalui toggle is_active = false")
		}
		if _, err := txHolidays.Delete(id); err != nil {
			return err
		}
		if locked.IsActive {
			if _, err := s.regenerateDateTx(ctx, tx, locked.Date, actorID); err != nil {
				return err
			}
		}
		snapshot, err := marshalAuditSnapshot(locked)
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeSchoolHoliday,
			TargetID:   id,
			Action:     ActionSchoolHolidayDeleted,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return appErr
		}
		return utils.ErrInternal
	}
	return nil
}

// SyncNationalHolidays mengimpor kalender libur nasional dari daftar manual
// atau dari URL yang dikonfigurasi (HOLIDAY_SYNC_URL).
func (s *ScheduleService) SyncNationalHolidays(ctx context.Context, actorID int64, req dto.SyncNationalHolidaysRequest) (*dto.SyncNationalHolidaysResponse, error) {
	year := s.now().Year()
	if req.Year != nil {
		year = *req.Year
	}
	if year < 2000 || year > 2100 {
		return nil, validationError("year", utils.FieldInvalidStatus, "year tidak valid")
	}

	items := req.Items
	if len(items) == 0 {
		fetched, err := fetchNationalHolidays(year)
		if err != nil {
			return nil, utils.ErrSchoolHolidaySyncFailed.WithMessage("Gagal mengambil kalender libur nasional: " + err.Error())
		}
		items = fetched
	}

	type normalizedItem struct {
		date time.Time
		name string
	}
	normalized := make([]normalizedItem, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		date, err := parseNationalHolidayDate(item.Date)
		if err != nil {
			continue
		}
		if date.Year() != year {
			continue
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		key := date.Format(dateFormatYYYYMMDD)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		normalized = append(normalized, normalizedItem{date: date, name: name})
	}

	now := s.now()
	createdBy := actorID
	created, updated := 0, 0
	var removed int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txHolidays := s.holidays.WithTx(tx)
		for _, item := range normalized {
			existing, err := txHolidays.FindByDate(item.date)
			if err != nil && !errors.Is(err, repositories.ErrNotFound) {
				return err
			}
			if existing != nil && existing.ID > 0 {
				if existing.Source == models.SchoolHolidaySourceSchool || !existing.IsActive {
					continue
				}
				if existing.IsActive && existing.Source == models.SchoolHolidaySourceNational && existing.Name == item.name {
					continue
				}
				updates := map[string]interface{}{
					"name":       item.name,
					"source":     models.SchoolHolidaySourceNational,
					"is_active":  true,
					"updated_at": now,
				}
				if _, err := txHolidays.Update(existing.ID, existing.UpdatedAt, updates); err != nil {
					return err
				}
				updated++
				if !existing.IsActive {
					count, err := s.schedules.WithTx(tx).DeleteUnusedLessonsByDate(item.date)
					if err != nil {
						return err
					}
					removed += count
				}
				continue
			}

			holiday := models.SchoolHoliday{
				Date:      item.date,
				Name:      item.name,
				Source:    models.SchoolHolidaySourceNational,
				IsActive:  true,
				CreatedBy: &createdBy,
				UpdatedAt: now,
			}
			if err := txHolidays.Create(&holiday); err != nil {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) && pgErr.Code == "23505" {
					continue
				}
				return err
			}
			created++
			count, err := s.schedules.WithTx(tx).DeleteUnusedLessonsByDate(item.date)
			if err != nil {
				return err
			}
			removed += count
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"year":              year,
			"fetched_count":     len(items),
			"created_count":     created,
			"updated_count":     updated,
			"schedules_removed": removed,
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeSchoolHoliday,
			Action:     ActionSchoolHolidaySynced,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	return &dto.SyncNationalHolidaysResponse{
		Year:             year,
		FetchedCount:     len(items),
		CreatedCount:     created,
		UpdatedCount:     updated,
		SchedulesRemoved: removed,
	}, nil
}

func toSchoolHolidayResponse(item *models.SchoolHoliday) dto.SchoolHolidayResponse {
	return dto.SchoolHolidayResponse{
		ID:        item.ID,
		Date:      item.Date.Format(dateFormatYYYYMMDD),
		Name:      item.Name,
		Source:    item.Source,
		IsActive:  item.IsActive,
		CreatedBy: item.CreatedBy,
		UpdatedAt: item.UpdatedAt,
	}
}

func parseNationalHolidayDate(raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= 10 {
		trimmed = trimmed[:10]
	}
	return time.ParseInLocation(dateFormatYYYYMMDD, trimmed, jakartaLocation())
}

type nationalHolidayAPIItem struct {
	Date      string `json:"date"`
	Name      string `json:"name"`
	IsHoliday *bool  `json:"is_holiday"`
}

func fetchNationalHolidays(year int) ([]dto.NationalHolidayItem, error) {
	baseURL := strings.TrimSpace(os.Getenv("HOLIDAY_SYNC_URL"))
	if baseURL == "" {
		baseURL = "https://libur.deno.dev/api?year=%d"
	}
	if strings.Contains(baseURL, "%d") {
		baseURL = fmt.Sprintf(baseURL, year)
	}

	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest(http.MethodGet, baseURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}

	var rawItems []nationalHolidayAPIItem
	if err := json.Unmarshal(body, &rawItems); err != nil {
		var wrapper struct {
			Data []nationalHolidayAPIItem `json:"data"`
		}
		if err := json.Unmarshal(body, &wrapper); err != nil {
			return nil, err
		}
		rawItems = wrapper.Data
	}
	items := make([]dto.NationalHolidayItem, 0, len(rawItems))
	for _, item := range rawItems {
		if item.IsHoliday != nil && !*item.IsHoliday {
			continue
		}
		if strings.TrimSpace(item.Date) == "" || strings.TrimSpace(item.Name) == "" {
			continue
		}
		items = append(items, dto.NationalHolidayItem{Date: item.Date, Name: item.Name})
	}
	return items, nil
}
