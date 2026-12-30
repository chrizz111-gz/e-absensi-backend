package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/repositories"
	"e-absensi-backend/utils"
)

const migrationAdvisoryLockID int64 = 101010

var academicYearPattern = regexp.MustCompile(`^(\d{4})/(\d{4})$`)

// AcademicYearMigrationService menangani Epic 10:
// F10.1 (Preview & Run), F10.2 (Auto-deaktivasi tanpa kelas 30 hari),
// F10.3 (Auto-arsip alumni 30 hari), dan F10.4 (Riwayat migrasi).
type AcademicYearMigrationService struct {
	db    *gorm.DB
	audit AuditLogger
	now   func() time.Time
}

func NewAcademicYearMigrationService(db *gorm.DB, audit AuditLogger) *AcademicYearMigrationService {
	if audit == nil {
		audit = NewNoopAuditLogger()
	}
	return &AcademicYearMigrationService{
		db:    db,
		audit: audit,
		now:   time.Now,
	}
}

// StartLifecycleWorker menjalankan background job F10.2 & F10.3 secara berkala.
func (s *AcademicYearMigrationService) StartLifecycleWorker(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		s.runLifecycleOnce(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runLifecycleOnce(ctx)
			}
		}
	}()
}

func (s *AcademicYearMigrationService) runLifecycleOnce(ctx context.Context) {
	if err := s.RunAutoDeactivateNoClass(ctx); err != nil {
		log.Printf("[migration-worker] F10.2 auto-deactivate error: %v", err)
	}
	if err := s.RunAutoArchiveGraduated(ctx); err != nil {
		log.Printf("[migration-worker] F10.3 auto-archive error: %v", err)
	}
}

