package services

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/utils"
)

// DashboardService menangani Epic 14 (GET /dashboard/summary).
type DashboardService struct {
	db  *gorm.DB
	now func() time.Time
}

func NewDashboardService(db *gorm.DB) *DashboardService {
	return &DashboardService{
		db:  db,
		now: time.Now,
	}
}

// GetSummary mengembalikan active_roles, today_holiday, dan staff_summary terfilter RBAC (F14.5).
func (s *DashboardService) GetSummary(ctx context.Context, actorRoles []string) (*dto.DashboardSummaryResponse, error) {
	now := s.now().In(jakartaLocation())
	todayStr := now.Format(dateFormatYYYYMMDD)

	rolesCopy := make([]string, len(actorRoles))
	copy(rolesCopy, actorRoles)

	resp := &dto.DashboardSummaryResponse{
		ActiveRoles: rolesCopy,
	}

	var holiday models.SchoolHoliday
	err := s.db.WithContext(ctx).
		Where("date = ? AND is_active = true", todayStr).
		First(&holiday).Error
	if err == nil && holiday.ID > 0 {
		resp.TodayHoliday = &dto.DashboardHolidayBanner{
			ID:     holiday.ID,
			Date:   holiday.Date.Format(dateFormatYYYYMMDD),
			Name:   holiday.Name,
			Source: holiday.Source,
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, utils.ErrInternal
	}

	isAdminOrKurikulum := hasAnyRole(actorRoles, models.RoleAdmin, models.RoleWakaKurikulum)
	isKesiswaan := hasAnyRole(actorRoles, models.RoleWakaKesiswaan)

	if isAdminOrKurikulum || isKesiswaan {
		summary := &dto.DashboardStaffSummary{}

		var alphaCount int64
		if err := s.db.WithContext(ctx).Table("student_attendances sa").
			Joins("JOIN schedules sc ON sc.id = sa.schedule_id").
			Where("sc.date = ? AND sc.type = ? AND sa.status = ?", todayStr, models.ScheduleTypeLesson, models.StudentAttendanceStatusAlpha).
			Distinct("sa.student_id").
			Count(&alphaCount).Error; err != nil {
			return nil, utils.ErrInternal
		}
		summary.AlphaStudentsToday = &alphaCount

		if isAdminOrKurikulum {
			var unconfirmed int64
			if resp.TodayHoliday == nil {
				nowTimeStr := now.Format("15:04:05")
				if err := s.db.WithContext(ctx).Table("schedules sc").
					Joins("LEFT JOIN teacher_attendances ta ON ta.schedule_id = sc.id").
					Where("sc.date = ? AND sc.type = ? AND sc.start_time <= ?::time AND ta.id IS NULL", todayStr, models.ScheduleTypeLesson, nowTimeStr).
					Distinct("sc.teacher_id").
					Count(&unconfirmed).Error; err != nil {
					return nil, utils.ErrInternal
				}
			}
			summary.UnconfirmedTeachersToday = &unconfirmed
		}

		var activitiesCount int64
		if err := s.db.WithContext(ctx).Table("school_activities").
			Where("date = ?", todayStr).
			Count(&activitiesCount).Error; err != nil {
			return nil, utils.ErrInternal
		}
		summary.SchoolActivitiesToday = &activitiesCount

		resp.StaffSummary = summary
	}

	return resp, nil
}
