package services

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/repositories"
	"e-absensi-backend/utils"
)

// PreviewTemplateImport memvalidasi file Excel pola mingguan dan menyimpan
// baris valid sementara untuk dikonfirmasi (F4.2).
func (s *ScheduleService) PreviewTemplateImport(ctx context.Context, actorID int64, fileBytes []byte) (*dto.ScheduleTemplateImportPreviewResponse, error) {
	rows, err := utils.ReadXLSX(fileBytes)
	if err != nil || len(rows) == 0 {
		return nil, utils.ErrImportFileInvalid.WithField("file", utils.CodeImportFileInvalid, "File Excel tidak valid atau kosong")
	}
	if !isValidScheduleHeader(rows[0]) {
		return nil, utils.ErrImportFileInvalid.WithField("file", utils.CodeImportFileInvalid,
			"Header wajib: Hari, Jam Mulai, Jam Selesai, Nama Kelas, Kode Mapel, Email Guru")
	}

	year, err := s.years.FindActive()
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrAcademicYearNotFound.WithMessage("Tahun ajaran aktif belum diatur")
		}
		return nil, utils.ErrInternal
	}
	if !year.IsActive || year.EndDate == nil {
		return nil, utils.ErrAcademicYearInactiveOrNoEndDate
	}
	semester := semesterNumber(year)
	now := s.now()

	valid := make([]models.ScheduleTemplate, 0)
	validPreview := make([]dto.ScheduleTemplateImportRowPreview, 0)
	skippedPreview := make([]dto.ScheduleTemplateImportRowPreview, 0)
	errorPreview := make([]dto.ScheduleTemplateImportRowPreview, 0)

	for idx, rawRow := range rows[1:] {
		cells := padCells(rawRow, 6)
		if isBlankRow(cells) {
			continue
		}
		rowNumber := idx + 2
		preview := dto.ScheduleTemplateImportRowPreview{
			RowNumber:    rowNumber,
			Day:          strings.TrimSpace(cells[0]),
			StartTime:    strings.TrimSpace(cells[1]),
			EndTime:      strings.TrimSpace(cells[2]),
			ClassName:    strings.TrimSpace(cells[3]),
			SubjectCode:  strings.TrimSpace(cells[4]),
			TeacherEmail: strings.TrimSpace(cells[5]),
			Semester:     semester,
		}

		day, ok := parseWeeklyDay(cells[0])
		if !ok {
			preview.Errors = append(preview.Errors, "Hari tidak dikenali (gunakan Senin-Sabtu)")
		} else {
			preview.DayOfWeek = day
		}
		start, ok := parseImportTime(cells[1])
		if !ok {
			preview.Errors = append(preview.Errors, "Jam mulai tidak valid")
		} else {
			preview.StartTime = start
		}
		end, ok := parseImportTime(cells[2])
		if !ok {
			preview.Errors = append(preview.Errors, "Jam selesai tidak valid")
		} else {
			preview.EndTime = end
		}
		if start != "" && end != "" && start >= end {
			preview.Errors = append(preview.Errors, "Jam selesai harus setelah jam mulai")
		}
		if preview.ClassName == "" {
			preview.Errors = append(preview.Errors, "Nama kelas wajib diisi")
		}
		if preview.SubjectCode == "" {
			preview.Errors = append(preview.Errors, "Kode mapel wajib diisi")
		}
		if preview.TeacherEmail == "" {
			preview.Errors = append(preview.Errors, "Email guru wajib diisi")
		}
		if len(preview.Errors) > 0 {
			errorPreview = append(errorPreview, preview)
			continue
		}

		classObj, err := s.classes.FindActiveByName(preview.ClassName)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				preview.Errors = append(preview.Errors, "Kelas tidak ditemukan atau tidak aktif")
			} else {
				return nil, utils.ErrInternal
			}
		} else if classObj.AcademicYearID != year.ID {
			preview.Errors = append(preview.Errors, "Kelas bukan milik tahun ajaran aktif")
		} else {
			preview.ClassID = classObj.ID
		}

		subjectObj, err := s.subjects.FindByCode(preview.SubjectCode)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				preview.Errors = append(preview.Errors, "Kode mapel tidak ditemukan")
			} else {
				return nil, utils.ErrInternal
			}
		} else if !subjectObj.IsActive {
			preview.Errors = append(preview.Errors, "Mata pelajaran tidak aktif")
		} else {
			preview.SubjectID = subjectObj.ID
		}

		teacherObj, err := s.teachers.FindByUserEmail(preview.TeacherEmail)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				preview.Errors = append(preview.Errors, "Email guru tidak ditemukan")
			} else {
				return nil, utils.ErrInternal
			}
		} else if teacherObj.User.ID == 0 || !teacherObj.User.IsActive {
			preview.Errors = append(preview.Errors, "Akun guru tidak aktif")
		} else {
			roles, err := s.users.GetRoles(teacherObj.UserID)
			if err != nil {
				return nil, utils.ErrInternal
			}
			if !hasRole(roles, models.RoleGuruMapel) {
				preview.Errors = append(preview.Errors, "Akun guru tidak memiliki role guru_mapel")
			} else {
				preview.TeacherID = teacherObj.ID
			}
		}
		if len(preview.Errors) > 0 {
			errorPreview = append(errorPreview, preview)
			continue
		}

		existing, err := s.templates.FindBySlot(preview.ClassID, day, start)
		if err == nil && existing.ID > 0 {
			preview.Reason = "Pola dengan kelas, hari, dan jam mulai yang sama sudah ada"
			skippedPreview = append(skippedPreview, preview)
			continue
		}
		if err != nil && !errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrInternal
		}

		conflict, err := s.templates.HasConflict(year.ID, semester, preview.ClassID, preview.TeacherID, day, start, end, 0)
		if err != nil {
			return nil, utils.ErrInternal
		}
		if conflict {
			preview.Errors = append(preview.Errors, "Bentrok dengan pola jadwal lain (kelas/guru) di database")
			errorPreview = append(errorPreview, preview)
			continue
		}

		if duplicateIndex(valid, preview.ClassID, day, start) >= 0 {
			preview.Reason = "Duplikat baris dalam file"
			skippedPreview = append(skippedPreview, preview)
			continue
		}
		if templateListConflict(valid, preview.ClassID, preview.TeacherID, day, start, end) {
			preview.Errors = append(preview.Errors, "Bentrok kelas/guru dengan baris lain dalam file")
			errorPreview = append(errorPreview, preview)
			continue
		}

		valid = append(valid, models.ScheduleTemplate{
			AcademicYearID: year.ID,
			Semester:       semester,
			DayOfWeek:      day,
			StartTime:      start,
			EndTime:        end,
			ClassID:        preview.ClassID,
			SubjectID:      preview.SubjectID,
			TeacherID:      preview.TeacherID,
			IsActive:       true,
			UpdatedAt:      now,
		})
		validPreview = append(validPreview, preview)
	}

	token := uuid.NewString()
	expiresAt := now.Add(importPreviewHoldTTL)
	s.imports.put(token, cachedTemplateImportBatch{
		ActorID:        actorID,
		ExpiresAt:      expiresAt,
		AcademicYearID: year.ID,
		Semester:       semester,
		ValidRows:      valid,
		SkippedCount:   len(skippedPreview),
	}, now)

	return &dto.ScheduleTemplateImportPreviewResponse{
		ImportToken:      token,
		ExpiresAt:        expiresAt,
		AcademicYearID:   year.ID,
		AcademicYearName: year.Name,
		Semester:         semester,
		TotalRows:        len(validPreview) + len(skippedPreview) + len(errorPreview),
		ValidCount:       len(validPreview),
		SkippedCount:     len(skippedPreview),
		ErrorCount:       len(errorPreview),
		ValidRows:        validPreview,
		SkippedRows:      skippedPreview,
		ErrorRows:        errorPreview,
	}, nil
}

