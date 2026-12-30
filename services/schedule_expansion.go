package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"e-absensi-backend/models"
	"e-absensi-backend/repositories"
	"e-absensi-backend/utils"
)

var dayNames = map[int16]string{
	1: "Senin",
	2: "Selasa",
	3: "Rabu",
	4: "Kamis",
	5: "Jumat",
	6: "Sabtu",
}

func dayName(day int16) string {
	if name, ok := dayNames[day]; ok {
		return name
	}
	return ""
}

func semesterNumber(year *models.AcademicYear) int16 {
	if year != nil && year.Semester == models.Semester2 {
		return models.Semester2
	}
	return models.Semester1
}

func validateSemester(value int16) error {
	if value != 1 && value != 2 {
		return validationError("semester", utils.FieldInvalidStatus, "semester harus 1 atau 2")
	}
	return nil
}

func parseWeeklyDay(raw string) (int16, bool) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	normalized = strings.ReplaceAll(normalized, ".", "")
	normalized = strings.ReplaceAll(normalized, "'", "")
	switch normalized {
	case "senin", "monday", "mon", "1":
		return 1, true
	case "selasa", "tuesday", "tue", "tues", "2":
		return 2, true
	case "rabu", "wednesday", "wed", "3":
		return 3, true
	case "kamis", "thursday", "thu", "thur", "thurs", "4":
		return 4, true
	case "jumat", "jumaat", "friday", "fri", "5":
		return 5, true
	case "sabtu", "saturday", "sat", "6":
		return 6, true
	default:
		return 0, false
	}
}

func parseImportTime(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	if normalized, ok := normalizeTimeHHMM(trimmed); ok {
		return normalized, true
	}
	for _, layout := range []string{"3:04 PM", "3:04PM", "15.04", "15.04.05"} {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t.Format(timeFormatHHMM), true
		}
	}
	numeric := strings.ReplaceAll(trimmed, ",", ".")
	if value, err := strconv.ParseFloat(numeric, 64); err == nil && value >= 0 {
		fraction := value
		if value >= 1 {
			fraction = value - math.Floor(value)
		}
		totalMinutes := int(math.Round(fraction * 24 * 60))
		totalMinutes %= 24 * 60
		return fmt.Sprintf("%02d:%02d", totalMinutes/60, totalMinutes%60), true
	}
	return "", false
}

func yearEndDate(year *models.AcademicYear) (time.Time, error) {
	if year == nil || !year.IsActive || year.EndDate == nil {
		return time.Time{}, utils.ErrAcademicYearInactiveOrNoEndDate
	}
	end := truncateDate(*year.EndDate)
	if semesterNumber(year) == models.Semester1 && year.Semester2StartDate != nil {
		sem1End := truncateDate(*year.Semester2StartDate).AddDate(0, 0, -1)
		if sem1End.Before(end) {
			end = sem1End
		}
	}
	return end, nil
}

func truncateDate(value time.Time) time.Time {
	value = value.In(jakartaLocation())
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}

func effectiveFromDate(raw *string, year *models.AcademicYear, now time.Time) (time.Time, time.Time, error) {
	if year == nil {
		return time.Time{}, time.Time{}, utils.ErrAcademicYearNotFound
	}
	end, err := yearEndDate(year)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	start := truncateDate(year.StartDate)
	if semesterNumber(year) == models.Semester2 && year.Semester2StartDate != nil {
		sem2Start := truncateDate(*year.Semester2StartDate)
		if sem2Start.After(start) {
			start = sem2Start
		}
	}

	var from time.Time
	if raw != nil && strings.TrimSpace(*raw) != "" {
		parsed, err := parseDateField("effective_from_date", strings.TrimSpace(*raw))
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		from = truncateDate(parsed)
	} else {
		from = truncateDate(now)
		if start.After(from) {
			from = start
		}
	}
	if from.Before(start) {
		from = start
	}
	return from, end, nil
}

func scheduleConflictsWithList(existing []models.Schedule, classID, teacherID int64, date time.Time, startTime, endTime string) bool {
	for i := range existing {
		row := &existing[i]
		if !sameDate(row.ScheduleDate, date) {
			continue
		}
		if row.ClassID != classID && row.TeacherID != teacherID {
			continue
		}
		rowStart := normalizeTimeDB(row.StartTime)
		rowEnd := normalizeTimeDB(row.EndTime)
		if rowStart < endTime && rowEnd > startTime {
			return true
		}
	}
	return false
}