// Preview menghitung dampak migrasi tahun ajaran/semester aktif (F10.1).
func (s *AcademicYearMigrationService) Preview(ctx context.Context) (*dto.MigrationPreviewResponse, error) {
	activeYear, err := s.findActiveYear()
	if err != nil {
		return nil, err
	}

	now := s.now().In(jakartaLocation())
	cooldownWarning, lastAt, daysSince := s.checkCooldown(now)

	resp := &dto.MigrationPreviewResponse{
		FromAcademicYear: dto.MigrationAcademicYearSummary{
			ID:       activeYear.ID,
			Name:     activeYear.Name,
			Semester: activeYear.Semester,
		},
		CooldownWarning:        cooldownWarning,
		LastMigrationAt:        lastAt,
		DaysSinceLastMigration: daysSince,
		ClassMappings:          []dto.MigrationClassMappingItem{},
	}

	if activeYear.Semester == 1 {
		resp.MigrationType = models.MigrationTypeNextSemester
		resp.ToSemester = 2
		return resp, nil
	}

	resp.MigrationType = models.MigrationTypeGradePromotion
	resp.ToSemester = 1

	if nextName, ok := nextAcademicYearName(activeYear.Name); ok {
		resp.TargetAcademicYearName = &nextName
	} else {
		resp.RequiresManualYearName = true
	}

	var activeClasses []models.Class
	if err := s.db.Where("academic_year_id = ? AND is_active = true", activeYear.ID).
		Order("grade_level ASC, name ASC, id ASC").
		Find(&activeClasses).Error; err != nil {
		return nil, utils.ErrInternal
	}

	var allOldClassesCount int64
	if err := s.db.Model(&models.Class{}).Where("academic_year_id = ? AND is_active = true", activeYear.ID).Count(&allOldClassesCount).Error; err != nil {
		return nil, utils.ErrInternal
	}

	classIDs := make([]int64, 0, len(activeClasses))
	waliSet := make(map[int64]bool)
	for _, c := range activeClasses {
		classIDs = append(classIDs, c.ID)
		if c.WaliKelasUserID != nil {
			waliSet[*c.WaliKelasUserID] = true
		}
	}

	studentCountByClass := make(map[int64]int)
	if len(classIDs) > 0 {
		type cntRow struct {
			ClassID int64 `gorm:"column:class_id"`
			Total   int   `gorm:"column:total"`
		}
		var rows []cntRow
		if err := s.db.Table("students").
			Select("class_id, COUNT(*) AS total").
			Where("class_id IN ?", classIDs).
			Group("class_id").
			Scan(&rows).Error; err != nil {
			return nil, utils.ErrInternal
		}
		for _, r := range rows {
			studentCountByClass[r.ClassID] = r.Total
		}
	}

	var resetSiswaInti int64
	if len(classIDs) > 0 {
		if err := s.db.Model(&models.Student{}).
			Where("class_id IN ? AND siswa_inti_position IS NOT NULL", classIDs).
			Count(&resetSiswaInti).Error; err != nil {
			return nil, utils.ErrInternal
		}
	}

	var classlessCount int64
	if err := s.db.Model(&models.Student{}).Where("class_id IS NULL").Count(&classlessCount).Error; err != nil {
		return nil, utils.ErrInternal
	}

	var existingTargetYearID *int64
	existingTargetClasses := make(map[string]bool)
	if resp.TargetAcademicYearName != nil {
		var targetAY models.AcademicYear
		if err := s.db.Where("lower(name) = lower(?)", *resp.TargetAcademicYearName).First(&targetAY).Error; err == nil {
			existingTargetYearID = &targetAY.ID
			var existingNames []string
			if err := s.db.Table("classes").Where("academic_year_id = ?", targetAY.ID).Pluck("name", &existingNames).Error; err == nil {
				for _, n := range existingNames {
					existingTargetClasses[strings.ToLower(strings.TrimSpace(n))] = true
				}
			}
		}
	}
	_ = existingTargetYearID

	promotedCount := 0
	graduatedCount := 0
	createdClassesCount := 0
	for _, c := range activeClasses {
		cnt := studentCountByClass[c.ID]
		if c.GradeLevel == 12 {
			var activeGrad int64
			if err := s.db.Table("students s").
				Joins("JOIN users u ON u.id = s.user_id").
				Where("s.class_id = ? AND u.is_active = true", c.ID).
				Count(&activeGrad).Error; err == nil {
				graduatedCount += int(activeGrad)
			}
			continue
		}
		if c.GradeLevel == 10 || c.GradeLevel == 11 {
			promotedCount += cnt
			newName, ok := transformClassName(c.Name, c.GradeLevel)
			status := "auto"
			if !ok {
				status = "manual_required"
			} else if existingTargetClasses[strings.ToLower(strings.TrimSpace(newName))] {
				status = "existing_target"
			}
			if status != "existing_target" {
				createdClassesCount++
			}
			resp.ClassMappings = append(resp.ClassMappings, dto.MigrationClassMappingItem{
				OldClassID:   c.ID,
				OldClassName: c.Name,
				GradeLevel:   c.GradeLevel,
				NewClassName: newName,
				Status:       status,
				StudentCount: cnt,
			})
		}
	}

	resp.Impact = dto.MigrationImpactSummary{
		PromotedStudentsCount:    promotedCount,
		GraduatedStudentsCount:   graduatedCount,
		CreatedClassesCount:      createdClassesCount,
		DeactivatedOldClasses:    int(allOldClassesCount),
		RevokedWaliKelasRoles:    len(waliSet),
		ResetSiswaIntiCount:      int(resetSiswaInti),
		UnaffectedClasslessCount: int(classlessCount),
	}
	return resp, nil
}

