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
	ActivityName       string
	Status             string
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
		Preload("Schedule.Class").
		Preload("Schedule.Subject").
		Preload("Schedule.Teacher.User").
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

// FindByScheduleID mengambil seluruh baris absensi kegiatan untuk satu schedule_id.
func (r *ActivityAttendanceRepository) FindByScheduleID(scheduleID int64) ([]models.ActivityAttendance, error) {
	var items []models.ActivityAttendance
	err := r.baseQuery().
		Where("schedule_id = ?", scheduleID).
		Order("student_id ASC").
		Find(&items).Error
	if err != nil {
		return nil, err
	}
	return items, nil
}

// HasRecordsForSchedule memeriksa apakah sudah ada baris absensi kegiatan untuk schedule_id.
func (r *ActivityAttendanceRepository) HasRecordsForSchedule(scheduleID int64) (bool, error) {
	var count int64
	err := r.db.Model(&models.ActivityAttendance{}).
		Where("schedule_id = ?", scheduleID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// Upsert menyimpan atau memperbarui absensi kegiatan untuk pasangan (schedule_id, student_id).
func (r *ActivityAttendanceRepository) Upsert(rec *models.ActivityAttendance) error {
	return r.db.Exec(`
		INSERT INTO activity_attendances (schedule_id, student_id, status, note, source, recorded_by_user_id, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (schedule_id, student_id)
		DO UPDATE SET
			status = EXCLUDED.status,
			note = EXCLUDED.note,
			source = EXCLUDED.source,
			recorded_by_user_id = EXCLUDED.recorded_by_user_id,
			updated_at = EXCLUDED.updated_at
	`, rec.ScheduleID, rec.StudentID, rec.Status, rec.Note, rec.Source, rec.RecordedByUserID, rec.UpdatedAt).Error
}

// Update memperbarui absensi kegiatan dengan optimistic locking pada updated_at (F8.4).
func (r *ActivityAttendanceRepository) Update(id int64, expectedUpdatedAt time.Time, updates map[string]interface{}) (int64, error) {
	res := r.db.Model(&models.ActivityAttendance{}).
		Where("id = ? AND updated_at = ?", id, expectedUpdatedAt).
		Updates(updates)
	return res.RowsAffected, res.Error
}

// FindActivitySchedulesByClassAndDate mencari seluruh jadwal bertipe 'kegiatan'
// pada kelas dan tanggal tertentu (F8.3).
func (r *ActivityAttendanceRepository) FindActivitySchedulesByClassAndDate(classID int64, date time.Time) ([]models.Schedule, error) {
	var items []models.Schedule
	err := r.db.
		Where("class_id = ? AND schedule_date = ?::date AND schedule_type = ?",
			classID, date.Format("2006-01-02"), models.ScheduleTypeActivity).
		Order("start_time ASC, id ASC").
		Find(&items).Error
	if err != nil {
		return nil, err
	}
	return items, nil
}

// FindActiveStudentsByClassID mengambil siswa yang user-nya aktif (is_active = true
// dan archived_at IS NULL) pada kelas tertentu (F8.1 & F8.2).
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

func (r *ActivityAttendanceRepository) applyListFilters(db *gorm.DB, params ActivityAttendanceListParams) *gorm.DB {
	query := db.Model(&models.ActivityAttendance{}).
		Joins("JOIN schedules ON schedules.id = activity_attendances.schedule_id")

	if params.DenyAll {
		return query.Where("1 = 0")
	}
	if !params.DateFrom.IsZero() {
		query = query.Where("schedules.schedule_date >= ?", params.DateFrom.Format("2006-01-02"))
	}
	if !params.DateTo.IsZero() {
		query = query.Where("schedules.schedule_date <= ?", params.DateTo.Format("2006-01-02"))
	}
	if len(params.RestrictToClassIDs) > 0 {
		query = query.Where("schedules.class_id IN ?", params.RestrictToClassIDs)
	}
	if params.ClassID != nil {
		query = query.Where("schedules.class_id = ?", *params.ClassID)
	}
	if name := strings.TrimSpace(params.ActivityName); name != "" {
		like := "%" + utils.EscapeLike(name) + "%"
		query = query.Where(`schedules.activity_name ILIKE ? ESCAPE '\'`, like)
	}
	if st := strings.TrimSpace(params.Status); st != "" {
		query = query.Where("activity_attendances.status = ?", st)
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
		Order("schedules.schedule_date DESC, schedules.start_time ASC, activity_attendances.id DESC").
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
		Order("schedules.schedule_date ASC, schedules.start_time ASC, activity_attendances.student_id ASC").
		Find(&items).Error
	if err != nil {
		return nil, err
	}
	return items, nil
}
