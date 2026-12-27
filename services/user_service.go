package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/repositories"
	"e-absensi-backend/utils"
)

// validInactiveReasons adalah nilai enum yang diizinkan untuk input manual Admin (F2.4).
var validInactiveReasons = map[string]bool{
	"graduated":    true,
	"transferred":  true,
	"manual_admin": true,
}

// UserService menangani CRUD user dan role assignment Epic 2 Fase 3.
type UserService struct {
	db       *gorm.DB
	users    *repositories.UserRepository
	roles    *repositories.RoleRepository
	sessions *repositories.SessionRepository
	audit    AuditLogger
	now      func() time.Time
}

// NewUserService membuat UserService baru. audit boleh nil; service memakai
// logger no-op agar pemanggil lama tetap aman.
func NewUserService(db *gorm.DB, audit AuditLogger) *UserService {
	if audit == nil {
		audit = NewNoopAuditLogger()
	}
	return &UserService{
		db:       db,
		users:    repositories.NewUserRepository(db),
		roles:    repositories.NewRoleRepository(db),
		sessions: repositories.NewSessionRepository(db),
		audit:    audit,
		now:      time.Now,
	}
}

// List mengembalikan daftar user dengan pagination, pencarian, filter role, dan
// filter status. Seluruh user pada halaman membawa role masing-masing.
func (s *UserService) List(ctx context.Context, filter dto.UserListFilter) (*dto.UserListResponse, error) {
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.Limit < 1 {
		filter.Limit = 25
	}
	if filter.Limit > 100 {
		return nil, validationError("limit", utils.FieldInvalidLimit, "limit maksimal 100")
	}

	status := strings.ToLower(strings.TrimSpace(filter.Status))
	if status != "" && status != "active" && status != "inactive" {
		return nil, validationError("status", utils.FieldInvalidStatus, "status harus active atau inactive")
	}

	roles := normalizeRoleNames(filter.Roles)
	if len(roles) > 0 {
		found, err := s.roles.FindByNames(roles)
		if err != nil {
			return nil, utils.ErrInternal
		}
		if len(found) != len(roles) {
			return nil, validationError("role", utils.FieldRoleNotFound, "Ada role yang tidak dikenal")
		}
	}

	users, total, err := s.users.List(repositories.UserListParams{
		Page:            filter.Page,
		Limit:           filter.Limit,
		Q:               strings.TrimSpace(filter.Q),
		Roles:           roles,
		Status:          status,
		IncludeArchived: filter.IncludeArchived,
	})
	if err != nil {
		return nil, utils.ErrInternal
	}

	ids := make([]int64, 0, len(users))
	for _, user := range users {
		ids = append(ids, user.ID)
	}
	rolesByUser, err := s.users.GetRolesByUserIDs(ids)
	if err != nil {
		return nil, utils.ErrInternal
	}
	nisnByUser := s.loadStudentNISNs(ids)

	items := make([]dto.UserAdminResponse, 0, len(users))
	for _, user := range users {
		u := user
		if nisn, ok := nisnByUser[u.ID]; ok {
			u.NISN = &nisn
		}
		items = append(items, toUserAdminResponse(&u, rolesByUser[u.ID]))
	}

	totalPages := 0
	if total > 0 {
		totalPages = int((total + int64(filter.Limit) - 1) / int64(filter.Limit))
	}

	return &dto.UserListResponse{
		Items: items,
		Meta: dto.PaginationResponse{
			Page:       filter.Page,
			Limit:      filter.Limit,
			Total:      total,
			TotalPages: totalPages,
		},
	}, nil
}

// Get mengambil detail satu user beserta role-nya.
func (s *UserService) Get(ctx context.Context, userID int64) (*dto.UserAdminResponse, error) {
	user, err := s.users.FindByID(userID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, utils.ErrUserNotFound
		}
		return nil, utils.ErrInternal
	}
	roles, err := s.users.GetRoles(userID)
	if err != nil {
		return nil, utils.ErrInternal
	}
	if nisn, ok := s.loadStudentNISNs([]int64{userID})[userID]; ok {
		user.NISN = &nisn
	}
	resp := toUserAdminResponse(user, roles)
	resp.ScheduledCount, resp.HasHistory = s.loadUserSafetyMeta(ctx, userID)
	return &resp, nil
}