// ConfirmTemplateImport menyimpan pola valid dan menjalankan eager expansion.
func (s *ScheduleService) ConfirmTemplateImport(ctx context.Context, actorID int64, req dto.ScheduleTemplateImportConfirmRequest) (*dto.ScheduleTemplateImportConfirmResponse, error) {
	now := s.now()
	token := strings.TrimSpace(req.ImportToken)
	if token == "" {
		return nil, validationError("import_token", utils.FieldRequired, "import_token wajib diisi")
	}
	batch, ok := s.imports.take(token, actorID, now)
	if !ok {
		return nil, utils.ErrImportNotValidated
	}
	if len(batch.ValidRows) == 0 {
		return nil, validationError("import_token", utils.FieldRequired, "Tidak ada baris jadwal yang valid untuk disimpan")
	}

	year, err := s.years.FindByID(batch.AcademicYearID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrAcademicYearNotFound
		}
		return nil, utils.ErrInternal
	}
	from, to, err := effectiveFromDate(req.EffectiveFromDate, year, now)
	if err != nil {
		return nil, err
	}

	var imported, skipped, generated int64
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txTemplates := s.templates.WithTx(tx)
		for i := range batch.ValidRows {
			item := batch.ValidRows[i]
			item.UpdatedAt = now
			existing, err := txTemplates.FindBySlot(item.ClassID, item.DayOfWeek, item.StartTime)
			if err == nil && existing.ID > 0 {
				skipped++
				continue
			}
			if err != nil && !errors.Is(err, repositories.ErrNotFound) {
				return err
			}
			conflict, err := txTemplates.HasConflict(
				item.AcademicYearID,
				item.Semester,
				item.ClassID,
				item.TeacherID,
				item.DayOfWeek,
				normalizeTimeDB(item.StartTime),
				normalizeTimeDB(item.EndTime),
				0,
			)
			if err != nil {
				return err
			}
			if conflict {
				skipped++
				continue
			}
			if err := txTemplates.Create(&item); err != nil {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) && pgErr.Code == "23505" {
					skipped++
					continue
				}
				return err
			}
			imported++
			count, err := s.expandTemplateSchedulesTx(ctx, tx, &item, from, to, actorID)
			if err != nil {
				return err
			}
			generated += count
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"academic_year_id":    year.ID,
			"semester":            batch.Semester,
			"imported_templates":  imported,
			"skipped_templates":   skipped,
			"generated_schedules": generated,
			"effective_from_date": from.Format(dateFormatYYYYMMDD),
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeScheduleTemplate,
			Action:     ActionScheduleTemplateImported,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	return &dto.ScheduleTemplateImportConfirmResponse{
		ImportedTemplates:  imported,
		SkippedTemplates:   skipped,
		GeneratedSchedules: generated,
		EffectiveFromDate:  from.Format(dateFormatYYYYMMDD),
	}, nil
}

