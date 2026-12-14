package repositories

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"e-absensi-backend/models"
	"e-absensi-backend/utils"
)

// ActivityAttendanceListParams adalah parameter query tervalidasi untuk daftar
// dan export absensi kegiatan sekolah (F8.4 & F8.5).
type ActivityAttendanceListParams struct {
	Page               int
	Limit              int
	DateFrom           time.Time
	DateTo             time.Time
	ClassID            *int64
	ActivityID         *int64
	ActivityName       string
	Status             string
	Source             string
	RestrictToClassIDs []int64
	DenyAll            bool
}

// ActivityAttendanceRepository mengelola query tabel activity_attendances (Epic 8).
type ActivityAttendanceRepository struct {
	db *gorm.DB
}

// NewActivityAttendanceRepository membuat instance ActivityAttendanceRepository.
func NewActivityAttendanceRepository(db *gorm.DB) *ActivityAttendanceRepository {
	return &ActivityAttendanceRepository{db: db}
}

// WithTx mengembalikan salinan repository yang terikat ke transaksi tx.
func (r *ActivityAttendanceRepository) WithTx(tx *gorm.DB) *ActivityAttendanceRepository {
	return &ActivityAttendanceRepository{db: tx}
}

func (r *ActivityAttendanceRepository) baseQuery() *gorm.DB {
	return r.db.
		Preload("SchoolActivity").
		Preload("Class").
		Preload("Student.User").
		Preload("RecordedByUser")
}

