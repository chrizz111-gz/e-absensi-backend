package repositories

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"e-absensi-backend/models"
)

// JournalListParams adalah parameter query tervalidasi untuk daftar dan export
// jurnal mengajar (F7.2 & F7.3).
type JournalListParams struct {
	Page      int
	Limit     int
	DateFrom  time.Time
	DateTo    time.Time
	TeacherID *int64
	ClassID   *int64
	SubjectID *int64
	IsFilled  *bool
	DenyAll   bool
}

// ScheduleWithJournalRow adalah hasil LEFT JOIN schedules -> teaching_journals.
type ScheduleWithJournalRow struct {
	Schedule models.Schedule
	Journal  *models.TeachingJournal
}

// JournalReminderInserted mewakili satu baris pengingat jurnal yang baru dicatat (F7.5).
type JournalReminderInserted struct {
	ID         int64
	ScheduleID int64
}

// TeachingJournalRepository mengelola query tabel teaching_journals dan
// journal_reminder_logs (Epic 7).
type TeachingJournalRepository struct {
	db *gorm.DB
}

// NewTeachingJournalRepository membuat instance TeachingJournalRepository.
func NewTeachingJournalRepository(db *gorm.DB) *TeachingJournalRepository {
	return &TeachingJournalRepository{db: db}
}

// WithTx mengembalikan salinan repository yang terikat pada transaksi tx.
func (r *TeachingJournalRepository) WithTx(tx *gorm.DB) *TeachingJournalRepository {
	return &TeachingJournalRepository{db: tx}
}