// Run mengeksekusi migrasi semester / kenaikan kelas secara atomik (F10.1).
func (s *AcademicYearMigrationService) Run(ctx context.Context, actorID int64, req dto.MigrationRunRequest) (*dto.MigrationRecordResponse, error) {
	reqType := strings.TrimSpace(req.MigrationType)
	if reqType != models.MigrationTypeNextSemester && reqType != models.MigrationTypeGradePromotion {
		return nil, validationError("migration_type", utils.FieldInvalidStatus, "migration_type harus next_semester atau grade_promotion")
	}
	if req.FromAcademicYearID <= 0 {
		return nil, validationError("from_academic_year_id", utils.FieldRequired, "from_academic_year_id wajib diisi")
	}

	now := s.now().In(jakartaLocation())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, jakartaLocation())
	var migrationID int64

	// Gunakan konteks independen agar koneksi HTTP yang terputus tidak membatalkan transaksi migrasi (No. 21).
	txCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	err := s.db.WithContext(txCtx).Transaction(func(tx *gorm.DB) error {
		var acquired bool
		if err := tx.Raw("SELECT pg_try_advisory_xact_lock(?)", migrationAdvisoryLockID).Scan(&acquired).Error; err != nil {
			return utils.ErrInternal
		}
		if !acquired {
			return utils.ErrMigrationInProgress
		}

		// Cek cooldown < 30 hari.
		var latest models.AcademicYearMigration
		err := tx.Order("executed_at DESC, id DESC").Take(&latest).Error
		if err == nil {
			days := int(now.Sub(latest.ExecutedAt).Hours() / 24)
			if days < 30 && !req.ConfirmCooldownOverride {
				return utils.ErrCooldownConfirmationRequired
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return utils.ErrInternal
		}
		cooldownUsed := err == nil && int(now.Sub(latest.ExecutedAt).Hours()/24) < 30 && req.ConfirmCooldownOverride

		var activeYear models.AcademicYear
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("is_active = true").
			First(&activeYear).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return utils.ErrAcademicYearNotFound
			}
			return utils.ErrInternal
		}

		if req.FromAcademicYearID != activeYear.ID {
			return utils.ErrStaleData.WithMessage("Tahun ajaran aktif telah berubah, silakan muat ulang preview migrasi")
		}
		expectedType := models.MigrationTypeNextSemester
		if activeYear.Semester == 2 {
			expectedType = models.MigrationTypeGradePromotion
		}
		if reqType != expectedType {
			return utils.ErrStaleData.WithMessage("Jenis migrasi tidak sesuai dengan semester aktif saat ini, silakan muat ulang preview migrasi")
		}

		// Case 1: Semester 1 -> Semester 2 (tanpa perubahan kelas/siswa).
		if activeYear.Semester == 1 {
			if err := tx.Model(&models.AcademicYear{}).
				Where("id = ?", activeYear.ID).
				Updates(map[string]interface{}{
					"semester":   int16(2),
					"updated_at": now,
				}).Error; err != nil {
				return utils.ErrInternal
			}

			notesRaw, _ := json.Marshal(map[string]interface{}{
				"cooldown_override_used": cooldownUsed,
			})
			mig := models.AcademicYearMigration{
				Type:               models.MigrationTypeNextSemester,
				FromAcademicYearID: activeYear.ID,
				ToAcademicYearID:   nil,
				FromSemester:       1,
				ToSemester:         2,
				ExecutedByUserID:   actorID,
				ExecutedAt:         now,
				Notes:              notesRaw,
			}
			if err := tx.Create(&mig).Error; err != nil {
				return utils.ErrInternal
			}
			migrationID = mig.ID

			snap, _ := marshalAuditSnapshot(map[string]interface{}{
				"migration_id":          mig.ID,
				"type":                  mig.Type,
				"from_academic_year_id": activeYear.ID,
				"from_semester":         1,
				"to_semester":           2,
			})
			return s.audit.LogTx(txCtx, tx, AuditEvent{
				ActorID:           actorID,
				TargetType:        TargetTypeAcademicYear,
				TargetID:          activeYear.ID,
				TargetDescription: activeYear.Name,
				Action:            ActionAcademicYearMigrated,
				EpicSource:        EpicSourceDataMaster,
				Snapshot:          snap,
			})
		}

		// Case 2: Semester 2 -> Tahun Ajaran Baru Semester 1 (Grade Promotion).
		newStartDate, newSem2StartDate, newEndDate, err := parseGradePromotionDates(req)
		if err != nil {
			return err
		}

		targetYearName, ok := nextAcademicYearName(activeYear.Name)
		if !ok {
			targetYearName = strings.TrimSpace(req.NewAcademicYearName)
			if targetYearName == "" {
				return validationError("new_academic_year_name", utils.FieldRequired, "new_academic_year_name wajib diisi karena format tahun ajaran aktif bukan YYYY/YYYY+1")
			}
		}

		// 1. Tutup TA lama & buat TA baru.
		oldUpdates := map[string]interface{}{
			"is_active":  false,
			"updated_at": now,
		}
		if activeYear.EndDate == nil {
			endDate := today
			if endDate.Before(activeYear.StartDate) {
				endDate = activeYear.StartDate
			}
			oldUpdates["end_date"] = endDate
		}
		if err := tx.Model(&models.AcademicYear{}).Where("id = ?", activeYear.ID).Updates(oldUpdates).Error; err != nil {
			return utils.ErrInternal
		}

		var newYear models.AcademicYear
		reusedExistingYear := false
		findNewErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("lower(name) = lower(?)", targetYearName).
			First(&newYear).Error
		if findNewErr == nil {
			reusedExistingYear = true
			if err := tx.Model(&models.AcademicYear{}).
				Where("id = ?", newYear.ID).
				Updates(map[string]interface{}{
					"is_active":  true,
					"semester":   int16(1),
					"updated_at": now,
				}).Error; err != nil {
				return utils.ErrInternal
			}
			newYear.IsActive = true
			newYear.Semester = 1
		} else if errors.Is(findNewErr, gorm.ErrRecordNotFound) {
			sem2Copy := newSem2StartDate
			endCopy := newEndDate
			newYear = models.AcademicYear{
				Name:               targetYearName,
				Semester:           1,
				StartDate:          newStartDate,
				Semester2StartDate: &sem2Copy,
				EndDate:            &endCopy,
				IsActive:           true,
				UpdatedAt:          now,
			}
			if err := tx.Create(&newYear).Error; err != nil {
				if isUniqueViolation(err) {
					return utils.ErrAcademicYearAlreadyExists
				}
				return utils.ErrInternal
			}
		} else {
			return utils.ErrInternal
		}

		// 2. Muat kelas aktif TA lama & bangun kelas baru untuk tingkat 10 & 11.
		var oldClasses []models.Class
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("academic_year_id = ? AND is_active = true", activeYear.ID).
			Order("grade_level ASC, name ASC, id ASC").
			Find(&oldClasses).Error; err != nil {
			return utils.ErrInternal
		}

		overrideMap := make(map[int64]string, len(req.ClassNameOverrides))
		for _, ov := range req.ClassNameOverrides {
			overrideMap[ov.OldClassID] = strings.TrimSpace(ov.NewClassName)
		}

		oldToNewClass := make(map[int64]int64)
		usedNewNames := make(map[string]bool)
		skippedExisting := make([]string, 0)
		manualOverridesNote := make([]map[string]interface{}, 0)
		createdClassesCount := 0
		oldClassIDs := make([]int64, 0, len(oldClasses))
		grade12ClassIDs := make([]int64, 0)
		formerWaliIDs := make([]int64, 0)

		for _, oldCls := range oldClasses {
			oldClassIDs = append(oldClassIDs, oldCls.ID)
			if oldCls.WaliKelasUserID != nil {
				formerWaliIDs = append(formerWaliIDs, *oldCls.WaliKelasUserID)
			}
			if oldCls.GradeLevel == 12 {
				grade12ClassIDs = append(grade12ClassIDs, oldCls.ID)
				continue
			}
			if oldCls.GradeLevel != 10 && oldCls.GradeLevel != 11 {
				continue
			}

			newName, autoOK := transformClassName(oldCls.Name, oldCls.GradeLevel)
			if ovName, hasOv := overrideMap[oldCls.ID]; hasOv && ovName != "" {
				newName = ovName
				manualOverridesNote = append(manualOverridesNote, map[string]interface{}{
					"old_class_id":   oldCls.ID,
					"old_class_name": oldCls.Name,
					"new_class_name": newName,
				})
			} else if !autoOK {
				return validationError("class_name_overrides", utils.FieldRequired, fmt.Sprintf("Nama kelas baru wajib diisi manual untuk kelas %s", oldCls.Name))
			}

			lowerName := strings.ToLower(newName)
			if usedNewNames[lowerName] {
				return validationError("class_name_overrides", utils.CodeClassAlreadyExists, fmt.Sprintf("Nama kelas baru duplikat: %s", newName))
			}
			usedNewNames[lowerName] = true

			var existingTarget models.Class
			findErr := tx.Where("academic_year_id = ? AND lower(name) = ?", newYear.ID, lowerName).First(&existingTarget).Error
			if findErr == nil {
				oldToNewClass[oldCls.ID] = existingTarget.ID
				skippedExisting = append(skippedExisting, existingTarget.Name)
				continue
			}
			if !errors.Is(findErr, gorm.ErrRecordNotFound) {
				return utils.ErrInternal
			}

			newCls := models.Class{
				Name:            newName,
				GradeLevel:      oldCls.GradeLevel + 1,
				AcademicYearID:  newYear.ID,
				WaliKelasUserID: nil,
				IsActive:        true,
				UpdatedAt:       now,
			}
			if err := tx.Create(&newCls).Error; err != nil {
				return utils.ErrInternal
			}
			oldToNewClass[oldCls.ID] = newCls.ID
			createdClassesCount++
		}

		// 3. Reset siswa_inti_position & cabut role siswa_inti SEBELUM memindahkan class_id.
		var resetSiswaIntiCount int64
		if len(oldClassIDs) > 0 {
			var affectedUserIDs []int64
			if err := tx.Table("students").
				Where("class_id IN ? AND siswa_inti_position IS NOT NULL", oldClassIDs).
				Pluck("user_id", &affectedUserIDs).Error; err != nil {
				return utils.ErrInternal
			}
			res := tx.Model(&models.Student{}).
				Where("class_id IN ? AND siswa_inti_position IS NOT NULL", oldClassIDs).
				Updates(map[string]interface{}{
					"siswa_inti_position": nil,
					"updated_at":          now,
				})
			if res.Error != nil {
				return utils.ErrInternal
			}
			resetSiswaIntiCount = res.RowsAffected

			if len(affectedUserIDs) > 0 {
				if err := tx.Exec(
					"DELETE FROM user_roles WHERE user_id IN ? AND role_id = (SELECT id FROM roles WHERE name = ?)",
					affectedUserIDs, models.RoleSiswaInti,
				).Error; err != nil {
					return utils.ErrInternal
				}
			}
		}

		// 4. Pindahkan siswa kelas 10 & 11, luluskan siswa aktif kelas 12.
		var promotedCount int64
		for oldID, newID := range oldToNewClass {
			res := tx.Model(&models.Student{}).
				Where("class_id = ?", oldID).
				Updates(map[string]interface{}{
					"class_id":   newID,
					"updated_at": now,
				})
			if res.Error != nil {
				return utils.ErrInternal
			}
			promotedCount += res.RowsAffected
		}

		var graduatedCount int64
		if len(grade12ClassIDs) > 0 {
			var gradUserIDs []int64
			if err := tx.Table("students s").
				Joins("JOIN users u ON u.id = s.user_id").
				Where("s.class_id IN ? AND u.is_active = true", grade12ClassIDs).
				Pluck("u.id", &gradUserIDs).Error; err != nil {
				return utils.ErrInternal
			}
			if len(gradUserIDs) > 0 {
				res := tx.Model(&models.User{}).
					Where("id IN ?", gradUserIDs).
					Updates(map[string]interface{}{
						"is_active":           false,
						"deactivation_reason": "graduated",
						"deactivated_at":      now,
						"updated_at":          now,
					})
				if res.Error != nil {
					return utils.ErrInternal
				}
				graduatedCount = res.RowsAffected
				if err := tx.Where("user_id IN ?", gradUserIDs).Delete(&models.Session{}).Error; err != nil {
					return utils.ErrInternal
				}
			}
		}

		// 5. Nonaktifkan seluruh kelas TA lama & cabut role wali_kelas mantan wali kelas.
		var deactivatedOldClassesCount int64
		var revokedWaliCount int64
		if len(oldClassIDs) > 0 {
			res := tx.Model(&models.Class{}).
				Where("academic_year_id = ? AND is_active = true", activeYear.ID).
				Updates(map[string]interface{}{
					"is_active":  false,
					"updated_at": now,
				})
			if res.Error != nil {
				return utils.ErrInternal
			}
			deactivatedOldClassesCount = res.RowsAffected
		}
		if len(formerWaliIDs) > 0 {
			res := tx.Exec(`
				DELETE FROM user_roles
				WHERE user_id IN ?
				  AND role_id = (SELECT id FROM roles WHERE name = ?)
				  AND user_id NOT IN (
					SELECT wali_kelas_user_id FROM classes
					WHERE is_active = true AND wali_kelas_user_id IS NOT NULL
				  )
			`, formerWaliIDs, models.RoleWaliKelas)
			if res.Error != nil {
				return utils.ErrInternal
			}
			revokedWaliCount = res.RowsAffected
		}

		// 6. Catat academic_year_migrations & activity_logs.
		notesRaw, _ := json.Marshal(map[string]interface{}{
			"skipped_existing_classes":       skippedExisting,
			"manual_class_name_overrides":    manualOverridesNote,
			"deactivated_old_classes_count":  deactivatedOldClassesCount,
			"revoked_wali_kelas_roles_count": revokedWaliCount,
			"reset_siswa_inti_count":         resetSiswaIntiCount,
			"cooldown_override_used":         cooldownUsed,
		})
		mig := models.AcademicYearMigration{
			Type:                   models.MigrationTypeGradePromotion,
			FromAcademicYearID:     activeYear.ID,
			ToAcademicYearID:       &newYear.ID,
			PromotedStudentsCount:  int(promotedCount),
			GraduatedStudentsCount: int(graduatedCount),
			CreatedClassesCount:    createdClassesCount,
			ExecutedByUserID:       actorID,
			ExecutedAt:             now,
			FromSemester:           2,
			ToSemester:             1,
			Notes:                  notesRaw,
		}
		if err := tx.Create(&mig).Error; err != nil {
			return utils.ErrInternal
		}
		migrationID = mig.ID

		snap, _ := marshalAuditSnapshot(map[string]interface{}{
			"migration_id":                  mig.ID,
			"type":                          mig.Type,
			"from_academic_year_id":         activeYear.ID,
			"to_academic_year_id":           newYear.ID,
			"reused_existing_academic_year": reusedExistingYear,
			"new_start_date":                newStartDate.Format(dateFormatYYYYMMDD),
			"new_semester_2_start_date":     newSem2StartDate.Format(dateFormatYYYYMMDD),
			"new_end_date":                  newEndDate.Format(dateFormatYYYYMMDD),
			"promoted_students_count":       mig.PromotedStudentsCount,
			"graduated_students_count":      mig.GraduatedStudentsCount,
			"created_classes_count":         mig.CreatedClassesCount,
		})
		return s.audit.LogTx(txCtx, tx, AuditEvent{
			ActorID:           actorID,
			TargetType:        TargetTypeAcademicYear,
			TargetID:          newYear.ID,
			TargetDescription: fmt.Sprintf("%s -> %s", activeYear.Name, newYear.Name),
			Action:            ActionAcademicYearMigrated,
			EpicSource:        EpicSourceDataMaster,
			Snapshot:          snap,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	res, err := s.GetHistory(ctx, migrationID)
	if err != nil {
		return nil, err
	}
	if res.Type == models.MigrationTypeGradePromotion {
		res.OperationalReminder = "Segera tugaskan Wali Kelas untuk kelas baru di menu Manajemen Wali Kelas (Epic 9) dan buat kelas tingkat X baru di Master Data Kelas (Epic 3)."
	}
	return res, nil
}

// ListHistory mengembalikan riwayat migrasi tahun ajaran (F10.4).
func (s *AcademicYearMigrationService) ListHistory(ctx context.Context, page, limit int) (*dto.MigrationHistoryListResponse, error) {
	page, limit, err := normalizePageLimit(page, limit)
	if err != nil {
		return nil, err
	}

	var total int64
	if err := s.db.Model(&models.AcademicYearMigration{}).Count(&total).Error; err != nil {
		return nil, utils.ErrInternal
	}

	var rows []models.AcademicYearMigration
	offset := (page - 1) * limit
	if err := s.db.
		Preload("FromAcademicYear").
		Preload("ToAcademicYear").
		Preload("ExecutedBy").
		Order("executed_at DESC, id DESC").
		Offset(offset).
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil, utils.ErrInternal
	}

	items := make([]dto.MigrationRecordResponse, 0, len(rows))
	for i := range rows {
		items = append(items, toMigrationRecordResponse(&rows[i]))
	}
	return &dto.MigrationHistoryListResponse{
		Items: items,
		Meta:  buildPaginationMeta(page, limit, total),
	}, nil
}

// GetHistory mengembalikan detail satu riwayat migrasi (F10.4).
func (s *AcademicYearMigrationService) GetHistory(ctx context.Context, id int64) (*dto.MigrationRecordResponse, error) {
	var row models.AcademicYearMigration
	if err := s.db.
		Preload("FromAcademicYear").
		Preload("ToAcademicYear").
		Preload("ExecutedBy").
		First(&row, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, utils.ErrNotFound.WithMessage("Riwayat migrasi tidak ditemukan")
		}
		return nil, utils.ErrInternal
	}
	resp := toMigrationRecordResponse(&row)
	return &resp, nil
}