// ListTemplates mengambil daftar pola jadwal mingguan.
func (s *ScheduleService) ListTemplates(ctx context.Context, filter dto.ScheduleTemplateListFilter) (*dto.ScheduleTemplateListResponse, error) {
	page, limit, err := normalizePageLimit(filter.Page, filter.Limit)
	if err != nil {
		return nil, err
	}
	params := repositories.ScheduleTemplateListParams{
		Page:           page,
		Limit:          limit,
		AcademicYearID: filter.AcademicYearID,
		Semester:       filter.Semester,
		ClassID:        filter.ClassID,
		TeacherID:      filter.TeacherID,
		DayOfWeek:      filter.DayOfWeek,
		IsActive:       filter.IsActive,
		Q:              filter.Q,
	}
	if filter.Semester != nil {
		if err := validateSemester(*filter.Semester); err != nil {
			return nil, err
		}
	}
	if filter.DayOfWeek != nil && (*filter.DayOfWeek < 1 || *filter.DayOfWeek > 6) {
		return nil, validationError("day_of_week", utils.FieldInvalidStatus, "day_of_week harus 1-6")
	}
	items, total, err := s.templates.List(params)
	if err != nil {
		return nil, utils.ErrInternal
	}
	respItems := make([]dto.ScheduleTemplateResponse, 0, len(items))
	for i := range items {
		respItems = append(respItems, toScheduleTemplateResponse(&items[i]))
	}
	return &dto.ScheduleTemplateListResponse{
		Items: respItems,
		Meta:  buildPaginationMeta(page, limit, total),
	}, nil
}

