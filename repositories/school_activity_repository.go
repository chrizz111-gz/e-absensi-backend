package repositories

import (
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"e-absensi-backend/models"
	"e-absensi-backend/utils"
)

// SchoolActivityListParams adalah parameter query kegiatan sekolah.
type SchoolActivityListParams struct {
	Page     int
	Limit    int
	DateFrom *time.Time
	DateTo   *time.Time
	ClassID  *int64
	Q        string
}

// SchoolActivityRepository menangani query tabel school_activities dan pivot.
type SchoolActivityRepository struct {
	db *gorm.DB
}

// NewSchoolActivityRepository membuat repository kegiatan sekolah.
func NewSchoolActivityRepository(db *gorm.DB) *SchoolActivityRepository {
	return &SchoolActivityRepository{db: db}
}

// WithTx mengembalikan repository yang terikat pada transaksi tertentu.
func (r *SchoolActivityRepository) WithTx(tx *gorm.DB) *SchoolActivityRepository {
	return &SchoolActivityRepository{db: tx}
}

// FindByID mengambil kegiatan beserta kelas pesertanya.
func (r *SchoolActivityRepository) FindByID(id int64) (*models.SchoolActivity, error) {
	var item models.SchoolActivity
	err := r.db.
		Preload("Classes", func(db *gorm.DB) *gorm.DB {
			return db.Order("classes.grade_level ASC, classes.name ASC, classes.id ASC")
		}).
		First(&item, "id = ?", id).Error
	if err != nil {
		return nil, translate(err)
	}
	return &item, nil
}

// FindByIDForUpdate mengunci kegiatan sampai transaksi selesai.
func (r *SchoolActivityRepository) FindByIDForUpdate(id int64) (*models.SchoolActivity, error) {
	var item models.SchoolActivity
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&item, "id = ?", id).Error
	if err != nil {
		return nil, translate(err)
	}
	return &item, nil
}

// Create menyimpan kegiatan dan pivot kelas secara atomik.
func (r *SchoolActivityRepository) Create(item *models.SchoolActivity, classIDs []int64) error {
	if err := r.db.Omit(clause.Associations).Create(item).Error; err != nil {
		return err
	}
	if len(classIDs) == 0 {
		return nil
	}
	rows := make([]models.SchoolActivityClass, 0, len(classIDs))
	seen := make(map[int64]struct{}, len(classIDs))
	for _, classID := range classIDs {
		if _, ok := seen[classID]; ok {
			continue
		}
		seen[classID] = struct{}{}
		rows = append(rows, models.SchoolActivityClass{
			SchoolActivityID: item.ID,
			ClassID:          classID,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	return r.db.Create(&rows).Error
}

// Delete menghapus kegiatan; pivot ikut terhapus melalui ON DELETE CASCADE.
func (r *SchoolActivityRepository) Delete(id int64) (int64, error) {
	res := r.db.Delete(&models.SchoolActivity{}, id)
	return res.RowsAffected, res.Error
}

// HasAttendance memeriksa apakah kegiatan sudah memiliki absensi kegiatan.
func (r *SchoolActivityRepository) HasAttendance(activityID int64) (bool, error) {
	var count int64
	err := r.db.Model(&models.ActivityAttendance{}).
		Where("school_activity_id = ?", activityID).
		Count(&count).Error
	return count > 0, err
}

// List mengambil satu halaman kegiatan sekolah.
func (r *SchoolActivityRepository) List(params SchoolActivityListParams) ([]models.SchoolActivity, int64, error) {
	applyFilters := func(db *gorm.DB) *gorm.DB {
		query := db.Model(&models.SchoolActivity{})
		if params.DateFrom != nil {
			query = query.Where("date >= ?", params.DateFrom.Format("2006-01-02"))
		}
		if params.DateTo != nil {
			query = query.Where("date <= ?", params.DateTo.Format("2006-01-02"))
		}
		if params.ClassID != nil {
			query = query.Where(`EXISTS (
				SELECT 1 FROM school_activity_classes sac
				WHERE sac.school_activity_id = school_activities.id AND sac.class_id = ?
			)`, *params.ClassID)
		}
		if q := strings.TrimSpace(params.Q); q != "" {
			like := "%" + utils.EscapeLike(q) + "%"
			query = query.Where(`name ILIKE ? ESCAPE '\'`, like)
		}
		return query
	}

	var total int64
	if err := applyFilters(r.db).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var items []models.SchoolActivity
	offset := (params.Page - 1) * params.Limit
	err := applyFilters(r.db).
		Preload("Classes", func(db *gorm.DB) *gorm.DB {
			return db.Order("classes.grade_level ASC, classes.name ASC, classes.id ASC")
		}).
		Order("date DESC, start_time ASC, id DESC").
		Offset(offset).
		Limit(params.Limit).
		Find(&items).Error
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}
