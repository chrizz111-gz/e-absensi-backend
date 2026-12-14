package repositories

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"e-absensi-backend/models"
)

// ScheduleListParams adalah parameter query daftar jadwal yang sudah divalidasi
// dan menerapkan server-side scoping sesuai role.
type ScheduleListParams struct {
	Page      int
	Limit     int
	DateFrom  time.Time
	DateTo    time.Time
	ClassID   *int64
	TeacherID *int64
	SubjectID *int64
	Type      string

	// Scoping server-side:
	// - Jika RestrictToTeacherID != nil dan RestrictToClassIDs kosong: hanya jadwal guru tersebut.
	// - Jika RestrictToClassIDs terisi dan RestrictToTeacherID == nil: hanya jadwal kelas tersebut.
	// - Jika keduanya diset (akun multi-role guru_mapel + wali_kelas): jadwal guru ATAU kelas wali-nya.
	// - Jika DenyAll == true: langsung kembalikan 0 baris.
	DenyAll             bool
	RestrictToTeacherID *int64
	RestrictToClassIDs  []int64
}

// ScheduleRepository menangani query tabel schedules (Epic 4).
type ScheduleRepository struct {
	db *gorm.DB
}

// NewScheduleRepository membuat ScheduleRepository baru.
func NewScheduleRepository(db *gorm.DB) *ScheduleRepository {
	return &ScheduleRepository{db: db}
}

// WithTx mengembalikan repository yang terikat pada transaksi tertentu.
func (r *ScheduleRepository) WithTx(tx *gorm.DB) *ScheduleRepository {
	return &ScheduleRepository{db: tx}
}

// FindByID mencari satu jadwal berdasarkan primary key beserta relasi lengkap.
func (r *ScheduleRepository) FindByID(id int64) (*models.Schedule, error) {
	var schedule models.Schedule
	err := r.db.
		Preload("Class").
		Preload("Subject").
		Preload("Teacher.User").
		Preload("SchoolActivity").
		First(&schedule, "id = ?", id).Error
	if err != nil {
		return nil, translate(err)
	}
	hydrateScheduleActivity(&schedule)
	return &schedule, nil
}

// FindByIDForUpdate mengunci baris jadwal sampai transaksi selesai.
func (r *ScheduleRepository) FindByIDForUpdate(id int64) (*models.Schedule, error) {
	var schedule models.Schedule
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&schedule, "id = ?", id).Error
	if err != nil {
		return nil, translate(err)
	}
	return &schedule, nil
}

// ExistsClassSlot memeriksa apakah kombinasi (class_id, date, start_time) sudah ada.
func (r *ScheduleRepository) ExistsClassSlot(classID int64, date time.Time, startTime string, excludeID int64) (bool, error) {
	var count int64
	query := r.db.Model(&models.Schedule{}).
		Where("class_id = ? AND date = ? AND start_time = ?::time", classID, date.Format("2006-01-02"), startTime)
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	err := query.Count(&count).Error
	return count > 0, err
}

// HasSlotConflict memeriksa apakah ada jadwal kelas atau guru yang bertumpuk
// pada tanggal dan rentang jam tersebut.
func (r *ScheduleRepository) HasSlotConflict(classID, teacherID int64, date time.Time, startTime, endTime string, excludeID int64) (bool, error) {
	var count int64
	dateStr := date.Format("2006-01-02")
	query := r.db.Model(&models.Schedule{}).
		Where("date = ?", dateStr).
		Where("(class_id = ? OR teacher_id = ?)", classID, teacherID).
		Where("start_time < ?::time AND end_time > ?::time", endTime, startTime)
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	err := query.Count(&count).Error
	return count > 0, err
}

// BatchInsertIgnoreConflict menyimpan baris-baris jadwal valid secara batch
// dengan ON CONFLICT DO NOTHING (unique slot maupun exclusion overlap).
func (r *ScheduleRepository) BatchInsertIgnoreConflict(rows []models.Schedule) (int64, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	res := r.db.Omit(clause.Associations).Clauses(clause.OnConflict{DoNothing: true}).Create(&rows)
	return res.RowsAffected, res.Error
}

// ListExistingForExpansion mengambil jadwal kelas/guru pada rentang tanggal
// untuk mendeteksi bentrok saat eager expansion tanpa query per baris.
func (r *ScheduleRepository) ListExistingForExpansion(classID, teacherID int64, from, to time.Time) ([]models.Schedule, error) {
	var rows []models.Schedule
	err := r.db.
		Where("date >= ? AND date <= ?", from.Format("2006-01-02"), to.Format("2006-01-02")).
		Where("(class_id = ? OR teacher_id = ?)", classID, teacherID).
		Find(&rows).Error
	return rows, err
}