// expandTemplateSchedulesTx meng-generate baris schedules dari satu pola aktif
// pada rentang tanggal, melewati hari libur aktif dan slot yang sudah terisi.
func (s *ScheduleService) expandTemplateSchedulesTx(
	ctx context.Context,
	tx *gorm.DB,
	template *models.ScheduleTemplate,
	from, to time.Time,
	actorID int64,
) (int64, error) {
	if template == nil || !template.IsActive || template.DayOfWeek < 1 || template.DayOfWeek > 6 {
		return 0, nil
	}
	from = truncateDate(from)
	to = truncateDate(to)
	if to.Before(from) {
		return 0, nil
	}

	txSchedules := s.schedules.WithTx(tx)
	txHolidays := s.holidays.WithTx(tx)

	holidaySet, err := txHolidays.ActiveDateSet(from, to)
	if err != nil {
		return 0, err
	}
	existing, err := txSchedules.ListExistingForExpansion(template.ClassID, template.TeacherID, from, to)
	if err != nil {
		return 0, err
	}

	startTime := normalizeTimeDB(template.StartTime)
	endTime := normalizeTimeDB(template.EndTime)
	rows := make([]models.Schedule, 0)
	now := s.now()
	createdBy := actorID
	for date := from; !date.After(to); date = date.AddDate(0, 0, 1) {
		if int16(date.Weekday()) != template.DayOfWeek {
			continue
		}
		if _, isHoliday := holidaySet[date.Format(dateFormatYYYYMMDD)]; isHoliday {
			continue
		}
		if scheduleConflictsWithList(existing, template.ClassID, template.TeacherID, date, startTime, endTime) {
			continue
		}
		var createdByPtr *int64
		if createdBy > 0 {
			id := createdBy
			createdByPtr = &id
		}
		templateID := template.ID
		row := models.Schedule{
			ScheduleDate: date,
			StartTime:    startTime,
			EndTime:      endTime,
			ClassID:      template.ClassID,
			SubjectID:    template.SubjectID,
			TeacherID:    template.TeacherID,
			ScheduleType: models.ScheduleTypeLesson,
			TemplateID:   &templateID,
			CreatedBy:    createdByPtr,
			UpdatedAt:    now,
		}
		rows = append(rows, row)
		existing = append(existing, row)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return txSchedules.BatchInsertIgnoreConflict(rows)
}

// regenerateDateTx membuat ulang jadwal pelajaran untuk satu tanggal dari
// seluruh pola aktif pada tahun ajaran/semester yang mencakup tanggal itu.
func (s *ScheduleService) regenerateDateTx(ctx context.Context, tx *gorm.DB, date time.Time, actorID int64) (int64, error) {
	today := truncateDate(s.now().In(jakartaLocation()))
	if truncateDate(date).Before(today) {
		return 0, nil
	}
	txYears := s.years.WithTx(tx)
	year, err := txYears.FindContainingDate(date)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return 0, nil
		}
		return 0, err
	}

	txTemplates := s.templates.WithTx(tx)
	day := int16(truncateDate(date).Weekday())
	if day < 1 || day > 6 {
		return 0, nil
	}
	templates, err := txTemplates.ListActiveByDay(year.ID, semesterNumber(year), day)
	if err != nil {
		return 0, err
	}
	var generated int64
	for i := range templates {
		count, err := s.expandTemplateSchedulesTx(ctx, tx, &templates[i], date, date, actorID)
		if err != nil {
			return generated, err
		}
		generated += count
	}
	return generated, nil
}

func validateTemplateReferencesTx(tx *gorm.DB, classID, subjectID, teacherID int64) error {
	classRepo := repositories.NewClassRepository(tx)
	subjectRepo := repositories.NewSubjectRepository(tx)
	teacherRepo := repositories.NewTeacherRepository(tx)
	userRepo := repositories.NewUserRepository(tx)

	classObj, err := classRepo.FindByID(classID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return utils.ErrClassNotFound
		}
		return utils.ErrInternal
	}
	if !classObj.IsActive {
		return validationError("class_id", utils.FieldClassInactive, "Kelas harus berstatus aktif")
	}

	subjectObj, err := subjectRepo.FindByID(subjectID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return utils.ErrSubjectNotFound
		}
		return utils.ErrInternal
	}
	if !subjectObj.IsActive {
		return validationError("subject_id", utils.FieldSubjectInactive, "Mata pelajaran harus berstatus aktif")
	}

	teacherObj, err := teacherRepo.FindByID(teacherID)
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return utils.ErrTeacherNotFound
		}
		return utils.ErrInternal
	}
	if teacherObj.User.ID == 0 || !teacherObj.User.IsActive {
		return validationError("teacher_id", utils.FieldInvalidStatus, "Akun guru sedang tidak aktif")
	}
	roles, err := userRepo.GetRoles(teacherObj.UserID)
	if err != nil {
		return utils.ErrInternal
	}
	if !hasRole(roles, models.RoleGuruMapel) {
		return utils.ErrAccountNotTeacherRole.WithField("teacher_id", utils.CodeAccountNotTeacherRole, "Akun guru harus memiliki role guru_mapel")
	}
	return nil
}