// GetTemplate mengambil detail satu pola mingguan.
func (s *ScheduleService) GetTemplate(ctx context.Context, id int64) (*dto.ScheduleTemplateResponse, error) {
	item, err := s.templates.FindByID(id)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrScheduleTemplateNotFound
		}
		return nil, utils.ErrInternal
	}
	resp := toScheduleTemplateResponse(item)
	return &resp, nil
}

// CreateTemplate membuat pola mingguan baru dan langsung meng-generate jadwal.
func (s *ScheduleService) CreateTemplate(ctx context.Context, actorID int64, req dto.CreateScheduleTemplateRequest) (*dto.ScheduleTemplateResponse, error) {
	if req.DayOfWeek < 1 || req.DayOfWeek > 6 {
		return nil, validationError("day_of_week", utils.FieldInvalidStatus, "day_of_week harus 1-6")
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

	now := s.now()
	var createdID int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txYears := s.years.WithTx(tx)
		txTemplates := s.templates.WithTx(tx)

		var year *models.AcademicYear
		var err error
		if req.AcademicYearID != nil {
			year, err = txYears.FindByID(*req.AcademicYearID)
		} else {
			year, err = txYears.FindActive()
		}
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrAcademicYearNotFound
			}
			return utils.ErrInternal
		}
		semester := semesterNumber(year)
		if req.Semester != nil {
			if err := validateSemester(*req.Semester); err != nil {
				return err
			}
			semester = *req.Semester
		}
		if err := validateTemplateReferencesTx(tx, req.ClassID, req.SubjectID, req.TeacherID); err != nil {
			return err
		}
		existing, err := txTemplates.FindBySlot(req.ClassID, req.DayOfWeek, start)
		if err == nil && existing.ID > 0 {
			return utils.ErrScheduleTemplateConflict.WithField("start_time", utils.CodeScheduleTemplateConflict, "Pola pada slot kelas/hari/jam ini sudah ada")
		}
		if err != nil && !errors.Is(err, repositories.ErrNotFound) {
			return utils.ErrInternal
		}
		conflict, err := txTemplates.HasConflict(year.ID, semester, req.ClassID, req.TeacherID, req.DayOfWeek, start, end, 0)
		if err != nil {
			return utils.ErrInternal
		}
		if conflict {
			return utils.ErrScheduleTemplateConflict
		}

		active := true
		if req.IsActive != nil {
			active = *req.IsActive
		}
		item := models.ScheduleTemplate{
			AcademicYearID: year.ID,
			Semester:       semester,
			DayOfWeek:      req.DayOfWeek,
			StartTime:      start,
			EndTime:        end,
			ClassID:        req.ClassID,
			SubjectID:      req.SubjectID,
			TeacherID:      req.TeacherID,
			IsActive:       active,
			UpdatedAt:      now,
		}
		if err := txTemplates.Create(&item); err != nil {
			return mapTemplateWriteError(err)
		}
		createdID = item.ID

		from, to, err := effectiveFromDate(req.EffectiveFromDate, year, now)
		if err != nil {
			return err
		}
		generated, err := s.expandTemplateSchedulesTx(ctx, tx, &item, from, to, actorID)
		if err != nil {
			return err
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"template":            item,
			"effective_from_date": from.Format(dateFormatYYYYMMDD),
			"generated_schedules": generated,
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeScheduleTemplate,
			TargetID:   item.ID,
			Action:     ActionScheduleTemplateCreated,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}
	return s.GetTemplate(ctx, createdID)
}