// FindByID mengambil satu entri jurnal mengajar beserta relasi jadwalnya.
func (r *TeachingJournalRepository) FindByID(id int64) (*models.TeachingJournal, error) {
	var rec models.TeachingJournal
	err := r.db.
		Preload("Schedule.Class").
		Preload("Schedule.Subject").
		Preload("Schedule.Teacher.User").
		First(&rec, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// FindByIDForUpdate mengunci baris jurnal dengan SELECT ... FOR UPDATE.
func (r *TeachingJournalRepository) FindByIDForUpdate(id int64) (*models.TeachingJournal, error) {
	var rec models.TeachingJournal
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&rec, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// FindByScheduleID mengambil jurnal berdasarkan schedule_id.
func (r *TeachingJournalRepository) FindByScheduleID(scheduleID int64) (*models.TeachingJournal, error) {
	var rec models.TeachingJournal
	err := r.db.
		Preload("Schedule.Class").
		Preload("Schedule.Subject").
		Preload("Schedule.Teacher.User").
		Where("schedule_id = ?", scheduleID).
		First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// Create menyimpan entri jurnal baru.
func (r *TeachingJournalRepository) Create(rec *models.TeachingJournal) error {
	return r.db.Omit(clause.Associations).Create(rec).Error
}

// Update memperbarui isi jurnal dengan optimistic locking pada updated_at.
func (r *TeachingJournalRepository) Update(id int64, expectedUpdatedAt time.Time, updates map[string]interface{}) (int64, error) {
	res := r.db.Model(&models.TeachingJournal{}).
		Where("id = ? AND updated_at = ?", id, expectedUpdatedAt).
		Updates(updates)
	return res.RowsAffected, res.Error
}

func (r *TeachingJournalRepository) applyScheduleJournalFilters(db *gorm.DB, params JournalListParams) *gorm.DB {
	query := db.Model(&models.Schedule{}).
		Joins("LEFT JOIN teaching_journals tj ON tj.schedule_id = schedules.id")

	if params.DenyAll {
		return query.Where("1 = 0")
	}

	if !params.DateFrom.IsZero() {
		query = query.Where("schedules.schedule_date >= ?", params.DateFrom.Format("2006-01-02"))
	}
	if !params.DateTo.IsZero() {
		query = query.Where("schedules.schedule_date <= ?", params.DateTo.Format("2006-01-02"))
	}
	if params.TeacherID != nil {
		query = query.Where("schedules.teacher_id = ?", *params.TeacherID)
	}
	if params.ClassID != nil {
		query = query.Where("schedules.class_id = ?", *params.ClassID)
	}
	if params.SubjectID != nil {
		query = query.Where("schedules.subject_id = ?", *params.SubjectID)
	}
	if params.IsFilled != nil {
		if *params.IsFilled {
			query = query.Where("tj.id IS NOT NULL")
		} else {
			query = query.Where("tj.id IS NULL")
		}
	}
	return query
}

// ListSchedulesWithJournals mengambil jadwal beserta jurnalnya (LEFT JOIN) secara
// berhalaman serta statistik total jadwal vs yang sudah terisi (F7.2 & F7.3).
func (r *TeachingJournalRepository) ListSchedulesWithJournals(params JournalListParams) ([]ScheduleWithJournalRow, int64, int64, int64, error) {
	var total int64
	if err := r.applyScheduleJournalFilters(r.db, params).Count(&total).Error; err != nil {
		return nil, 0, 0, 0, err
	}

	// Hitung statistik kelengkapan tanpa filter is_filled agar persentase tetap akurat
	// untuk cakupan tanggal/guru/kelas/mapel yang dipilih.
	statsParams := params
	statsParams.IsFilled = nil
	type statsRow struct {
		TotalSchedules int64
		TotalFilled    int64
	}
	var st statsRow
	if err := r.applyScheduleJournalFilters(r.db, statsParams).
		Select("COUNT(schedules.id) AS total_schedules, COUNT(tj.id) AS total_filled").
		Scan(&st).Error; err != nil {
		return nil, 0, 0, 0, err
	}

	var schedules []models.Schedule
	offset := (params.Page - 1) * params.Limit
	err := r.applyScheduleJournalFilters(r.db, params).
		Select("schedules.*").
		Preload("Class").
		Preload("Subject").
		Preload("Teacher.User").
		Order("schedules.schedule_date DESC, schedules.start_time ASC, schedules.id ASC").
		Offset(offset).
		Limit(params.Limit).
		Find(&schedules).Error
	if err != nil {
		return nil, 0, 0, 0, err
	}

	rows, err := r.attachJournalsToSchedules(schedules)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	return rows, total, st.TotalSchedules, st.TotalFilled, nil
}

// ListAllSchedulesWithJournalsForExport mengambil seluruh jadwal + jurnal (tanpa pagination)
// untuk export Excel F7.3.
func (r *TeachingJournalRepository) ListAllSchedulesWithJournalsForExport(params JournalListParams) ([]ScheduleWithJournalRow, error) {
	var schedules []models.Schedule
	err := r.applyScheduleJournalFilters(r.db, params).
		Select("schedules.*").
		Preload("Class").
		Preload("Subject").
		Preload("Teacher.User").
		Order("schedules.schedule_date ASC, schedules.start_time ASC, schedules.id ASC").
		Find(&schedules).Error
	if err != nil {
		return nil, err
	}
	return r.attachJournalsToSchedules(schedules)
}

func (r *TeachingJournalRepository) attachJournalsToSchedules(schedules []models.Schedule) ([]ScheduleWithJournalRow, error) {
	rows := make([]ScheduleWithJournalRow, len(schedules))
	if len(schedules) == 0 {
		return rows, nil
	}

	scheduleIDs := make([]int64, len(schedules))
	for i := range schedules {
		scheduleIDs[i] = schedules[i].ID
		rows[i].Schedule = schedules[i]
	}

	var journals []models.TeachingJournal
	if err := r.db.Where("schedule_id IN ?", scheduleIDs).Find(&journals).Error; err != nil {
		return nil, err
	}

	byScheduleID := make(map[int64]*models.TeachingJournal, len(journals))
	for i := range journals {
		j := journals[i]
		byScheduleID[j.ScheduleID] = &j
	}
	for i := range rows {
		if j, ok := byScheduleID[rows[i].Schedule.ID]; ok {
			rows[i].Journal = j
		}
	}
	return rows, nil
}

// InsertRemindersForExpiredSchedules mencari seluruh jadwal hari ini yang end_time-nya
// sudah lewat, belum punya jurnal di teaching_journals, dan belum ada di journal_reminder_logs,
// lalu memasukkan baris pengingat secara idempoten (ON CONFLICT DO NOTHING) (F7.5).
func (r *TeachingJournalRepository) InsertRemindersForExpiredSchedules(todayDate, nowTime string) ([]JournalReminderInserted, error) {
	var inserted []JournalReminderInserted
	err := r.db.Raw(`
		INSERT INTO journal_reminder_logs (schedule_id)
		SELECT s.id
		FROM schedules s
		LEFT JOIN teaching_journals tj ON tj.schedule_id = s.id
		LEFT JOIN journal_reminder_logs jrl ON jrl.schedule_id = s.id
		WHERE tj.id IS NULL
		  AND jrl.id IS NULL
		  AND s.schedule_date = ?::date
		  AND s.end_time < ?::time
		ON CONFLICT (schedule_id) DO NOTHING
		RETURNING id, schedule_id
	`, todayDate, nowTime).Scan(&inserted).Error
	if err != nil {
		return nil, err
	}
	return inserted, nil
}