// Create membuat akun staf baru tanpa password/Google, lalu memberikan role
// assignable dalam satu transaksi.
func (s *UserService) Create(ctx context.Context, actorID int64, req dto.CreateUserRequest) (*dto.UserAdminResponse, error) {
	name := strings.TrimSpace(req.Name)
	if err := validateName(name); err != nil {
		return nil, err
	}
	email := normalizeEmail(req.Email)
	if err := validateEmail(email); err != nil {
		return nil, err
	}
	roles, err := s.requireAssignableRoles(req.Roles, true)
	if err != nil {
		return nil, err
	}

	if exists, err := s.users.ExistsByEmail(email); err != nil {
		return nil, utils.ErrInternal
	} else if exists {
		return nil, utils.ErrEmailAlreadyExists.WithField("email", utils.FieldEmailAlreadyExists, "Email sudah terdaftar")
	}

	user := &models.User{
		Name:     name,
		Email:    email,
		IsActive: true,
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txUsers := s.users.WithTx(tx)
		if err := txUsers.Create(user); err != nil {
			return err
		}
		roleIDs := make([]int16, 0, len(roles))
		for _, role := range roles {
			roleIDs = append(roleIDs, role.ID)
		}
		if err := txUsers.AssignRoles(user.ID, roleIDs); err != nil {
			return err
		}

		snapshot, err := auditUserSnapshot(user, roles)
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:  actorID,
			TargetID: user.ID,
			Action:   ActionAccountCreated,
			Snapshot: snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		if mapped := mapUserWriteError(err); mapped != nil {
			return nil, mapped
		}
		return nil, utils.ErrInternal
	}

	return s.Get(ctx, user.ID)
}

// SetStatus mengaktifkan/menonaktifkan user. Deaktivasi mencabut seluruh sesi
// dan tidak boleh menghabiskan Admin aktif terakhir.
func (s *UserService) SetStatus(ctx context.Context, actorID, targetID int64, req dto.UpdateUserStatusRequest) (*dto.UserAdminResponse, error) {
	if req.IsActive == nil {
		return nil, validationError("is_active", utils.FieldRequired, "is_active wajib diisi")
	}
	if actorID == targetID {
		return nil, utils.ErrSelfAction
	}

	reason := ""
	if req.DeactivationReason != nil {
		reason = strings.ToLower(strings.TrimSpace(*req.DeactivationReason))
	} else if req.InactiveReason != nil {
		reason = strings.ToLower(strings.TrimSpace(*req.InactiveReason))
	}
	if !*req.IsActive {
		if reason == "" {
			return nil, validationError("deactivation_reason", utils.FieldRequired, "deactivation_reason wajib diisi saat menonaktifkan akun")
		}
		if !validInactiveReasons[reason] {
			return nil, validationError("deactivation_reason", utils.FieldInvalidReason, "deactivation_reason harus graduated, transferred, atau manual_admin")
		}
	}

	now := s.now()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txUsers := s.users.WithTx(tx)

		admins, err := txUsers.LockAdminUsers()
		if err != nil {
			return utils.ErrInternal
		}
		user, err := txUsers.FindByIDForUpdate(targetID)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrUserNotFound
			}
			return utils.ErrInternal
		}
		roles, err := txUsers.GetRoles(targetID)
		if err != nil {
			return utils.ErrInternal
		}

		if *req.IsActive && user.IsActive {
			return utils.ErrAccountAlreadyActive
		}
		if !*req.IsActive && !user.IsActive {
			return utils.ErrAccountAlreadyInactive
		}
		if !*req.IsActive && reason == "graduated" && !isStudent(roles) {
			return validationError("inactive_reason", utils.FieldInvalidReason, "Alasan Lulus hanya untuk akun siswa")
		}
		if reason == "other" {
			reason = "manual_admin"
		}

		if *req.IsActive {
			if err := txUsers.UpdateStatus(targetID, map[string]interface{}{
				"is_active":             true,
				"deactivation_reason":   nil,
				"deactivated_at":        nil,
				"archived":              false,
				"archived_at":           nil,
				"failed_login_attempts": 0,
				"failed_login_at":       nil,
				"locked_until":          nil,
			}); err != nil {
				return utils.ErrInternal
			}

			// F2.4: Saat akun siswa diaktifkan kembali, reset students.class_unassigned_at = NOW() bila class_id IS NULL.
			if isStudent(roles) {
				if err := tx.WithContext(ctx).Exec(`
					UPDATE students
					SET class_unassigned_at = ?
					WHERE user_id = ? AND class_id IS NULL
				`, now, targetID).Error; err != nil {
					return utils.ErrInternal
				}
			}

			updated, err := txUsers.FindByID(targetID)
			if err != nil {
				return utils.ErrInternal
			}
			snapshot, err := auditUserSnapshot(updated, roles)
			if err != nil {
				return utils.ErrInternal
			}
			return s.audit.LogTx(ctx, tx, AuditEvent{
				ActorID:  actorID,
				TargetID: targetID,
				Action:   ActionAccountActivated,
				Snapshot: snapshot,
			})
		}

		if user.IsActive && hasRole(roles, models.RoleAdmin) && countActiveAdmins(admins) <= 1 {
			return utils.ErrLastAdmin
		}

		if err := txUsers.UpdateStatus(targetID, map[string]interface{}{
			"is_active":           false,
			"deactivation_reason": reason,
			"deactivated_at":      now,
			"archived":            false,
			"archived_at":         nil,
		}); err != nil {
			return utils.ErrInternal
		}
		if _, err := s.sessions.WithTx(tx).RevokeAllForUser(targetID, now); err != nil {
			return utils.ErrInternal
		}

		updated, err := txUsers.FindByID(targetID)
		if err != nil {
			return utils.ErrInternal
		}
		snapshot, err := auditUserSnapshot(updated, roles)
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:  actorID,
			TargetID: targetID,
			Action:   ActionAccountDeactivated,
			Snapshot: snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		return nil, utils.ErrInternal
	}

	return s.Get(ctx, targetID)
}