// RunAutoDeactivateNoClass menonaktifkan otomatis siswa tanpa kelas >= 30 hari (F10.2).
func (s *AcademicYearMigrationService) RunAutoDeactivateNoClass(ctx context.Context) error {
	now := s.now().In(jakartaLocation())
	cutoff := now.AddDate(0, 0, -30)
	dateStr := now.Format(dateFormatYYYYMMDD)

	type candidate struct {
		StudentID         int64     `gorm:"column:student_id"`
		UserID            int64     `gorm:"column:user_id"`
		Name              string    `gorm:"column:name"`
		NISN              string    `gorm:"column:nisn"`
		ClassUnassignedAt time.Time `gorm:"column:class_unassigned_at"`
	}
	var candidates []candidate
	if err := s.db.WithContext(ctx).Table("students s").
		Select("s.id AS student_id, u.id AS user_id, u.name, s.nisn, s.class_unassigned_at").
		Joins("JOIN users u ON u.id = s.user_id").
		Where("s.class_id IS NULL AND u.is_active = true AND s.class_unassigned_at IS NOT NULL AND s.class_unassigned_at <= ?", cutoff).
		Scan(&candidates).Error; err != nil {
		return err
	}

	for _, c := range candidates {
		err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&models.User{}).
				Where("id = ? AND is_active = true", c.UserID).
				Updates(map[string]interface{}{
					"is_active":           false,
					"deactivation_reason": "no_class_30d",
					"deactivated_at":      now,
					"updated_at":          now,
				})
			if res.Error != nil || res.RowsAffected == 0 {
				return res.Error
			}
			if err := tx.Where("user_id = ?", c.UserID).Delete(&models.Session{}).Error; err != nil {
				return err
			}
			snap, _ := marshalAuditSnapshot(map[string]interface{}{
				"student_id":          c.StudentID,
				"user_id":             c.UserID,
				"nisn":                c.NISN,
				"class_unassigned_at": c.ClassUnassignedAt,
				"deactivation_reason": "no_class_30d",
			})
			return s.audit.LogTx(ctx, tx, AuditEvent{
				IsSystemActor:     true,
				TargetType:        TargetTypeStudent,
				TargetID:          c.StudentID,
				TargetDescription: c.Name,
				Action:            ActionStudentDeactivatedNoCls,
				EpicSource:        EpicSourceDataMaster,
				IdempotencyKey:    fmt.Sprintf("no_class_30d:%d:%s", c.StudentID, dateStr),
				Snapshot:          snap,
			})
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// RunAutoArchiveGraduated mengarsipkan otomatis alumni yang lulus >= 30 hari lalu (F10.3).
func (s *AcademicYearMigrationService) RunAutoArchiveGraduated(ctx context.Context) error {
	now := s.now().In(jakartaLocation())
	cutoff := now.AddDate(0, 0, -30)
	dateStr := now.Format(dateFormatYYYYMMDD)

	var candidates []models.User
	if err := s.db.WithContext(ctx).
		Where("is_active = false AND deactivation_reason = ? AND archived = false AND deactivated_at IS NOT NULL AND deactivated_at <= ?", "graduated", cutoff).
		Find(&candidates).Error; err != nil {
		return err
	}

	for _, u := range candidates {
		err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&models.User{}).
				Where("id = ? AND archived = false", u.ID).
				Updates(map[string]interface{}{
					"archived":    true,
					"archived_at": now,
					"updated_at":  now,
				})
			if res.Error != nil || res.RowsAffected == 0 {
				return res.Error
			}
			snap, _ := marshalAuditSnapshot(map[string]interface{}{
				"user_id":        u.ID,
				"deactivated_at": u.DeactivatedAt,
				"archived_at":    now,
			})
			return s.audit.LogTx(ctx, tx, AuditEvent{
				IsSystemActor:     true,
				TargetType:        TargetTypeUser,
				TargetID:          u.ID,
				TargetDescription: u.Name,
				Action:            ActionStudentArchived,
				EpicSource:        EpicSourceDataMaster,
				IdempotencyKey:    fmt.Sprintf("archive_graduated:%d:%s", u.ID, dateStr),
				Snapshot:          snap,
			})
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *AcademicYearMigrationService) findActiveYear() (*models.AcademicYear, error) {
	var year models.AcademicYear
	if err := s.db.Where("is_active = true").First(&year).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, utils.ErrAcademicYearNotFound
		}
		return nil, utils.ErrInternal
	}
	return &year, nil
}