// List mengambil satu halaman jadwal sesuai filter dan scoping role.
func (r *ScheduleRepository) List(params ScheduleListParams) ([]models.Schedule, int64, error) {
	if params.DenyAll {
		return []models.Schedule{}, 0, nil
	}

	applyFilters := func(db *gorm.DB) *gorm.DB {
		query := db.Model(&models.Schedule{}).
			Where("schedules.date >= ? AND schedules.date <= ?",
				params.DateFrom.Format("2006-01-02"),
				params.DateTo.Format("2006-01-02"),
			)

		switch {
		case params.RestrictToTeacherID != nil && len(params.RestrictToClassIDs) > 0:
			query = query.Where("(schedules.teacher_id = ? OR schedules.class_id IN ?)", *params.RestrictToTeacherID, params.RestrictToClassIDs)
		case params.RestrictToTeacherID != nil:
			query = query.Where("schedules.teacher_id = ?", *params.RestrictToTeacherID)
		case len(params.RestrictToClassIDs) > 0:
			query = query.Where("schedules.class_id IN ?", params.RestrictToClassIDs)
		}

		if params.ClassID != nil {
			query = query.Where("schedules.class_id = ?", *params.ClassID)
		}
		if params.TeacherID != nil {
			query = query.Where("schedules.teacher_id = ?", *params.TeacherID)
		}
		if params.SubjectID != nil {
			query = query.Where("schedules.subject_id = ?", *params.SubjectID)
		}
		if params.Type != "" {
			query = query.Where("schedules.type = ?", params.Type)
		}
		return query
	}

	var total int64
	if err := applyFilters(r.db).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var items []models.Schedule
	offset := (params.Page - 1) * params.Limit
	err := applyFilters(r.db).
		Preload("Class").
		Preload("Subject").
		Preload("Teacher.User").
		Preload("SchoolActivity").
		Order("schedules.date ASC, schedules.start_time ASC, schedules.id ASC").
		Offset(offset).
		Limit(params.Limit).
		Find(&items).Error
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		hydrateScheduleActivity(&items[i])
	}
	return items, total, nil
}

// Update menerapkan perubahan pada baris jadwal dengan optimistic locking
// pada updated_at.
func (r *ScheduleRepository) Update(id int64, expectedUpdatedAt time.Time, updates map[string]interface{}) (int64, error) {
	res := r.db.Model(&models.Schedule{}).
		Where("id = ? AND updated_at = ?", id, expectedUpdatedAt).
		Updates(updates)
	return res.RowsAffected, res.Error
}

// Delete menghapus satu baris jadwal secara permanen.
func (r *ScheduleRepository) Delete(id int64) (int64, error) {
	res := r.db.Delete(&models.Schedule{}, id)
	return res.RowsAffected, res.Error
}

// dependentClause adalah daftar tabel yang memiliki FK RESTRICT ke schedules.id.
// activity_attendances tidak memakai schedule_id pada skema aktual.
const dependentClause = `(
	EXISTS (SELECT 1 FROM student_attendances x WHERE x.schedule_id = s.id) OR
	EXISTS (SELECT 1 FROM teacher_attendances x WHERE x.schedule_id = s.id) OR
	EXISTS (SELECT 1 FROM teaching_journals x WHERE x.schedule_id = s.id) OR
	EXISTS (SELECT 1 FROM journal_reminder_logs x WHERE x.schedule_id = s.id)
)`

// DeleteUnusedByTemplate menghapus jadwal pelajaran hasil template pada
// tanggal >= from yang belum memiliki transaksi absensi/jurnal.
func (r *ScheduleRepository) DeleteUnusedByTemplate(templateID int64, from time.Time) (int64, error) {
	var ids []int64
	err := r.db.Raw(`
		SELECT s.id FROM schedules s
		WHERE s.template_id = ? AND s.type = ? AND s.date >= ?
		  AND NOT `+dependentClause,
		templateID, models.ScheduleTypeLesson, from.Format("2006-01-02"),
	).Scan(&ids).Error
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	res := r.db.Where("id IN ?", ids).Delete(&models.Schedule{})
	return res.RowsAffected, res.Error
}

// DeleteUnusedLessonsByDate menghapus jadwal pelajaran pada satu tanggal yang
// belum memiliki transaksi. Baris kegiatan sekolah tidak disentuh.
func (r *ScheduleRepository) DeleteUnusedLessonsByDate(date time.Time) (int64, error) {
	var ids []int64
	err := r.db.Raw(`
		SELECT s.id FROM schedules s
		WHERE s.date = ? AND s.type = ?
		  AND NOT `+dependentClause,
		date.Format("2006-01-02"), models.ScheduleTypeLesson,
	).Scan(&ids).Error
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	res := r.db.Where("id IN ?", ids).Delete(&models.Schedule{})
	return res.RowsAffected, res.Error
}

