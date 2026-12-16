package dto

type DashboardHolidayBanner struct {
	ID     int64  `json:"id"`
	Date   string `json:"date"`
	Name   string `json:"name"`
	Source string `json:"source"`
}

type DashboardStaffSummary struct {
	AlphaStudentsToday       *int64 `json:"alpha_students_today,omitempty"`
	UnconfirmedTeachersToday *int64 `json:"unconfirmed_teachers_today,omitempty"`
	SchoolActivitiesToday    *int64 `json:"school_activities_today,omitempty"`
}

type DashboardSummaryResponse struct {
	ActiveRoles  []string                `json:"active_roles"`
	TodayHoliday *DashboardHolidayBanner `json:"today_holiday"`
	StaffSummary *DashboardStaffSummary  `json:"staff_summary,omitempty"`
}