func (s *AcademicYearMigrationService) checkCooldown(now time.Time) (bool, *time.Time, *int) {
	var latest models.AcademicYearMigration
	if err := s.db.Order("executed_at DESC, id DESC").Take(&latest).Error; err != nil {
		return false, nil, nil
	}
	days := int(now.Sub(latest.ExecutedAt).Hours() / 24)
	t := latest.ExecutedAt
	return days < 30, &t, &days
}

func nextAcademicYearName(current string) (string, bool) {
	m := academicYearPattern.FindStringSubmatch(strings.TrimSpace(current))
	if len(m) != 3 {
		return "", false
	}
	y1, err1 := strconv.Atoi(m[1])
	y2, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil || y2 != y1+1 {
		return "", false
	}
	return fmt.Sprintf("%d/%d", y1+1, y2+1), true
}

func transformClassName(name string, grade int16) (string, bool) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", false
	}
	upper := strings.ToUpper(trimmed)

	var fromPrefixes []string
	var toPrefix string
	switch grade {
	case 10:
		fromPrefixes = []string{"X", "10"}
		toPrefix = "XI"
	case 11:
		fromPrefixes = []string{"XI", "11"}
		toPrefix = "XII"
	default:
		return "", false
	}

	for idx, p := range fromPrefixes {
		if strings.HasPrefix(upper, p) && len(trimmed) > len(p) {
			sep := trimmed[len(p)]
			if sep == ' ' || sep == '-' || sep == '_' {
				target := toPrefix
				if idx == 1 {
					if grade == 10 {
						target = "11"
					} else {
						target = "12"
					}
				}
				return target + trimmed[len(p):], true
			}
		}
	}
	return "", false
}

