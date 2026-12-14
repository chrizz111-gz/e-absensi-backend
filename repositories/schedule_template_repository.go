package repositories

import (
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"e-absensi-backend/models"
	"e-absensi-backend/utils"
)

// ScheduleTemplateListParams adalah parameter query pola jadwal mingguan.
type ScheduleTemplateListParams struct {
	Page           int
	Limit          int
	AcademicYearID *int64
	Semester       *int16
	ClassID        *int64
	TeacherID      *int64
	DayOfWeek      *int16
	IsActive       *bool
	Q              string
}

// ScheduleTemplateRepository menangani query tabel schedule_templates.
type ScheduleTemplateRepository struct {
	db *gorm.DB
}

// NewScheduleTemplateRepository membuat repository pola jadwal mingguan.
func NewScheduleTemplateRepository(db *gorm.DB) *ScheduleTemplateRepository {
	return &ScheduleTemplateRepository{db: db}
}

// WithTx mengembalikan repository yang terikat pada transaksi tertentu.
func (r *ScheduleTemplateRepository) WithTx(tx *gorm.DB) *ScheduleTemplateRepository {
	return &ScheduleTemplateRepository{db: tx}
}

// FindByID mengambil pola berdasarkan primary key beserta relasinya.
func (r *ScheduleTemplateRepository) FindByID(id int64) (*models.ScheduleTemplate, error) {
	var item models.ScheduleTemplate
	err := r.db.
		Preload("AcademicYear").
		Preload("Class").
		Preload("Subject").
		Preload("Teacher.User").
		First(&item, "id = ?", id).Error
	if err != nil {
		return nil, translate(err)
	}
	return &item, nil
}

// FindByIDForUpdate mengunci pola sampai transaksi selesai.
func (r *ScheduleTemplateRepository) FindByIDForUpdate(id int64) (*models.ScheduleTemplate, error) {
	var item models.ScheduleTemplate
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&item, "id = ?", id).Error
	if err != nil {
		return nil, translate(err)
	}
	return &item, nil
}

// FindBySlot mencari pola berdasarkan kunci unik class/day/start.
func (r *ScheduleTemplateRepository) FindBySlot(classID int64, dayOfWeek int16, startTime string) (*models.ScheduleTemplate, error) {
	var item models.ScheduleTemplate
	err := r.db.
		Where("class_id = ? AND day_of_week = ? AND start_time = ?::time", classID, dayOfWeek, startTime).
		First(&item).Error
	if err != nil {
		return nil, translate(err)
	}
	return &item, nil
}

// HasConflict memeriksa bentrok kelas atau guru pada hari dan rentang jam yang
// beririsan dalam tahun ajaran/semester yang sama.
func (r *ScheduleTemplateRepository) HasConflict(
	academicYearID int64,
	semester int16,
	classID int64,
	teacherID int64,
	dayOfWeek int16,
	startTime string,
	endTime string,
	excludeID int64,
) (bool, error) {
	var count int64
	query := r.db.Model(&models.ScheduleTemplate{}).
		Where("academic_year_id = ? AND semester = ? AND day_of_week = ?", academicYearID, semester, dayOfWeek).
		Where("(class_id = ? OR teacher_id = ?)", classID, teacherID).
		Where("start_time < ?::time AND end_time > ?::time", endTime, startTime)
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	err := query.Count(&count).Error
	return count > 0, err
}

// Create menyimpan pola jadwal baru.
func (r *ScheduleTemplateRepository) Create(item *models.ScheduleTemplate) error {
	return r.db.Omit(clause.Associations).Create(item).Error
}

// Update menerapkan perubahan dengan optimistic locking updated_at.
func (r *ScheduleTemplateRepository) Update(id int64, expectedUpdatedAt time.Time, updates map[string]interface{}) (int64, error) {
	res := r.db.Model(&models.ScheduleTemplate{}).
		Where("id = ? AND updated_at = ?", id, expectedUpdatedAt).
		Updates(updates)
	return res.RowsAffected, res.Error
}