// ReplaceRoles mengganti role assignable user, mempertahankan role terkunci,
// serta menegakkan proteksi self-admin-removal dan last-admin.
func (s *UserService) ReplaceRoles(ctx context.Context, actorID, targetID int64, req dto.UpdateUserRolesRequest) (*dto.UserAdminResponse, error) {
	requestedRoles, err := s.requireAssignableRoles(req.Roles, false)
	if err != nil {
		return nil, err
	}
	requestedIDs := make([]int16, 0, len(requestedRoles))
	requestedHasAdmin := false
	for _, role := range requestedRoles {
		requestedIDs = append(requestedIDs, role.ID)
		if role.Name == models.RoleAdmin {
			requestedHasAdmin = true
		}
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txUsers := s.users.WithTx(tx)

		admins, err := txUsers.LockAdminUsers()
		if err != nil {
			return utils.ErrInternal
		}
		target, err := txUsers.FindByIDForUpdate(targetID)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrUserNotFound
			}
			return utils.ErrInternal
		}

		currentRoles, err := txUsers.GetRoles(targetID)
		if err != nil {
			return utils.ErrInternal
		}

		retainedRoles := make([]models.Role, 0, len(currentRoles))
		currentAssignable := make([]models.Role, 0, len(currentRoles))
		for _, role := range currentRoles {
			if role.IsAssignable {
				currentAssignable = append(currentAssignable, role)
				continue
			}
			retainedRoles = append(retainedRoles, role)
		}

		finalRoles := append(append([]models.Role(nil), retainedRoles...), requestedRoles...)
		if len(finalRoles) == 0 {
			return utils.ErrInvalidRoleCombination.WithMessage("Akun harus memiliki minimal satu role").WithField("roles", utils.FieldInvalidRoleCombination, "Akun harus memiliki minimal satu role")
		}
		if err := validateRoleCategory(finalRoles); err != nil {
			return err
		}

		targetHasAdmin := hasRole(currentRoles, models.RoleAdmin)
		if actorID == targetID && targetHasAdmin && !requestedHasAdmin {
			return utils.ErrSelfAction
		}
		if targetHasAdmin && !requestedHasAdmin && target.IsActive && countActiveAdmins(admins) <= 1 {
			return utils.ErrLastAdmin
		}

		added, removed := diffRoleNames(currentAssignable, requestedRoles)
		for _, rName := range removed {
			if rName == models.RoleGuruMapel {
				var activeSchedules int64
				today := s.now().In(jakartaLocation()).Format("2006-01-02")
				if err := tx.Table("schedules s").
					Joins("JOIN teachers t ON t.id = s.teacher_id").
					Joins("JOIN classes c ON c.id = s.class_id").
					Joins("JOIN academic_years ay ON ay.id = c.academic_year_id").
					Where("t.user_id = ? AND ay.is_active = true AND s.date >= ?", targetID, today).
					Count(&activeSchedules).Error; err != nil {
					return utils.ErrInternal
				}
				if activeSchedules > 0 {
					return utils.ErrRoleInUseActiveSchedule
				}
			}
		}

		if err := txUsers.DeleteAssignableRoles(targetID); err != nil {
			return utils.ErrInternal
		}
		// Role terkunci tidak pernah dihapus oleh DeleteAssignableRoles, jadi
		// cukup menambahkan role assignable yang diminta.
		if err := txUsers.AssignRoles(targetID, requestedIDs); err != nil {
			return utils.ErrInternal
		}
		snapshot, err := auditRolesSnapshot(target, currentRoles, finalRoles)
		if err != nil {
			return utils.ErrInternal
		}
		if len(removed) > 0 {
			if err := s.audit.LogTx(ctx, tx, AuditEvent{
				ActorID:  actorID,
				TargetID: targetID,
				Action:   ActionRoleRevoked,
				Snapshot: snapshot,
			}); err != nil {
				return err
			}
		}
		if len(added) > 0 {
			if err := s.audit.LogTx(ctx, tx, AuditEvent{
				ActorID:  actorID,
				TargetID: targetID,
				Action:   ActionRoleAssigned,
				Snapshot: snapshot,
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

	return s.Get(ctx, targetID)
}

// Update memperbarui name/email dengan optimistic locking opsional updated_at.
// Akun siswa tidak boleh diubah lewat endpoint ini.
func (s *UserService) Update(ctx context.Context, actorID, targetID int64, req dto.UpdateUserRequest) (*dto.UserAdminResponse, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txUsers := s.users.WithTx(tx)

		user, err := txUsers.FindByIDForUpdate(targetID)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrUserNotFound
			}
			return utils.ErrInternal
		}
		roles, err := txUsers.GetRoles(targetID)
		if err != nil {
			return utils.ErrInternal
		}
		if isStudent(roles) {
			return utils.ErrAccountTypeNotEditable.WithField("id", utils.FieldAccountTypeNotEditable, "Data akun siswa dikelola di Data Master Siswa")
		}

		if req.UpdatedAt != nil && !sameTimestamp(*req.UpdatedAt, user.UpdatedAt) {
			return utils.ErrStaleData
		}

		before := auditUserSnapshotData(user, roles)
		updates := make(map[string]interface{})
		if req.Name != nil {
			name := strings.TrimSpace(*req.Name)
			if err := validateName(name); err != nil {
				return err
			}
			if name != user.Name {
				updates["name"] = name
			}
		}
		if req.Email != nil {
			email := normalizeEmail(*req.Email)
			if err := validateEmail(email); err != nil {
				return err
			}
			if email != user.Email {
				exists, err := txUsers.ExistsByEmail(email)
				if err != nil {
					return utils.ErrInternal
				}
				if exists {
					return utils.ErrEmailAlreadyExists.WithField("email", utils.FieldEmailAlreadyExists, "Email sudah terdaftar")
				}
				updates["email"] = email
				// Email berubah -> identitas Google lama tidak lagi valid.
				updates["google_id"] = nil
			}
		}
		if len(updates) == 0 {
			// Simpan tanpa perubahan dianggap sukses dan tidak membuat event log.
			return nil
		}
		updates["updated_at"] = s.now()

		rows, err := txUsers.UpdateProfile(targetID, user.UpdatedAt, updates)
		if err != nil {
			return err
		}
		if rows == 0 {
			return utils.ErrStaleData
		}

		updated, err := txUsers.FindByID(targetID)
		if err != nil {
			return utils.ErrInternal
		}
		after := auditUserSnapshotData(updated, roles)
		snapshot, err := auditUserUpdateSnapshot(before, after)
		if err != nil {
			return utils.ErrInternal
		}
		return s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:  actorID,
			TargetID: targetID,
			Action:   ActionAccountUpdated,
			Snapshot: snapshot,
		})
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return nil, appErr
		}
		if mapped := mapUserWriteError(err); mapped != nil {
			return nil, mapped
		}
		return nil, utils.ErrInternal
	}

	return s.Get(ctx, targetID)
}

