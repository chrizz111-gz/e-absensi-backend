package services

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/utils"
)

func TestToAcademicYearResponseIncludesSemester2StartDate(t *testing.T) {
	start := time.Date(2026, 7, 13, 0, 0, 0, 0, time.UTC)
	sem2 := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, 6, 18, 0, 0, 0, 0, time.UTC)

	year := &models.AcademicYear{
		ID:                 1,
		Name:               "2026/2027",
		Semester:           models.Semester1,
		StartDate:          start,
		Semester2StartDate: &sem2,
		EndDate:            &end,
		IsActive:           true,
	}

	resp := toAcademicYearResponse(year)
	assert.Equal(t, "2026-07-13", resp.StartDate)
	require.NotNil(t, resp.Semester2StartDate)
	assert.Equal(t, "2027-01-04", *resp.Semester2StartDate)
	require.NotNil(t, resp.EndDate)
	assert.Equal(t, "2027-06-18", *resp.EndDate)

	yearNoSem2 := &models.AcademicYear{
		ID:        2,
		Name:      "2025/2026",
		Semester:  models.Semester2,
		StartDate: start,
		IsActive:  false,
	}
	respNoSem2 := toAcademicYearResponse(yearNoSem2)
	assert.Nil(t, respNoSem2.Semester2StartDate)
	assert.Nil(t, respNoSem2.EndDate)
}

func TestAcademicYearCreateValidationSemester2StartDate(t *testing.T) {
	svc := &AcademicYearService{}
	ctx := context.Background()

	sem2BeforeStart := "2026-07-01"
	endValid := "2027-06-18"
	_, err := svc.Create(ctx, 1, dto.CreateAcademicYearRequest{
		Name:               "2026/2027",
		Semester:           models.Semester1,
		StartDate:          "2026-07-13",
		Semester2StartDate: &sem2BeforeStart,
		EndDate:            &endValid,
	})
	require.Error(t, err)
	assert.Equal(t, utils.CodeValidation, asAppError(err).Code)

	sem2AfterEnd := "2027-06-18"
	_, err = svc.Create(ctx, 1, dto.CreateAcademicYearRequest{
		Name:               "2026/2027",
		Semester:           models.Semester1,
		StartDate:          "2026-07-13",
		Semester2StartDate: &sem2AfterEnd,
		EndDate:            &endValid,
	})
	require.Error(t, err)
	assert.Equal(t, utils.CodeValidation, asAppError(err).Code)

	endEqualStart := "2026-07-13"
	_, err = svc.Create(ctx, 1, dto.CreateAcademicYearRequest{
		Name:      "2026/2027",
		Semester:  models.Semester1,
		StartDate: "2026-07-13",
		EndDate:   &endEqualStart,
	})
	require.Error(t, err)
	assert.Equal(t, utils.CodeValidation, asAppError(err).Code)
}

func TestEffectiveFromDateSemester1AndNoEndDate(t *testing.T) {
	start := time.Date(2026, 7, 13, 0, 0, 0, 0, time.UTC)
	sem2 := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, 6, 18, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)

	yearNoEnd := &models.AcademicYear{
		ID:        1,
		Semester:  models.Semester1,
		StartDate: start,
		EndDate:   nil,
		IsActive:  true,
	}
	_, _, err := effectiveFromDate(nil, yearNoEnd, now)
	require.Error(t, err)
	assert.Equal(t, utils.ErrAcademicYearInactiveOrNoEndDate.Code, asAppError(err).Code)

	yearInactive := &models.AcademicYear{
		ID:        2,
		Semester:  models.Semester1,
		StartDate: start,
		EndDate:   &end,
		IsActive:  false,
	}
	_, _, err = effectiveFromDate(nil, yearInactive, now)
	require.Error(t, err)
	assert.Equal(t, utils.ErrAcademicYearInactiveOrNoEndDate.Code, asAppError(err).Code)

	yearSem1 := &models.AcademicYear{
		ID:                 3,
		Semester:           models.Semester1,
		StartDate:          start,
		Semester2StartDate: &sem2,
		EndDate:            &end,
		IsActive:           true,
	}
	from, to, err := effectiveFromDate(nil, yearSem1, now)
	require.NoError(t, err)
	assert.Equal(t, "2026-07-13", from.Format(dateFormatYYYYMMDD))
	assert.Equal(t, "2027-01-03", to.Format(dateFormatYYYYMMDD))

	yearSem2 := &models.AcademicYear{
		ID:                 4,
		Semester:           models.Semester2,
		StartDate:          start,
		Semester2StartDate: &sem2,
		EndDate:            &end,
		IsActive:           true,
	}
	from, to, err = effectiveFromDate(nil, yearSem2, now)
	require.NoError(t, err)
	assert.Equal(t, "2027-01-04", from.Format(dateFormatYYYYMMDD))
	assert.Equal(t, "2027-06-18", to.Format(dateFormatYYYYMMDD))
}

func TestParseGradePromotionDates(t *testing.T) {
	_, _, _, err := parseGradePromotionDates(dto.MigrationRunRequest{
		NewStartDate: "2027-07-12",
	})
	require.Error(t, err)
	assert.Equal(t, utils.CodeValidation, asAppError(err).Code)

	_, _, _, err = parseGradePromotionDates(dto.MigrationRunRequest{
		NewStartDate:          "2027-07-12",
		NewSemester2StartDate: "2027-07-12",
		NewEndDate:            "2028-06-16",
	})
	require.Error(t, err)
	assert.Equal(t, utils.CodeValidation, asAppError(err).Code)

	_, _, _, err = parseGradePromotionDates(dto.MigrationRunRequest{
		NewStartDate:          "2027-07-12",
		NewSemester2StartDate: "2028-01-03",
		NewEndDate:            "2028-01-03",
	})
	require.Error(t, err)
	assert.Equal(t, utils.CodeValidation, asAppError(err).Code)

	s, s2, e, err := parseGradePromotionDates(dto.MigrationRunRequest{
		NewStartDate:          "2027-07-12",
		NewSemester2StartDate: "2028-01-03",
		NewEndDate:            "2028-06-16",
	})
	require.NoError(t, err)
	assert.Equal(t, "2027-07-12", s.Format(dateFormatYYYYMMDD))
	assert.Equal(t, "2028-01-03", s2.Format(dateFormatYYYYMMDD))
	assert.Equal(t, "2028-06-16", e.Format(dateFormatYYYYMMDD))
}