func toMigrationRecordResponse(rec *models.AcademicYearMigration) dto.MigrationRecordResponse {
	resp := dto.MigrationRecordResponse{
		ID:                     rec.ID,
		Type:                   rec.Type,
		FromSemester:           rec.FromSemester,
		ToSemester:             rec.ToSemester,
		PromotedStudentsCount:  rec.PromotedStudentsCount,
		GraduatedStudentsCount: rec.GraduatedStudentsCount,
		CreatedClassesCount:    rec.CreatedClassesCount,
		ExecutedAt:             rec.ExecutedAt,
		Notes:                  rec.Notes,
	}
	if rec.FromAcademicYear != nil {
		resp.FromAcademicYear = dto.MigrationAcademicYearSummary{
			ID:       rec.FromAcademicYear.ID,
			Name:     rec.FromAcademicYear.Name,
			Semester: rec.FromAcademicYear.Semester,
		}
	} else {
		resp.FromAcademicYear = dto.MigrationAcademicYearSummary{ID: rec.FromAcademicYearID}
	}
	if rec.ToAcademicYear != nil {
		resp.ToAcademicYear = &dto.MigrationAcademicYearSummary{
			ID:       rec.ToAcademicYear.ID,
			Name:     rec.ToAcademicYear.Name,
			Semester: rec.ToAcademicYear.Semester,
		}
	} else if rec.ToAcademicYearID != nil {
		resp.ToAcademicYear = &dto.MigrationAcademicYearSummary{ID: *rec.ToAcademicYearID}
	}
	if rec.ExecutedBy != nil {
		resp.ExecutedBy = dto.MigrationActorSummary{
			ID:    rec.ExecutedBy.ID,
			Name:  rec.ExecutedBy.Name,
			Email: rec.ExecutedBy.Email,
		}
	} else {
		resp.ExecutedBy = dto.MigrationActorSummary{ID: rec.ExecutedByUserID}
	}
	return resp
}

func parseGradePromotionDates(req dto.MigrationRunRequest) (time.Time, time.Time, time.Time, error) {
	newStartDate, err := parseDateField("new_start_date", req.NewStartDate)
	if err != nil {
		return time.Time{}, time.Time{}, time.Time{}, err
	}
	newSem2StartDate, err := parseDateField("new_semester_2_start_date", req.NewSemester2StartDate)
	if err != nil {
		return time.Time{}, time.Time{}, time.Time{}, err
	}
	newEndDate, err := parseDateField("new_end_date", req.NewEndDate)
	if err != nil {
		return time.Time{}, time.Time{}, time.Time{}, err
	}
	if !newSem2StartDate.After(newStartDate) {
		return time.Time{}, time.Time{}, time.Time{}, validationError("new_semester_2_start_date", utils.FieldInvalidDateRange, "new_semester_2_start_date harus setelah new_start_date")
	}
	if !newEndDate.After(newSem2StartDate) {
		return time.Time{}, time.Time{}, time.Time{}, validationError("new_end_date", utils.FieldInvalidDateRange, "new_end_date harus setelah new_semester_2_start_date")
	}
	return newStartDate, newSem2StartDate, newEndDate, nil
}

var _ = repositories.ErrNotFound