// UpdateTemplate memperbarui pola mingguan dan meregenerasi jadwal masa depan
// yang belum memiliki transaksi.
func (s *ScheduleService) UpdateTemplate(ctx context.Context, actorID, id int64, req dto.UpdateScheduleTemplateRequest) (*dto.ScheduleTemplateResponse, error) {
	if req.UpdatedAt == nil {
		return nil, validationError("updated_at", utils.FieldRequired, "updated_at wajib diisi")
	}
	now := s.now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txTemplates := s.templates.WithTx(tx)
		txYears := s.years.WithTx(tx)

		locked, err := txTemplates.FindByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrScheduleTemplateNotFound
			}
			return utils.ErrInternal
		}
		if !sameTimestamp(*req.UpdatedAt, locked.UpdatedAt) {
			return utils.ErrStaleData
		}

		effective := *locked
		updates := make(map[string]interface{})

		if req.AcademicYearID != nil {
			year, err := txYears.FindByID(*req.AcademicYearID)
			if err != nil {
				if errors.Is(err, repositories.ErrNotFound) {
					return utils.ErrAcademicYearNotFound
				}
				return utils.ErrInternal
			}
			effective.AcademicYearID = year.ID
			updates["academic_year_id"] = year.ID
		}
		if req.Semester != nil {
			if err := validateSemester(*req.Semester); err != nil {
				return err
			}
			effective.Semester = *req.Semester
			updates["semester"] = *req.Semester
		}
		if req.DayOfWeek != nil {
			if *req.DayOfWeek < 1 || *req.DayOfWeek > 6 {
				return validationError("day_of_week", utils.FieldInvalidStatus, "day_of_week harus 1-6")
			}
			effective.DayOfWeek = *req.DayOfWeek
			updates["day_of_week"] = *req.DayOfWeek
		}
		if req.StartTime != nil {
			start, ok := normalizeTimeHHMM(*req.StartTime)
			if !ok {
				return validationError("start_time", utils.FieldInvalidTime, "start_time harus berformat HH:MM")
			}
			effective.StartTime = start
			updates["start_time"] = start
		}
		if req.EndTime != nil {
			end, ok := normalizeTimeHHMM(*req.EndTime)
			if !ok {
				return validationError("end_time", utils.FieldInvalidTime, "end_time harus berformat HH:MM")
			}
			effective.EndTime = end
			updates["end_time"] = end
		}
		if normalizeTimeDB(effective.StartTime) >= normalizeTimeDB(effective.EndTime) {
			return validationError("end_time", utils.FieldInvalidTimeRange, "start_time harus lebih awal dari end_time")
		}
		if req.ClassID != nil {
			effective.ClassID = *req.ClassID
			updates["class_id"] = *req.ClassID
		}
		if req.SubjectID != nil {
			effective.SubjectID = *req.SubjectID
			updates["subject_id"] = *req.SubjectID
		}
		if req.TeacherID != nil {
			effective.TeacherID = *req.TeacherID
			updates["teacher_id"] = *req.TeacherID
		}
		if req.IsActive != nil {
			effective.IsActive = *req.IsActive
			updates["is_active"] = *req.IsActive
		}

		noEffectiveDate := req.EffectiveFromDate == nil || strings.TrimSpace(*req.EffectiveFromDate) == ""
		if len(updates) == 0 && noEffectiveDate {
			return nil
		}

		if err := validateTemplateReferencesTx(tx, effective.ClassID, effective.SubjectID, effective.TeacherID); err != nil {
			return err
		}
		existing, err := txTemplates.FindBySlot(effective.ClassID, effective.DayOfWeek, normalizeTimeDB(effective.StartTime))
		if err == nil && existing.ID > 0 && existing.ID != id {
			return utils.ErrScheduleTemplateConflict.WithField("start_time", utils.CodeScheduleTemplateConflict, "Pola pada slot kelas/hari/jam ini sudah ada")
		}
		if err != nil && !errors.Is(err, repositories.ErrNotFound) {
			return utils.ErrInternal
		}
		conflict, err := txTemplates.HasConflict(effective.AcademicYearID, effective.Semester, effective.ClassID, effective.TeacherID, effective.DayOfWeek, normalizeTimeDB(effective.StartTime), normalizeTimeDB(effective.EndTime), id)
		if err != nil {
			return utils.ErrInternal
		}
		if conflict {
			return utils.ErrScheduleTemplateConflict
		}

		year, err := txYears.FindByID(effective.AcademicYearID)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrAcademicYearNotFound
			}
			return utils.ErrInternal
		}
		from, to, err := effectiveFromDate(req.EffectiveFromDate, year, now)
		if err != nil {
			return err
		}

		if len(updates) > 0 {
			updates["updated_at"] = now
			rows, err := txTemplates.Update(id, locked.UpdatedAt, updates)
			if err != nil {
				return mapTemplateWriteError(err)
			}
			if rows == 0 {
				return utils.ErrStaleData
			}
		}

		removed, err := s.schedules.WithTx(tx).DeleteUnusedByTemplate(id, from)
		if err != nil {
			return err
		}
		generated := int64(0)
		if effective.IsActive {
			generated, err = s.expandTemplateSchedulesTx(ctx, tx, &effective, from, to, actorID)
			if err != nil {
				return err
			}
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"before":              locked,
			"after":               effective,
			"effective_from_date": from.Format(dateFormatYYYYMMDD),
			"removed_schedules":   removed,
			"generated_schedules": generated,
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeScheduleTemplate,
			TargetID:   id,
			Action:     ActionScheduleTemplateUpdated,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}
	return s.GetTemplate(ctx, id)
}

