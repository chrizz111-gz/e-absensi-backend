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

var validSiswaIntiPositions = map[string]bool{
	models.SiswaIntiKetuaKelas:  true,
	models.SiswaIntiWakilKetua:  true,
	models.SiswaIntiSekretaris1: true,
	models.SiswaIntiSekretaris2: true,
}

// HomeroomService mengelola proses bisnis EPIC 9 — Homeroom Management.
type HomeroomService struct {
	db       *gorm.DB
	classes  *repositories.ClassRepository
	students *repositories.StudentRepository
	users    *repositories.UserRepository
	roles    *repositories.RoleRepository
	audit    AuditLogger
	notifier *NotificationService
	now      func() time.Time
}

// SetNotifier menyambungkan NotificationService (Epic 12).
func (s *HomeroomService) SetNotifier(n *NotificationService) {
	s.notifier = n
}

// NewHomeroomService membuat instance HomeroomService.
func NewHomeroomService(db *gorm.DB, audit AuditLogger) *HomeroomService {
	if audit == nil {
		audit = NewNoopAuditLogger()
	}
	return &HomeroomService{
		db:       db,
		classes:  repositories.NewClassRepository(db),
		students: repositories.NewStudentRepository(db),
		users:    repositories.NewUserRepository(db),
		roles:    repositories.NewRoleRepository(db),
		audit:    audit,
		now:      time.Now,
	}
}

// AssignWaliKelas menetapkan atau melepas Wali Kelas pada suatu kelas (F9.1)
// dalam 1 transaksi atomik dan menyinkronkan role wali_kelas di user_roles.
func (s *HomeroomService) AssignWaliKelas(ctx context.Context, actorID, classID int64, req dto.AssignWaliKelasRequest) (*dto.ClassResponse, error) {
	if req.UpdatedAt == nil {
		return nil, validationError("updated_at", utils.FieldRequired, "updated_at wajib diisi")
	}

	now := s.now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txClasses := s.classes.WithTx(tx)
		txUsers := s.users.WithTx(tx)
		txRoles := s.roles.WithTx(tx)

		classObj, err := txClasses.FindByIDForUpdate(classID)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrClassNotFound
			}
			return utils.ErrInternal
		}
		if !sameTimestamp(*req.UpdatedAt, classObj.UpdatedAt) {
			return utils.ErrStaleData
		}
		if !classObj.IsActive {
			return utils.ErrClassInactive
		}
		var ayActive bool
		if err := tx.Table("academic_years").Select("is_active").Where("id = ?", classObj.AcademicYearID).Scan(&ayActive).Error; err != nil {
			return utils.ErrInternal
		}
		if !ayActive {
			return utils.ErrClassInactive.WithMessage("Wali Kelas tidak dapat diubah pada kelas di tahun ajaran nonaktif")
		}

		waliRole, err := txRoles.FindByName(models.RoleWaliKelas)
		if err != nil {
			return utils.ErrInternal
		}

		oldWaliID := classObj.WaliKelasUserID

		if req.WaliKelasUserID != nil {
			targetUser, err := txUsers.FindByIDForUpdate(*req.WaliKelasUserID)
			if err != nil {
				if errors.Is(err, repositories.ErrNotFound) {
					return utils.ErrUserNotFound
				}
				return utils.ErrInternal
			}
			if !targetUser.IsActive || targetUser.Archived {
				return utils.ErrUserInactive
			}
			roles, err := txUsers.GetRoles(targetUser.ID)
			if err != nil {
				return utils.ErrInternal
			}
			if isStudent(roles) || !hasStaffRole(roles) {
				return utils.ErrInvalidWaliKelasCandidate
			}

			// Cek partial unique: 1 guru hanya boleh jadi Wali Kelas di 1 kelas aktif.
			var otherCount int64
			if err := tx.Model(&models.Class{}).
				Where("wali_kelas_user_id = ? AND is_active = true AND id <> ?", targetUser.ID, classID).
				Count(&otherCount).Error; err != nil {
				return utils.ErrInternal
			}
			if otherCount > 0 {
				return utils.ErrUserAlreadyWaliKelasElsewhere
			}

			if err := txUsers.AssignRole(targetUser.ID, waliRole.ID); err != nil {
				return utils.ErrInternal
			}
		}

		rows, err := txClasses.Update(classID, classObj.UpdatedAt, map[string]interface{}{
			"wali_kelas_user_id": req.WaliKelasUserID,
			"updated_at":         now,
		})
		if err != nil {
			return err
		}
		if rows == 0 {
			return utils.ErrStaleData
		}

		// Cabut role wali_kelas dari pemegang lama jika sudah tidak mengampu kelas aktif mana pun.
		if oldWaliID != nil && (req.WaliKelasUserID == nil || *oldWaliID != *req.WaliKelasUserID) {
			var remaining int64
			if err := tx.Model(&models.Class{}).
				Where("wali_kelas_user_id = ? AND is_active = true", *oldWaliID).
				Count(&remaining).Error; err != nil {
				return utils.ErrInternal
			}
			if remaining == 0 {
				if err := tx.Exec("DELETE FROM user_roles WHERE user_id = ? AND role_id = ?", *oldWaliID, waliRole.ID).Error; err != nil {
					return utils.ErrInternal
				}
			}
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"class_id":          classID,
			"wali_kelas_before": oldWaliID,
			"wali_kelas_after":  req.WaliKelasUserID,
		})
		if err != nil {
			return utils.ErrInternal
		}
		waliAction := ActionWaliKelasAssigned
		if req.WaliKelasUserID == nil {
			waliAction = ActionWaliKelasRemoved
		} else if oldWaliID != nil {
			waliAction = ActionWaliKelasChanged
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:           actorID,
			TargetType:        TargetTypeClass,
			TargetID:          classID,
			TargetDescription: classObj.Name,
			Action:            waliAction,
			EpicSource:        EpicSourceKelasWali,
			Snapshot:          snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		if isUniqueViolation(err) {
			return nil, utils.ErrUserAlreadyWaliKelasElsewhere
		}
		return nil, utils.ErrInternal
	}

	updatedClass, err := s.classes.FindByID(classID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	counts, _ := s.classes.CountStudentsByClassIDs([]int64{classID})
	resp := toClassResponse(updatedClass, counts[classID], nil)
	return &resp, nil
}