// Delete menghapus pola jadwal berdasarkan ID.
func (r *ScheduleTemplateRepository) Delete(id int64) (int64, error) {
	res := r.db.Delete(&models.ScheduleTemplate{}, id)
	return res.RowsAffected, res.Error
}

// List mengambil satu halaman pola jadwal beserta total baris.
func (r *ScheduleTemplateRepository) List(params ScheduleTemplateListParams) ([]models.ScheduleTemplate, int64, error) {
	applyFilters := func(db *gorm.DB) *gorm.DB {
		query := db.Model(&models.ScheduleTemplate{})
		if params.AcademicYearID != nil {
			query = query.Where("schedule_templates.academic_year_id = ?", *params.AcademicYearID)
		}
		if params.Semester != nil {
			query = query.Where("schedule_templates.semester = ?", *params.Semester)
		}
		if params.ClassID != nil {
			query = query.Where("schedule_templates.class_id = ?", *params.ClassID)
		}
		if params.TeacherID != nil {
			query = query.Where("schedule_templates.teacher_id = ?", *params.TeacherID)
		}
		if params.DayOfWeek != nil {
			query = query.Where("schedule_templates.day_of_week = ?", *params.DayOfWeek)
		}
		if params.IsActive != nil {
			query = query.Where("schedule_templates.is_active = ?", *params.IsActive)
		}
		if q := strings.TrimSpace(params.Q); q != "" {
			like := "%" + utils.EscapeLike(q) + "%"
			query = query.
				Joins("JOIN classes c ON c.id = schedule_templates.class_id").
				Joins("JOIN subjects s ON s.id = schedule_templates.subject_id").
				Joins("JOIN teachers t ON t.id = schedule_templates.teacher_id").
				Joins("JOIN users u ON u.id = t.user_id").
				Where(`(c.name ILIKE ? ESCAPE '\' OR s.code ILIKE ? ESCAPE '\' OR s.name ILIKE ? ESCAPE '\' OR u.name ILIKE ? ESCAPE '\' OR u.email ILIKE ? ESCAPE '\')`,
					like, like, like, like, like)
		}
		return query
	}

	var total int64
	if err := applyFilters(r.db).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var items []models.ScheduleTemplate
	offset := (params.Page - 1) * params.Limit
	err := applyFilters(r.db).
		Select("schedule_templates.*").
		Preload("AcademicYear").
		Preload("Class").
		Preload("Subject").
		Preload("Teacher.User").
		Order("schedule_templates.day_of_week ASC, schedule_templates.start_time ASC, schedule_templates.class_id ASC, schedule_templates.id ASC").
		Offset(offset).
		Limit(params.Limit).
		Find(&items).Error
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// ListActiveByDay mengambil seluruh pola aktif pada hari tertentu.
func (r *ScheduleTemplateRepository) ListActiveByDay(academicYearID int64, semester int16, dayOfWeek int16) ([]models.ScheduleTemplate, error) {
	var items []models.ScheduleTemplate
	err := r.db.
		Where("academic_year_id = ? AND semester = ? AND day_of_week = ? AND is_active = true",
			academicYearID, semester, dayOfWeek).
		Order("start_time ASC, class_id ASC, id ASC").
		Find(&items).Error
	return items, err
}

// ListActiveByClassDay mengambil pola aktif satu kelas pada hari tertentu.
func (r *ScheduleTemplateRepository) ListActiveByClassDay(academicYearID int64, semester int16, classID int64, dayOfWeek int16) ([]models.ScheduleTemplate, error) {
	var items []models.ScheduleTemplate
	err := r.db.
		Where("academic_year_id = ? AND semester = ? AND class_id = ? AND day_of_week = ? AND is_active = true",
			academicYearID, semester, classID, dayOfWeek).
		Order("start_time ASC, id ASC").
		Find(&items).Error
	return items, err
}