// DeleteTemplate menghapus pola dan membersihkan jadwal masa depan yang belum
// dipakai transaksi.
func (s *ScheduleService) DeleteTemplate(ctx context.Context, actorID, id int64) error {
	now := s.now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txTemplates := s.templates.WithTx(tx)
		locked, err := txTemplates.FindByIDForUpdate(id)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrScheduleTemplateNotFound
			}
			return utils.ErrInternal
		}
		year, err := s.years.WithTx(tx).FindByID(locked.AcademicYearID)
		if err != nil && !errors.Is(err, repositories.ErrNotFound) {
			return utils.ErrInternal
		}
		from := truncateDate(now)
		if year != nil {
			if calculated, _, err := effectiveFromDate(nil, year, now); err == nil {
				from = calculated
			}
		}
		removed, err := s.schedules.WithTx(tx).DeleteUnusedByTemplate(id, from)
		if err != nil {
			return err
		}
		if _, err := txTemplates.Delete(id); err != nil {
			return err
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"template":          locked,
			"removed_schedules": removed,
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeScheduleTemplate,
			TargetID:   id,
			Action:     ActionScheduleTemplateDeleted,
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

// BulkDeleteSchedulesByDate menghapus jadwal pelajaran yang belum memiliki
// transaksi absensi/jurnal pada satu tanggal.
func (s *ScheduleService) BulkDeleteSchedulesByDate(ctx context.Context, actorID int64, dateRaw string, classID *int64, scheduleType string) (*dto.BulkDeleteSchedulesByDateResponse, error) {
	date, err := parseDateField("date", dateRaw)
	if err != nil {
		return nil, err
	}
	scheduleType = strings.ToLower(strings.TrimSpace(scheduleType))
	if scheduleType == "" {
		scheduleType = models.ScheduleTypeLesson
	}
	if scheduleType != models.ScheduleTypeLesson {
		return nil, validationError("type", utils.FieldInvalidScheduleType, "bulk delete hanya untuk jadwal pelajaran; kegiatan dikelola lewat endpoint kegiatan sekolah")
	}

	var deleted, skipped int64
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		deleted, skipped, err = s.schedules.WithTx(tx).DeleteUnusedByDate(date, classID, scheduleType)
		if err != nil {
			return err
		}
		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"date":          date.Format(dateFormatYYYYMMDD),
			"class_id":      classID,
			"type":          scheduleType,
			"deleted_count": deleted,
			"skipped_count": skipped,
		})
		if err != nil {
			return err
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:    actorID,
			TargetType: TargetTypeSchedule,
			Action:     ActionScheduleBulkDeleted,
			Snapshot:   snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}
	return &dto.BulkDeleteSchedulesByDateResponse{
		Date:         date.Format(dateFormatYYYYMMDD),
		DeletedCount: deleted,
		SkippedCount: skipped,
	}, nil
}