// Delete menghapus akun staf. Akun siswa, akun sendiri, dan Admin terakhir
// dilindungi. Riwayat relasi FK ON DELETE RESTRICT dipetakan ke 409.
func (s *UserService) Delete(ctx context.Context, actorID, targetID int64) error {
	if actorID == targetID {
		return utils.ErrSelfAction
	}

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txUsers := s.users.WithTx(tx)

		admins, err := txUsers.LockAdminUsers()
		if err != nil {
			return utils.ErrInternal
		}
		target, err := txUsers.FindByIDForUpdate(targetID)
		if err != nil {
			if errors.Is(err, repositories.ErrNotFound) {
				return utils.ErrUserNotFound
			}
			return utils.ErrInternal
		}

		roles, err := txUsers.GetRoles(targetID)
		if err != nil {
			return utils.ErrInternal
		}
		if isStudent(roles) {
			return utils.ErrAccountTypeNotEditable.WithMessage("Akun siswa tidak dapat dihapus lewat manajemen akun").WithField("id", utils.FieldAccountTypeNotEditable, "Akun siswa tidak dapat dihapus lewat manajemen akun")
		}
		if target.IsActive && hasRole(roles, models.RoleAdmin) && countActiveAdmins(admins) <= 1 {
			return utils.ErrLastAdmin
		}

		snapshot, err := auditUserSnapshot(target, roles)
		if err != nil {
			return utils.ErrInternal
		}
		if err := s.audit.LogTx(ctx, tx, AuditEvent{
			ActorID:  actorID,
			TargetID: targetID,
			Action:   ActionAccountDeleted,
			Snapshot: snapshot,
		}); err != nil {
			return err
		}

		// Bersihkan profil guru jika tidak memiliki riwayat jadwal/jurnal/kehadiran (F2.6/F3.2).
		if err := tx.Exec("DELETE FROM teacher_subjects WHERE teacher_id IN (SELECT id FROM teachers WHERE user_id = ?)", targetID).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM teachers WHERE user_id = ?", targetID).Error; err != nil {
			return err
		}

		rows, err := txUsers.Delete(targetID)
		if err != nil {
			return err
		}
		if rows == 0 {
			return utils.ErrUserNotFound
		}
		return nil
	})
	if err != nil {
		if appErr := asAppError(err); appErr != nil {
			return appErr
		}
		if isForeignKeyViolation(err) {
			return utils.ErrAccountHasHistory
		}
		return utils.ErrInternal
	}
	return nil
}

