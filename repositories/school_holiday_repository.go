package repositories

import (
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"e-absensi-backend/models"
	"e-absensi-backend/utils"
)

// SchoolHolidayListParams adalah parameter query hari libur.
type SchoolHolidayListParams struct {
	Page     int
	Limit    int
	Year     *int
	Month    *int
	Source   string
	IsActive *bool
	Q        string
	DateFrom *time.Time
	DateTo   *time.Time
}

// SchoolHolidayRepository menangani query tabel school_holidays.
type SchoolHolidayRepository struct {
	db *gorm.DB
}

// NewSchoolHolidayRepository membuat repository hari libur.
func NewSchoolHolidayRepository(db *gorm.DB) *SchoolHolidayRepository {
	return &SchoolHolidayRepository{db: db}
}

// WithTx mengembalikan repository yang terikat pada transaksi tertentu.
func (r *SchoolHolidayRepository) WithTx(tx *gorm.DB) *SchoolHolidayRepository {
	return &SchoolHolidayRepository{db: tx}
}

// FindByID mengambil hari libur berdasarkan primary key.
func (r *SchoolHolidayRepository) FindByID(id int64) (*models.SchoolHoliday, error) {
	var item models.SchoolHoliday
	if err := r.db.First(&item, "id = ?", id).Error; err != nil {
		return nil, translate(err)
	}
	return &item, nil
}

// FindByIDForUpdate mengunci hari libur sampai transaksi selesai.
func (r *SchoolHolidayRepository) FindByIDForUpdate(id int64) (*models.SchoolHoliday, error) {
	var item models.SchoolHoliday
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&item, "id = ?", id).Error
	if err != nil {
		return nil, translate(err)
	}
	return &item, nil
}

// FindByDate mencari hari libur berdasarkan tanggal (unik).
func (r *SchoolHolidayRepository) FindByDate(date time.Time) (*models.SchoolHoliday, error) {
	var item models.SchoolHoliday
	err := r.db.Where("date = ?", date.Format("2006-01-02")).First(&item).Error
	if err != nil {
		return nil, translate(err)
	}
	return &item, nil
}

// FindByDateForUpdate mengunci hari libur berdasarkan tanggal.
func (r *SchoolHolidayRepository) FindByDateForUpdate(date time.Time) (*models.SchoolHoliday, error) {
	var item models.SchoolHoliday
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("date = ?", date.Format("2006-01-02")).
		First(&item).Error
	if err != nil {
		return nil, translate(err)
	}
	return &item, nil
}

// Create menyimpan hari libur baru.
func (r *SchoolHolidayRepository) Create(item *models.SchoolHoliday) error {
	return r.db.Create(item).Error
}

// Update menerapkan perubahan dengan optimistic locking updated_at.
func (r *SchoolHolidayRepository) Update(id int64, expectedUpdatedAt time.Time, updates map[string]interface{}) (int64, error) {
	res := r.db.Model(&models.SchoolHoliday{}).
		Where("id = ? AND updated_at = ?", id, expectedUpdatedAt).
		Updates(updates)
	return res.RowsAffected, res.Error
}

// Delete menghapus hari libur berdasarkan ID.
func (r *SchoolHolidayRepository) Delete(id int64) (int64, error) {
	res := r.db.Delete(&models.SchoolHoliday{}, id)
	return res.RowsAffected, res.Error
}

// List mengambil satu halaman hari libur.
func (r *SchoolHolidayRepository) List(params SchoolHolidayListParams) ([]models.SchoolHoliday, int64, error) {
	applyFilters := func(db *gorm.DB) *gorm.DB {
		query := db.Model(&models.SchoolHoliday{})
		if params.Year != nil {
			query = query.Where("EXTRACT(YEAR FROM date) = ?", *params.Year)
		}
		if params.Month != nil {
			query = query.Where("EXTRACT(MONTH FROM date) = ?", *params.Month)
		}
		if params.Source != "" {
			query = query.Where("source = ?", params.Source)
		}
		if params.IsActive != nil {
			query = query.Where("is_active = ?", *params.IsActive)
		}
		if params.DateFrom != nil {
			query = query.Where("date >= ?", params.DateFrom.Format("2006-01-02"))
		}
		if params.DateTo != nil {
			query = query.Where("date <= ?", params.DateTo.Format("2006-01-02"))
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

	var items []models.SchoolHoliday
	offset := (params.Page - 1) * params.Limit
	err := applyFilters(r.db).
		Order("date ASC, id ASC").
		Offset(offset).
		Limit(params.Limit).
		Find(&items).Error
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// FindActiveInRange mengambil seluruh hari libur aktif pada rentang tanggal.
func (r *SchoolHolidayRepository) FindActiveInRange(from, to time.Time) ([]models.SchoolHoliday, error) {
	var items []models.SchoolHoliday
	err := r.db.
		Where("is_active = true AND date >= ? AND date <= ?", from.Format("2006-01-02"), to.Format("2006-01-02")).
		Order("date ASC, id ASC").
		Find(&items).Error
	return items, err
}

// FindActiveByDate mengambil hari libur aktif pada satu tanggal.
func (r *SchoolHolidayRepository) FindActiveByDate(date time.Time) (*models.SchoolHoliday, error) {
	var item models.SchoolHoliday
	err := r.db.
		Where("is_active = true AND date = ?", date.Format("2006-01-02")).
		First(&item).Error
	if err != nil {
		return nil, translate(err)
	}
	return &item, nil
}

// ActiveDateSet mengembalikan set tanggal aktif pada rentang tertentu untuk
// mempercepat eager expansion.
func (r *SchoolHolidayRepository) ActiveDateSet(from, to time.Time) (map[string]struct{}, error) {
	var dates []time.Time
	err := r.db.Model(&models.SchoolHoliday{}).
		Where("is_active = true AND date >= ? AND date <= ?", from.Format("2006-01-02"), to.Format("2006-01-02")).
		Pluck("date", &dates).Error
	if err != nil {
		return nil, err
	}
	set := make(map[string]struct{}, len(dates))
	for _, d := range dates {
		set[d.Format("2006-01-02")] = struct{}{}
	}
	return set, nil
}