// DeleteUnusedByDate menghapus jadwal pada tanggal tertentu sesuai filter tipe
// dan kelas, hanya jika belum memiliki transaksi.
func (r *ScheduleRepository) DeleteUnusedByDate(date time.Time, classID *int64, scheduleType string) (deleted, skipped int64, err error) {
	base := r.db.Model(&models.Schedule{}).
		Where("date = ?", date.Format("2006-01-02"))
	if classID != nil {
		base = base.Where("class_id = ?", *classID)
	}
	if scheduleType != "" {
		base = base.Where("type = ?", scheduleType)
	}

	if err = base.Count(&skipped).Error; err != nil {
		return 0, 0, err
	}

	raw := `
		SELECT s.id FROM schedules s
		WHERE s.date = ?`
	args := []interface{}{date.Format("2006-01-02")}
	if classID != nil {
		raw += " AND s.class_id = ?"
		args = append(args, *classID)
	}
	if scheduleType != "" {
		raw += " AND s.type = ?"
		args = append(args, scheduleType)
	}
	raw += " AND NOT " + dependentClause

	var ids []int64
	if err = r.db.Raw(raw, args...).Scan(&ids).Error; err != nil {
		return 0, 0, err
	}
	if len(ids) == 0 {
		return 0, skipped, nil
	}
	res := r.db.Where("id IN ?", ids).Delete(&models.Schedule{})
	if res.Error != nil {
		return 0, 0, res.Error
	}
	deleted = res.RowsAffected
	return deleted, skipped - deleted, nil
}

// FindLessonSchedulesOverlappingForClasses mengambil jadwal pelajaran yang
// beririsan dengan kegiatan pada tanggal dan kelas terpilih.
func (r *ScheduleRepository) FindLessonSchedulesOverlappingForClasses(date time.Time, classIDs []int64, startTime, endTime string, forUpdate bool) ([]models.Schedule, error) {
	if len(classIDs) == 0 {
		return []models.Schedule{}, nil
	}
	query := r.db.
		Where("date = ? AND class_id IN ? AND type = ?", date.Format("2006-01-02"), classIDs, models.ScheduleTypeLesson).
		Where("start_time < ?::time AND end_time > ?::time", endTime, startTime)
	if forUpdate {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var rows []models.Schedule
	err := query.Order("class_id ASC, start_time ASC, id ASC").Find(&rows).Error
	return rows, err
}

// ConvertSchedulesToActivity menandai baris jadwal sebagai kegiatan tanpa
// mengubah subject_id/teacher_id.
func (r *ScheduleRepository) ConvertSchedulesToActivity(ids []int64, activityID int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res := r.db.Model(&models.Schedule{}).
		Where("id IN ?", ids).
		Updates(map[string]interface{}{
			"type":               models.ScheduleTypeActivity,
			"school_activity_id": activityID,
		})
	return res.RowsAffected, res.Error
}

// RevertActivitySchedules mengembalikan jadwal kegiatan menjadi pelajaran dan
// melepas school_activity_id.
func (r *ScheduleRepository) RevertActivitySchedules(activityID int64) (int64, error) {
	res := r.db.Model(&models.Schedule{}).
		Where("school_activity_id = ?", activityID).
		Updates(map[string]interface{}{
			"type":               models.ScheduleTypeLesson,
			"school_activity_id": nil,
		})
	return res.RowsAffected, res.Error
}

// HasAnyDependentRecords memeriksa transaksi absensi/jurnal pada satu jadwal.
func (r *ScheduleRepository) HasAnyDependentRecords(scheduleID int64) (bool, error) {
	var exists bool
	err := r.db.Raw(`
		SELECT
			EXISTS (SELECT 1 FROM student_attendances WHERE schedule_id = ?) OR
			EXISTS (SELECT 1 FROM teacher_attendances WHERE schedule_id = ?) OR
			EXISTS (SELECT 1 FROM teaching_journals WHERE schedule_id = ?) OR
			EXISTS (SELECT 1 FROM journal_reminder_logs WHERE schedule_id = ?) OR
			EXISTS (
				SELECT 1 FROM activity_attendances aa
				JOIN schedules s ON s.school_activity_id = aa.school_activity_id
				WHERE s.id = ?
			)
	`, scheduleID, scheduleID, scheduleID, scheduleID, scheduleID).Scan(&exists).Error
	return exists, err
}

// HasActivityAttendance memeriksa apakah kegiatan dari jadwal ini sudah memiliki
// absensi kegiatan (skema aktual: activity_attendances.school_activity_id).
func (r *ScheduleRepository) HasActivityAttendance(scheduleID int64) (bool, error) {
	var exists bool
	err := r.db.Raw(`
		SELECT EXISTS (
			SELECT 1 FROM activity_attendances aa
			JOIN schedules s ON s.school_activity_id = aa.school_activity_id
			WHERE s.id = ?
		)
	`, scheduleID).Scan(&exists).Error
	return exists, err
}

func hydrateScheduleActivity(schedule *models.Schedule) {
	if schedule == nil || schedule.SchoolActivity == nil {
		return
	}
	name := schedule.SchoolActivity.Name
	schedule.ActivityName = &name
}