// requireAssignableRoles menormalisasi nama role, memastikan semuanya ada dan
// is_assignable=true. requireOne dipakai POST /users.
func (s *UserService) requireAssignableRoles(names []string, requireOne bool) ([]models.Role, error) {
	normalized := normalizeRoleNames(names)
	if len(normalized) == 0 {
		if requireOne {
			return nil, utils.ErrInvalidRoleCombination.WithMessage("Akun harus memiliki minimal satu role").WithField("roles", utils.FieldInvalidRoleCombination, "Akun harus memiliki minimal satu role")
		}
		return []models.Role{}, nil
	}

	roles, err := s.roles.FindByNames(normalized)
	if err != nil {
		return nil, utils.ErrInternal
	}
	if len(roles) != len(normalized) {
		return nil, validationError("roles", utils.FieldRoleNotFound, "Ada role yang tidak dikenal")
	}
	for _, role := range roles {
		if !role.IsAssignable {
			return nil, utils.ErrRoleNotAssignable.WithField("roles", utils.FieldRoleNotAssignable, "Role "+role.Name+" tidak dapat diberikan lewat endpoint ini")
		}
	}
	return roles, nil
}

// normalizeRoleNames trim, lowercase, dan membuang duplikat dengan urutan stabil.
func normalizeRoleNames(names []string) []string {
	seen := make(map[string]bool, len(names))
	result := make([]string, 0, len(names))
	for _, name := range names {
		value := strings.ToLower(strings.TrimSpace(name))
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

// normalizeEmail menormalkan email ke lowercase tanpa spasi tepi.
func normalizeEmail(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// validateName memvalidasi nama setelah trim.
func validateName(name string) error {
	if name == "" {
		return validationError("name", utils.FieldRequired, "name wajib diisi")
	}
	count := len([]rune(name))
	if count < 2 {
		return validationError("name", utils.FieldTooShort, "name minimal 2 karakter")
	}
	if count > 150 {
		return validationError("name", utils.FieldTooLong, "name maksimal 150 karakter")
	}
	return nil
}

// validateEmail memvalidasi email setelah normalisasi.
func validateEmail(email string) error {
	if email == "" {
		return validationError("email", utils.FieldRequired, "email wajib diisi")
	}
	if len(email) > 255 {
		return validationError("email", utils.FieldTooLong, "email maksimal 255 karakter")
	}
	if !utils.IsValidEmail(email) {
		return validationError("email", utils.FieldInvalidEmail, "email harus berupa email yang valid")
	}
	return nil
}

// validationError membuat error 422 dengan satu detail field.
func validationError(field, code, message string) *utils.AppError {
	return utils.NewValidationError([]utils.FieldError{{
		Field:   field,
		Code:    code,
		Message: message,
	}})
}

// asAppError mengambil *AppError dari error berlapis.
func asAppError(err error) *utils.AppError {
	var appErr *utils.AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return nil
}

// mapUserWriteError memetakan unique violation PostgreSQL ke 409 yang ramah.
func mapUserWriteError(err error) *utils.AppError {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return nil
	}
	switch pgErr.ConstraintName {
	case "uq_users_email_lower":
		return utils.ErrEmailAlreadyExists.WithField("email", utils.FieldEmailAlreadyExists, "Email sudah terdaftar")
	default:
		return utils.ErrConflict.WithMessage("Email sudah terdaftar")
	}
}

// isForeignKeyViolation memetakan FK saat delete ke ACCOUNT_HAS_HISTORY.
// PostgreSQL memakai 23503 untuk foreign_key_violation dan 23001 untuk
// restrict_violation (hasil ON DELETE RESTRICT).
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "23001")
}