// ListWaliKelas mengembalikan daftar monitoring kelas & Wali Kelas (GET /classes/wali-kelas - F9.2).
func (s *HomeroomService) ListWaliKelas(ctx context.Context, academicYearID *int64, isActive *bool) ([]dto.HomeroomOverviewItem, error) {
	items, _, err := s.classes.List(repositories.ClassListParams{
		Page:           1,
		Limit:          200,
		AcademicYearID: academicYearID,
		IsActive:       isActive,
	})
	if err != nil {
		return nil, utils.ErrInternal
	}

	classIDs := make([]int64, 0, len(items))
	for i := range items {
		classIDs = append(classIDs, items[i].ID)
	}
	counts, err := s.classes.CountStudentsByClassIDs(classIDs)
	if err != nil {
		return nil, utils.ErrInternal
	}

	siswaIntiCounts := make(map[int64]int64, len(classIDs))
	if len(classIDs) > 0 {
		type siRow struct {
			ClassID int64 `gorm:"column:class_id"`
			Total   int64 `gorm:"column:total"`
		}
		var siRows []siRow
		if err := s.db.WithContext(ctx).Table("students").
			Select("class_id, COUNT(*) AS total").
			Where("class_id IN ? AND siswa_inti_position IS NOT NULL", classIDs).
			Group("class_id").
			Scan(&siRows).Error; err == nil {
			for _, r := range siRows {
				siswaIntiCounts[r.ClassID] = r.Total
			}
		}
	}

	out := make([]dto.HomeroomOverviewItem, 0, len(items))
	for i := range items {
		var wk *dto.ClassWaliKelasSummary
		if items[i].WaliKelas != nil && items[i].WaliKelas.ID > 0 {
			wk = &dto.ClassWaliKelasSummary{
				ID:    items[i].WaliKelas.ID,
				Name:  items[i].WaliKelas.Name,
				Email: items[i].WaliKelas.Email,
			}
		}
		out = append(out, dto.HomeroomOverviewItem{
			ClassID:         items[i].ID,
			ClassName:       items[i].Name,
			GradeLevel:      items[i].GradeLevel,
			AcademicYearID:  items[i].AcademicYearID,
			IsActive:        items[i].IsActive,
			WaliKelasUserID: items[i].WaliKelasUserID,
			WaliKelas:       wk,
			StudentCount:    counts[items[i].ID],
			SiswaIntiCount:  siswaIntiCounts[items[i].ID],
			UpdatedAt:       items[i].UpdatedAt,
		})
	}
	return out, nil
}