func toScheduleTemplateResponse(item *models.ScheduleTemplate) dto.ScheduleTemplateResponse {
	var classSummary *dto.ScheduleClassSummary
	if item.Class != nil && item.Class.ID > 0 {
		classSummary = &dto.ScheduleClassSummary{
			ID:         item.Class.ID,
			Name:       item.Class.Name,
			GradeLevel: item.Class.GradeLevel,
			IsActive:   item.Class.IsActive,
		}
	}
	var subjectSummary *dto.ScheduleSubjectSummary
	if item.Subject != nil && item.Subject.ID > 0 {
		subjectSummary = &dto.ScheduleSubjectSummary{
			ID:       item.Subject.ID,
			Code:     item.Subject.Code,
			Name:     item.Subject.Name,
			IsActive: item.Subject.IsActive,
		}
	}
	var teacherSummary *dto.ScheduleTeacherSummary
	if item.Teacher != nil && item.Teacher.ID > 0 {
		teacherSummary = &dto.ScheduleTeacherSummary{
			ID:     item.Teacher.ID,
			UserID: item.Teacher.UserID,
			NIP:    item.Teacher.NIP,
		}
		if item.Teacher.User.ID > 0 {
			teacherSummary.Name = item.Teacher.User.Name
			teacherSummary.Email = item.Teacher.User.Email
			teacherSummary.IsActive = item.Teacher.User.IsActive
		}
	}
	return dto.ScheduleTemplateResponse{
		ID:             item.ID,
		AcademicYearID: item.AcademicYearID,
		Semester:       item.Semester,
		DayOfWeek:      item.DayOfWeek,
		DayName:        dayName(item.DayOfWeek),
		StartTime:      normalizeTimeDB(item.StartTime),
		EndTime:        normalizeTimeDB(item.EndTime),
		ClassID:        item.ClassID,
		Class:          classSummary,
		SubjectID:      item.SubjectID,
		Subject:        subjectSummary,
		TeacherID:      item.TeacherID,
		Teacher:        teacherSummary,
		IsActive:       item.IsActive,
		UpdatedAt:      item.UpdatedAt,
	}
}

func duplicateIndex(items []models.ScheduleTemplate, classID int64, day int16, startTime string) int {
	for i := range items {
		if items[i].ClassID == classID && items[i].DayOfWeek == day && normalizeTimeDB(items[i].StartTime) == startTime {
			return i
		}
	}
	return -1
}

func templateListConflict(items []models.ScheduleTemplate, classID, teacherID int64, day int16, startTime, endTime string) bool {
	for i := range items {
		if items[i].DayOfWeek != day {
			continue
		}
		if items[i].ClassID != classID && items[i].TeacherID != teacherID {
			continue
		}
		if normalizeTimeDB(items[i].StartTime) < endTime && normalizeTimeDB(items[i].EndTime) > startTime {
			return true
		}
	}
	return false
}

func mapTemplateWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return utils.ErrScheduleTemplateConflict
		case "23514":
			return utils.ErrScheduleTemplateConflict
		}
	}
	return err
}