// hasRole memeriksa keberadaan role berdasarkan nama.
func hasRole(roles []models.Role, name string) bool {
	for _, role := range roles {
		if role.Name == name {
			return true
		}
	}
	return false
}

// isStudent menganggap akun siswa bila punya role berkategori student.
func isStudent(roles []models.Role) bool {
	for _, role := range roles {
		if role.Category == "student" || role.Name == models.RoleSiswa || role.Name == models.RoleSiswaInti {
			return true
		}
	}
	return false
}

// validateRoleCategory menerapkan aturan kombinasi role PRD Bagian 2.C:
// staf dan siswa tidak boleh dicampur, dan siswa_inti membutuhkan siswa.
func validateRoleCategory(roles []models.Role) error {
	hasStaff := false
	hasStudent := false
	hasSiswa := false
	hasSiswaInti := false
	for _, role := range roles {
		switch role.Category {
		case "staff":
			hasStaff = true
		case "student":
			hasStudent = true
		}
		switch role.Name {
		case models.RoleSiswa:
			hasSiswa = true
		case models.RoleSiswaInti:
			hasSiswaInti = true
		}
	}
	if hasStaff && hasStudent {
		return utils.ErrInvalidRoleCombination.WithField("roles", utils.FieldInvalidRoleCombination, "Role staf dan siswa tidak boleh dicampur")
	}
	if hasSiswaInti && !hasSiswa {
		return utils.ErrInvalidRoleCombination.WithField("roles", utils.FieldInvalidRoleCombination, "Role siswa_inti hanya boleh diberikan bersama role siswa")
	}
	return nil
}

// roleNameList mengembalikan nama role sesuai urutan input.
func roleNameList(roles []models.Role) []string {
	names := make([]string, 0, len(roles))
	for _, role := range roles {
		names = append(names, role.Name)
	}
	return names
}

// diffRoleNames menghitung role yang ditambahkan/dicabut, berdasarkan nama.
func diffRoleNames(before, after []models.Role) (added, removed []string) {
	beforeSet := make(map[string]bool, len(before))
	afterSet := make(map[string]bool, len(after))
	for _, role := range before {
		beforeSet[role.Name] = true
	}
	for _, role := range after {
		afterSet[role.Name] = true
	}
	for _, role := range after {
		if !beforeSet[role.Name] {
			added = append(added, role.Name)
		}
	}
	for _, role := range before {
		if !afterSet[role.Name] {
			removed = append(removed, role.Name)
		}
	}
	return added, removed
}