// ListEligibleStudents mengembalikan daftar siswa aktif yang belum memiliki kelas
// (class_id IS NULL) untuk diundang Wali Kelas (GET /classes/:id/eligible-students - F9.3).
func (s *HomeroomService) ListEligibleStudents(ctx context.Context, actorID, classID int64, q string) ([]dto.StudentSummary, error) {
	if err := s.ensureWaliKelasOwner(actorID, classID); err != nil {
		return nil, err
	}

	isActive := true
	items, _, err := s.students.List(repositories.StudentListParams{
		Page:       1,
		Limit:      100,
		Q:          strings.TrimSpace(q),
		Unassigned: true,
		IsActive:   &isActive,
	})
	if err != nil {
		return nil, utils.ErrInternal
	}

	out := make([]dto.StudentSummary, 0, len(items))
	for _, st := range items {
		out = append(out, dto.StudentSummary{
			ID:       st.ID,
			UserID:   st.UserID,
			Name:     st.User.Name,
			NISN:     st.NISN,
			ClassID:  st.ClassID,
			IsActive: st.User.IsActive,
		})
	}
	return out, nil
}

// InviteStudent memasukkan siswa tanpa kelas (class_id IS NULL) ke dalam kelas
// oleh Wali Kelas terkait (POST /classes/:id/invite-student - F9.3).
func (s *HomeroomService) InviteStudent(ctx context.Context, actorID, classID int64, req dto.InviteStudentRequest) (*dto.ClassMemberItem, error) {
	if err := s.ensureWaliKelasOwner(actorID, classID); err != nil {
		return nil, err
	}

	now := s.now()
	var invited *models.Student
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txStudents := s.students.WithTx(tx)

		st, err := txStudents.FindByIDForUpdate(req.StudentID)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrStudentNotFound
			}
			return utils.ErrInternal
		}
		if st.ClassID != nil {
			return utils.ErrStudentAlreadyHasClass
		}

		fullSt, err := txStudents.FindByID(st.ID)
		if err != nil {
			return utils.ErrInternal
		}
		if !fullSt.User.IsActive || fullSt.User.Archived {
			return utils.ErrStudentInactive
		}

		if err := tx.Model(&models.Student{}).
			Where("id = ?", st.ID).
			Updates(map[string]interface{}{
				"class_id":            classID,
				"class_unassigned_at": nil,
				"updated_at":          now,
			}).Error; err != nil {
			return utils.ErrInternal
		}

		snapshot, err := marshalAuditSnapshot(map[string]interface{}{
			"class_id":   classID,
			"student_id": st.ID,
			"user_id":    st.UserID,
			"nisn":       st.NISN,
		})
		if err != nil {
			return utils.ErrInternal
		}
		if err := s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:           actorID,
			TargetType:        TargetTypeStudent,
			TargetID:          st.ID,
			TargetDescription: fullSt.User.Name,
			Action:            ActionClassMemberInvited,
			EpicSource:        EpicSourceKelasWali,
			Snapshot:          snapshot,
		}); err != nil {
			return err
		}
		invited = fullSt
		return nil
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	if s.notifier != nil {
		if cls, err := s.classes.FindByID(classID); err == nil {
			s.notifier.NotifyHomeroomEvent(models.NotificationTypeClassInvite, classID, cls.Name, invited.ID, invited.UserID, "")
		}
	}

	emailCopy := invited.User.Email
	nisnCopy := invited.NISN
	return &dto.ClassMemberItem{
		StudentID: invited.ID,
		UserID:    invited.UserID,
		Name:      invited.User.Name,
		Email:     &emailCopy,
		NISN:      &nisnCopy,
		IsActive:  invited.User.IsActive,
	}, nil
}

