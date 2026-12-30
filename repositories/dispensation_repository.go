package repositories

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"e-absensi-backend/models"
)

type DispensationListParams struct {
	Page               int
	Limit              int
	DateFrom           time.Time
	DateTo             time.Time
	ClassID            *int64
	StudentID          *int64
	Status             string
	RestrictToClassIDs []int64
	RestrictToStudent  *int64
	DenyAll            bool
}

// DispensationRepository menangani query tabel dispensations (Epic 5 FP-01).
type DispensationRepository struct {
	db *gorm.DB
}

func NewDispensationRepository(db *gorm.DB) *DispensationRepository {
	return &DispensationRepository{db: db}
}

func (r *DispensationRepository) WithTx(tx *gorm.DB) *DispensationRepository {
	return &DispensationRepository{db: tx}
}

func (r *DispensationRepository) baseQuery() *gorm.DB {
	return r.db.
		Preload("Student.User").
		Preload("Class").
		Preload("Reviewer")
}

func (r *DispensationRepository) Create(rec *models.Dispensation) error {
	return r.db.Create(rec).Error
}

func (r *DispensationRepository) FindByID(id int64) (*models.Dispensation, error) {
	var rec models.Dispensation
	err := r.baseQuery().First(&rec, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *DispensationRepository) FindByIDForUpdate(id int64) (*models.Dispensation, error) {
	var rec models.Dispensation
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&rec, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *DispensationRepository) HasActiveForStudentDate(studentID int64, date time.Time) (bool, error) {
	var count int64
	err := r.db.Model(&models.Dispensation{}).
		Where("student_id = ? AND date = ?::date AND status IN ?",
			studentID,
			date.Format("2006-01-02"),
			[]string{models.DispensationStatusDraft, models.DispensationStatusDisetujui},
		).
		Count(&count).Error
	return count > 0, err
}

func (r *DispensationRepository) UpdateStatus(id int64, status string, reviewerID int64, now time.Time) (int64, error) {
	res := r.db.Model(&models.Dispensation{}).
		Where("id = ? AND status = ?", id, models.DispensationStatusDraft).
		Updates(map[string]interface{}{
			"status":      status,
			"reviewed_by": reviewerID,
			"reviewed_at": now,
			"updated_at":  now,
		})
	return res.RowsAffected, res.Error
}

func (r *DispensationRepository) List(params DispensationListParams) ([]models.Dispensation, int64, error) {
	applyFilters := func(db *gorm.DB) *gorm.DB {
		query := db.Model(&models.Dispensation{})
		if params.DenyAll {
			return query.Where("1 = 0")
		}
		if !params.DateFrom.IsZero() {
			query = query.Where("dispensations.date >= ?::date", params.DateFrom.Format("2006-01-02"))
		}
		if !params.DateTo.IsZero() {
			query = query.Where("dispensations.date <= ?::date", params.DateTo.Format("2006-01-02"))
		}
		if params.RestrictToStudent != nil {
			query = query.Where("dispensations.student_id = ?", *params.RestrictToStudent)
		} else if params.StudentID != nil {
			query = query.Where("dispensations.student_id = ?", *params.StudentID)
		}
		if len(params.RestrictToClassIDs) > 0 {
			query = query.Where("dispensations.class_id IN ?", params.RestrictToClassIDs)
		}
		if params.ClassID != nil {
			query = query.Where("dispensations.class_id = ?", *params.ClassID)
		}
		if st := strings.TrimSpace(params.Status); st != "" {
			query = query.Where("dispensations.status = ?", st)
		}
		return query
	}

	var total int64
	if err := applyFilters(r.db).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var items []models.Dispensation
	offset := (params.Page - 1) * params.Limit
	err := applyFilters(r.baseQuery()).
		Order("dispensations.date DESC, dispensations.created_at DESC, dispensations.id DESC").
		Offset(offset).
		Limit(params.Limit).
		Find(&items).Error
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// FindActiveByClassAndDate mengembalikan dispensasi berstatus draft atau disetujui
// pada kelas dan tanggal tertentu (untuk penanda FP-08 pada form ceklis guru).
func (r *DispensationRepository) FindActiveByClassAndDate(classID int64, date time.Time) ([]models.Dispensation, error) {
	var items []models.Dispensation
	err := r.db.
		Where("class_id = ? AND date = ?::date AND status IN ?",
			classID,
			date.Format("2006-01-02"),
			[]string{models.DispensationStatusDraft, models.DispensationStatusDisetujui},
		).
		Order("id ASC").
		Find(&items).Error
	return items, err
}