// sameTimestamp membandingkan dua timestamp pada presisi mikrodetik (presisi
// timestamptz PostgreSQL) untuk optimistic locking.
func sameTimestamp(a, b time.Time) bool {
	return a.UTC().Truncate(time.Microsecond).Equal(b.UTC().Truncate(time.Microsecond))
}

// countActiveAdmins menghitung Admin aktif dari baris yang sudah dikunci.
func countActiveAdmins(admins []repositories.AdminLock) int {
	count := 0
	for _, admin := range admins {
		if admin.IsActive {
			count++
		}
	}
	return count
}

// toUserAdminResponse memetakan model ke DTO admin yang tidak membocorkan
// password_hash/google_id.
func (s *UserService) loadUserSafetyMeta(ctx context.Context, userID int64) (int64, bool) {
	var scheduledCount int64
	today := s.now().In(jakartaLocation()).Format("2006-01-02")
	_ = s.db.WithContext(ctx).Table("schedules sc").
		Joins("JOIN teachers t ON t.id = sc.teacher_id").
		Joins("JOIN classes c ON c.id = sc.class_id").
		Joins("JOIN academic_years ay ON ay.id = c.academic_year_id").
		Where("t.user_id = ? AND ay.is_active = true AND sc.date >= ?", userID, today).
		Count(&scheduledCount).Error

	var hasHistory bool
	var hist int64
	_ = s.db.WithContext(ctx).Raw(`
		SELECT CASE WHEN
			EXISTS (SELECT 1 FROM schedules sc JOIN teachers t ON t.id = sc.teacher_id WHERE t.user_id = ?)
			OR EXISTS (SELECT 1 FROM teacher_attendances ta JOIN teachers t ON t.id = ta.confirmed_teacher_id WHERE t.user_id = ?)
			OR EXISTS (SELECT 1 FROM teaching_journals tj JOIN teachers t ON t.id = tj.filled_by_teacher_id WHERE t.user_id = ?)
			OR EXISTS (SELECT 1 FROM student_attendances sa WHERE sa.created_by = ? OR sa.updated_by = ?)
			OR EXISTS (SELECT 1 FROM activity_attendances aa WHERE aa.recorded_by = ?)
			OR EXISTS (SELECT 1 FROM permission_letters pl WHERE pl.uploaded_by = ?)
			OR EXISTS (SELECT 1 FROM classes c WHERE c.wali_kelas_user_id = ?)
		THEN 1 ELSE 0 END
	`, userID, userID, userID, userID, userID, userID, userID, userID).Scan(&hist).Error
	hasHistory = hist > 0
	return scheduledCount, hasHistory
}

func (s *UserService) loadStudentNISNs(userIDs []int64) map[int64]string {
	out := make(map[int64]string)
	if len(userIDs) == 0 {
		return out
	}
	var rows []struct {
		UserID int64  `gorm:"column:user_id"`
		NISN   string `gorm:"column:nisn"`
	}
	if err := s.db.Table("students").Select("user_id, nisn").Where("user_id IN ?", userIDs).Scan(&rows).Error; err == nil {
		for _, r := range rows {
			out[r.UserID] = r.NISN
		}
	}
	return out
}

func toUserAdminResponse(user *models.User, roles []models.Role) dto.UserAdminResponse {
	roleItems := make([]dto.UserRoleSummary, 0, len(roles))
	for _, role := range roles {
		roleItems = append(roleItems, dto.UserRoleSummary{
			ID:           role.ID,
			Name:         role.Name,
			Label:        role.Label,
			Category:     role.Category,
			IsAssignable: role.IsAssignable,
			Description:  role.Description,
		})
	}
	return dto.UserAdminResponse{
		ID:                 user.ID,
		Name:               user.Name,
		Email:              user.Email,
		NISN:               user.NISN,
		AvatarURL:          user.AvatarURL,
		IsActive:           user.IsActive,
		InactiveReason:     user.InactiveReason,
		DeactivationReason: user.InactiveReason,
		DeactivatedAt:      user.DeactivatedAt,
		Archived:           user.Archived,
		ArchivedAt:         user.ArchivedAt,
		CreatedAt:          user.CreatedAt,
		UpdatedAt:          user.UpdatedAt,
		Roles:              roleItems,
	}
}