// AssignSiswaInti menetapkan atau mencabut jabatan Siswa Inti pada kelas perwalian
// (PATCH /classes/:id/siswa-inti/:position - F9.4) beserta sinkronisasi role siswa_inti.
func (s *HomeroomService) AssignSiswaInti(ctx context.Context, actorID, classID int64, position string, req dto.AssignSiswaIntiRequest) (*dto.ClassMembersResponse, error) {
	pos := strings.ToLower(strings.TrimSpace(position))
	if !validSiswaIntiPositions[pos] {
		return nil, validationError("position", utils.FieldInvalidStatus, "position harus ketua_kelas, wakil_ketua, sekretaris_1, atau sekretaris_2")
	}
	if err := s.ensureWaliKelasOwner(actorID, classID); err != nil {
		return nil, err
	}

	now := s.now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txStudents := s.students.WithTx(tx)
		txUsers := s.users.WithTx(tx)
		txRoles := s.roles.WithTx(tx)

		siswaIntiRole, err := txRoles.FindByName(models.RoleSiswaInti)
		if err != nil {
			return utils.ErrInternal
		}

		// Kunci pemegang posisi saat ini (jika ada) sebelum melakukan perubahan.
		var prevHolders []models.Student
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Preload("User").
			Where("class_id = ? AND siswa_inti_position = ?", classID, pos).
			Find(&prevHolders).Error; err != nil {
			return utils.ErrInternal
		}

		var target *models.Student
		var fullTarget *models.Student
		if req.StudentID != nil {
			target, err = txStudents.FindByIDForUpdate(*req.StudentID)
			if err != nil {
				if errors.Is(err, repositories.ErrNotFound) {
					return utils.ErrStudentNotFound
				}
				return utils.ErrInternal
			}
			if target.ClassID == nil || *target.ClassID != classID {
				return utils.ErrStudentNotClassMember
			}
			fullTarget, err = txStudents.FindByID(target.ID)
			if err != nil {
				return utils.ErrInternal
			}
			if !fullTarget.User.IsActive || fullTarget.User.Archived {
				return utils.ErrStudentInactive
			}
			if target.SiswaIntiPosition != nil && *target.SiswaIntiPosition != pos {
				return utils.ErrPositionAlreadyHeldByOther
			}
		}

		for _, prev := range prevHolders {
			if target != nil && prev.ID == target.ID {
				continue
			}
			if err := tx.Model(&models.Student{}).
				Where("id = ?", prev.ID).
				Updates(map[string]interface{}{
					"siswa_inti_position": nil,
					"updated_at":          now,
				}).Error; err != nil {
				return utils.ErrInternal
			}
			if err := tx.Exec("DELETE FROM user_roles WHERE user_id = ? AND role_id = ?", prev.UserID, siswaIntiRole.ID).Error; err != nil {
				return utils.ErrInternal
			}

			revokedSnapshot, err := marshalAuditSnapshot(map[string]interface{}{
				"class_id":        classID,
				"position":        pos,
				"student_id":      prev.ID,
				"revoked_user_id": prev.UserID,
			})
			if err != nil {
				return utils.ErrInternal
			}
			if err := s.audit.LogTx(ctx, tx, AuditEvent{
				ActorID:           actorID,
				TargetType:        TargetTypeClass,
				TargetID:          classID,
				TargetDescription: prev.User.Name,
				Action:            ActionSiswaIntiRevoked,
				EpicSource:        EpicSourceKelasWali,
				Snapshot:          revokedSnapshot,
			}); err != nil {
				return err
			}
		}

		if target != nil {
			if err := tx.Model(&models.Student{}).
				Where("id = ?", target.ID).
				Updates(map[string]interface{}{
					"siswa_inti_position": pos,
					"updated_at":          now,
				}).Error; err != nil {
				return utils.ErrInternal
			}
			if err := txUsers.AssignRole(target.UserID, siswaIntiRole.ID); err != nil {
				return utils.ErrInternal
			}

			assignedSnapshot, err := marshalAuditSnapshot(map[string]interface{}{
				"class_id":         classID,
				"position":         pos,
				"student_id":       target.ID,
				"assigned_user_id": target.UserID,
			})
			if err != nil {
				return utils.ErrInternal
			}
			if err := s.audit.LogTx(ctx, tx, AuditEvent{
				ActorID:           actorID,
				TargetType:        TargetTypeClass,
				TargetID:          classID,
				TargetDescription: fullTarget.User.Name,
				Action:            ActionSiswaIntiAssigned,
				EpicSource:        EpicSourceKelasWali,
				Snapshot:          assignedSnapshot,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		if isUniqueViolation(err) {
			return nil, utils.ErrSiswaIntiTaken
		}
		return nil, utils.ErrInternal
	}

	if s.notifier != nil && req.StudentID != nil {
		if cls, err := s.classes.FindByID(classID); err == nil {
			if st, err := s.students.FindByID(*req.StudentID); err == nil {
				s.notifier.NotifyHomeroomEvent(models.NotificationTypeSiswaIntiAssigned, classID, cls.Name, st.ID, st.UserID, position)
			}
		}
	}

	return s.GetMembers(ctx, actorID, []string{models.RoleWaliKelas}, classID)
}

// RevokeSiswaInti mencabut posisi Siswa Inti secara eksplisit
// (DELETE /classes/:id/siswa-inti/:position - F9.4).
func (s *HomeroomService) RevokeSiswaInti(ctx context.Context, actorID, classID int64, position string) (*dto.ClassMembersResponse, error) {
	pos := strings.ToLower(strings.TrimSpace(position))
	if !validSiswaIntiPositions[pos] {
		return nil, validationError("position", utils.FieldInvalidStatus, "position harus ketua_kelas, wakil_ketua, sekretaris_1, atau sekretaris_2")
	}
	if err := s.ensureWaliKelasOwner(actorID, classID); err != nil {
		return nil, err
	}

	now := s.now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txRoles := s.roles.WithTx(tx)
		siswaIntiRole, err := txRoles.FindByName(models.RoleSiswaInti)
		if err != nil {
			return utils.ErrInternal
		}

		var holders []models.Student
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Preload("User").
			Where("class_id = ? AND siswa_inti_position = ?", classID, pos).
			Find(&holders).Error; err != nil {
			return utils.ErrInternal
		}
		if len(holders) == 0 {
			return utils.ErrSiswaIntiSlotEmpty
		}

		for _, holder := range holders {
			if err := tx.Model(&models.Student{}).
				Where("id = ?", holder.ID).
				Updates(map[string]interface{}{
					"siswa_inti_position": nil,
					"updated_at":          now,
				}).Error; err != nil {
				return utils.ErrInternal
			}
			if err := tx.Exec("DELETE FROM user_roles WHERE user_id = ? AND role_id = ?", holder.UserID, siswaIntiRole.ID).Error; err != nil {
				return utils.ErrInternal
			}

			snapshot, err := marshalAuditSnapshot(map[string]interface{}{
				"class_id":        classID,
				"position":        pos,
				"student_id":      holder.ID,
				"revoked_user_id": holder.UserID,
			})
			if err != nil {
				return utils.ErrInternal
			}
			if err := s.audit.LogTx(ctx, tx, AuditEvent{
				ActorID:           actorID,
				TargetType:        TargetTypeClass,
				TargetID:          classID,
				TargetDescription: holder.User.Name,
				Action:            ActionSiswaIntiRevoked,
				EpicSource:        EpicSourceKelasWali,
				Snapshot:          snapshot,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	return s.GetMembers(ctx, actorID, []string{models.RoleWaliKelas}, classID)
}

// GetMembers mengembalikan daftar anggota kelas beserta posisi Siswa Inti
// (GET /classes/:id/members - F9.5).
func (s *HomeroomService) GetMembers(ctx context.Context, actorID int64, actorRoles []string, classID int64) (*dto.ClassMembersResponse, error) {
	classObj, err := s.classes.FindByID(classID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrClassNotFound
		}
		return nil, utils.ErrInternal
	}

	canViewSensitive := false
	allowed := false
	if hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum, models.RoleWakaKesiswaan) {
		allowed = true
		canViewSensitive = true
	} else if classObj.WaliKelasUserID != nil && *classObj.WaliKelasUserID == actorID {
		allowed = true
		canViewSensitive = true
	} else if hasAnyRole(actorRoles, models.RoleSiswa, models.RoleSiswaInti) {
		st, err := s.students.FindByUserID(actorID)
		if err == nil && st.ClassID != nil && *st.ClassID == classID {
			allowed = true
		}
	}
	if !allowed {
		return nil, utils.ErrForbidden.WithMessage("Anda tidak memiliki akses ke daftar anggota kelas ini")
	}

	students, err := s.students.ListByClassID(classID)
	if err != nil {
		return nil, utils.ErrInternal
	}

	members := make([]dto.ClassMemberItem, 0, len(students))
	for _, st := range students {
		item := dto.ClassMemberItem{
			StudentID:         st.ID,
			UserID:            st.UserID,
			Name:              st.User.Name,
			SiswaIntiPosition: st.SiswaIntiPosition,
			IsActive:          st.User.IsActive,
		}
		if canViewSensitive {
			emailCopy := st.User.Email
			nisnCopy := st.NISN
			item.Email = &emailCopy
			item.NISN = &nisnCopy
		}
		members = append(members, item)
	}

	var wk *dto.ClassWaliKelasSummary
	if classObj.WaliKelas != nil && classObj.WaliKelas.ID > 0 {
		wk = &dto.ClassWaliKelasSummary{
			ID:    classObj.WaliKelas.ID,
			Name:  classObj.WaliKelas.Name,
			Email: classObj.WaliKelas.Email,
		}
	}

	return &dto.ClassMembersResponse{
		ClassID:   classObj.ID,
		ClassName: classObj.Name,
		WaliKelas: wk,
		Members:   members,
	}, nil
}

func (s *HomeroomService) ensureWaliKelasOwner(actorID, classID int64) error {
	classObj, err := s.classes.FindByID(classID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return utils.ErrClassNotFound
		}
		return utils.ErrInternal
	}
	if classObj.WaliKelasUserID == nil || *classObj.WaliKelasUserID != actorID {
		return utils.ErrForbidden.WithMessage("Hanya Wali Kelas dari kelas ini yang dapat melakukan aksi ini")
	}
	if !classObj.IsActive {
		return utils.ErrClassInactive
	}
	return nil
}

func hasStaffRole(roles []models.Role) bool {
	for _, role := range roles {
		if role.Category == "staff" {
			return true
		}
	}
	return false
}