// FindByID mengambil satu baris absensi kegiatan berdasarkan ID.
func (r *ActivityAttendanceRepository) FindByID(id int64) (*models.ActivityAttendance, error) {
	var rec models.ActivityAttendance
	err := r.baseQuery().First(&rec, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// FindByIDForUpdate mengunci baris absensi kegiatan dengan SELECT ... FOR UPDATE.
func (r *ActivityAttendanceRepository) FindByIDForUpdate(id int64) (*models.ActivityAttendance, error) {
	var rec models.ActivityAttendance
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&rec, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// FindByActivityClass mengambil seluruh baris absensi untuk satu kegiatan dan kelas.
func (r *ActivityAttendanceRepository) FindByActivityClass(activityID, classID int64) ([]models.ActivityAttendance, error) {
	var items []models.ActivityAttendance
	err := r.baseQuery().
		Where("school_activity_id = ? AND class_id = ?", activityID, classID).
		Order("student_id ASC").
		Find(&items).Error
	if err != nil {
		return nil, err
	}
	return items, nil
}

// FindByActivityClassStudent mengambil satu baris berdasarkan unique key.
func (r *ActivityAttendanceRepository) FindByActivityClassStudent(activityID, classID, studentID int64) (*models.ActivityAttendance, error) {
	var rec models.ActivityAttendance
	err := r.db.
		Where("school_activity_id = ? AND class_id = ? AND student_id = ?", activityID, classID, studentID).
		First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// FindByActivityClassStudentForUpdate mengunci baris berdasarkan unique key.
func (r *ActivityAttendanceRepository) FindByActivityClassStudentForUpdate(activityID, classID, studentID int64) (*models.ActivityAttendance, error) {
	var rec models.ActivityAttendance
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("school_activity_id = ? AND class_id = ? AND student_id = ?", activityID, classID, studentID).
		First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// HasRecordsForActivityClass memeriksa apakah sudah ada baris absensi untuk kegiatan/kelas.
func (r *ActivityAttendanceRepository) HasRecordsForActivityClass(activityID, classID int64) (bool, error) {
	var count int64
	err := r.db.Model(&models.ActivityAttendance{}).
		Where("school_activity_id = ? AND class_id = ?", activityID, classID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// CountFilledByActivityClass menghitung baris absensi tersimpan untuk kegiatan/kelas.
func (r *ActivityAttendanceRepository) CountFilledByActivityClass(activityID, classID int64) (int64, error) {
	var count int64
	err := r.db.Model(&models.ActivityAttendance{}).
		Where("school_activity_id = ? AND class_id = ?", activityID, classID).
		Count(&count).Error
	return count, err
}

// Create menyimpan satu baris absensi kegiatan.
func (r *ActivityAttendanceRepository) Create(rec *models.ActivityAttendance) error {
	return r.db.Omit(clause.Associations).Create(rec).Error
}

// Update memperbarui absensi kegiatan dengan optimistic locking pada updated_at (F8.4).
func (r *ActivityAttendanceRepository) Update(id int64, expectedUpdatedAt time.Time, updates map[string]interface{}) (int64, error) {
	res := r.db.Model(&models.ActivityAttendance{}).
		Where("id = ? AND updated_at = ?", id, expectedUpdatedAt).
		Updates(updates)
	return res.RowsAffected, res.Error
}

// UpsertAutoFromLeave menyimpan hasil auto-sinkron izin/sakit (F8.3).
// Saat ditolak (alpha), baris yang sudah berstatus hadir tidak ditimpa.
func (r *ActivityAttendanceRepository) UpsertAutoFromLeave(rec *models.ActivityAttendance) error {
	return r.db.Exec(`
		INSERT INTO activity_attendances
			(school_activity_id, class_id, student_id, status, note, source, recorded_by, correction_reason, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?)
		ON CONFLICT (school_activity_id, class_id, student_id)
		DO UPDATE SET
			status = EXCLUDED.status,
			note = EXCLUDED.note,
			source = EXCLUDED.source,
			recorded_by = EXCLUDED.recorded_by,
			correction_reason = NULL,
			updated_at = EXCLUDED.updated_at
		WHERE EXCLUDED.status IN ('izin', 'sakit') OR activity_attendances.status <> 'hadir'
	`, rec.SchoolActivityID, rec.ClassID, rec.StudentID, rec.Status, rec.Note, rec.Source, rec.RecordedBy, rec.UpdatedAt).Error
}

// IsClassPartOfActivity memeriksa pasangan kegiatan-kelas pada pivot.
func (r *ActivityAttendanceRepository) IsClassPartOfActivity(activityID, classID int64) (bool, error) {
	var count int64
	err := r.db.Model(&models.SchoolActivityClass{}).
		Where("school_activity_id = ? AND class_id = ?", activityID, classID).
		Count(&count).Error
	return count > 0, err
}

// FindActivitiesForClass mengambil kegiatan yang terdaftar untuk satu kelas.
func (r *ActivityAttendanceRepository) FindActivitiesForClass(classID int64, dateFrom, dateTo *time.Time) ([]models.SchoolActivity, error) {
	query := r.db.Model(&models.SchoolActivity{}).
		Joins("JOIN school_activity_classes sac ON sac.school_activity_id = school_activities.id").
		Where("sac.class_id = ?", classID)
	if dateFrom != nil {
		query = query.Where("school_activities.date >= ?", dateFrom.Format("2006-01-02"))
	}
	if dateTo != nil {
		query = query.Where("school_activities.date <= ?", dateTo.Format("2006-01-02"))
	}
	var items []models.SchoolActivity
	err := query.Order("school_activities.date DESC, school_activities.start_time ASC, school_activities.id ASC").Find(&items).Error
	return items, err
}

// FindActivitiesForClassAndDate mengambil kegiatan kelas pada satu tanggal (F8.3).
func (r *ActivityAttendanceRepository) FindActivitiesForClassAndDate(classID int64, date time.Time) ([]models.SchoolActivity, error) {
	var items []models.SchoolActivity
	err := r.db.Model(&models.SchoolActivity{}).
		Joins("JOIN school_activity_classes sac ON sac.school_activity_id = school_activities.id").
		Where("sac.class_id = ? AND school_activities.date = ?::date", classID, date.Format("2006-01-02")).
		Order("school_activities.start_time ASC, school_activities.id ASC").
		Find(&items).Error
	return items, err
}

// FindActiveStudentsByClassID mengambil siswa aktif pada kelas tertentu.
func (r *ActivityAttendanceRepository) FindActiveStudentsByClassID(classID int64) ([]models.Student, error) {
	var students []models.Student
	err := r.db.Model(&models.Student{}).
		Select("students.*").
		Joins("JOIN users u ON u.id = students.user_id").
		Preload("User").
		Where("students.class_id = ? AND u.is_active = true AND u.archived_at IS NULL", classID).
		Order("u.name ASC, students.id ASC").
		Find(&students).Error
	return students, err
}

// CountActiveStudentsByClassID menghitung siswa aktif pada kelas tertentu.
func (r *ActivityAttendanceRepository) CountActiveStudentsByClassID(classID int64) (int64, error) {
	var count int64
	err := r.db.Model(&models.Student{}).
		Joins("JOIN users u ON u.id = students.user_id").
		Where("students.class_id = ? AND u.is_active = true AND u.archived_at IS NULL", classID).
		Count(&count).Error
	return count, err
}

// FindWaliKelasUserID mengambil user Wali Kelas aktif untuk satu kelas.
func (r *ActivityAttendanceRepository) FindWaliKelasUserID(classID int64) (*int64, error) {
	var userID *int64
	err := r.db.Model(&models.Class{}).
		Where("id = ?", classID).
		Pluck("wali_kelas_user_id", &userID).Error
	return userID, err
}

func (r *ActivityAttendanceRepository) applyListFilters(db *gorm.DB, params ActivityAttendanceListParams) *gorm.DB {
	query := db.Model(&models.ActivityAttendance{}).
		Joins("JOIN school_activities sa ON sa.id = activity_attendances.school_activity_id")

	if params.DenyAll {
		return query.Where("1 = 0")
	}
	if !params.DateFrom.IsZero() {
		query = query.Where("sa.date >= ?", params.DateFrom.Format("2006-01-02"))
	}
	if !params.DateTo.IsZero() {
		query = query.Where("sa.date <= ?", params.DateTo.Format("2006-01-02"))
	}
	if len(params.RestrictToClassIDs) > 0 {
		query = query.Where("activity_attendances.class_id IN ?", params.RestrictToClassIDs)
	}
	if params.ClassID != nil {
		query = query.Where("activity_attendances.class_id = ?", *params.ClassID)
	}
	if params.ActivityID != nil {
		query = query.Where("activity_attendances.school_activity_id = ?", *params.ActivityID)
	}
	if name := strings.TrimSpace(params.ActivityName); name != "" {
		like := "%" + utils.EscapeLike(name) + "%"
		query = query.Where(`sa.name ILIKE ? ESCAPE '\'`, like)
	}
	if st := strings.TrimSpace(params.Status); st != "" {
		query = query.Where("activity_attendances.status = ?", st)
	}
	if src := strings.TrimSpace(params.Source); src != "" {
		query = query.Where("activity_attendances.source = ?", src)
	}
	return query
}

// List mengambil daftar absensi kegiatan berhalaman sesuai filter & scoping (F8.4).
func (r *ActivityAttendanceRepository) List(params ActivityAttendanceListParams) ([]models.ActivityAttendance, int64, error) {
	var total int64
	if err := r.applyListFilters(r.db, params).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var items []models.ActivityAttendance
	offset := (params.Page - 1) * params.Limit
	err := r.applyListFilters(r.baseQuery().Select("activity_attendances.*"), params).
		Order("sa.date DESC, sa.start_time ASC, activity_attendances.id DESC").
		Offset(offset).
		Limit(params.Limit).
		Find(&items).Error
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// ListAllForExport mengambil seluruh baris absensi kegiatan sesuai filter untuk export Excel (F8.5).
func (r *ActivityAttendanceRepository) ListAllForExport(params ActivityAttendanceListParams) ([]models.ActivityAttendance, error) {
	var items []models.ActivityAttendance
	err := r.applyListFilters(r.baseQuery().Select("activity_attendances.*"), params).
		Order("sa.date ASC, sa.start_time ASC, activity_attendances.class_id ASC, activity_attendances.student_id ASC").
		Find(&items).Error
	if err != nil {
		return nil, err
	}
	return items, nil
}
