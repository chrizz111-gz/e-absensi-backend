package services

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"e-absensi-backend/dto"
	"e-absensi-backend/models"
	"e-absensi-backend/repositories"
	"e-absensi-backend/utils"
)

type mockActivityRow struct {
	id        int64
	date      time.Time
	name      string
	startTime string
	endTime   string
	updatedAt time.Time
}

type mockScheduleRow struct {
	id               int64
	schoolActivityID int64
	classID          int64
	startTime        string
	endTime          string
}

type mockActivityDBState struct {
	mu               sync.Mutex
	activity         mockActivityRow
	schedules        []mockScheduleRow
	failScheduleErr  error
	committed        bool
	rolledBack       bool
	auditLoggedCount int
}

var (
	mockActivityDriverOnce sync.Once
	mockActivityDrivers    sync.Map
	mockActivityDriverSeq  int64
	mockActivitySeqMu      sync.Mutex
)

type mockActivitySQLDriver struct{}

func (d *mockActivitySQLDriver) Open(dsn string) (driver.Conn, error) {
	v, ok := mockActivityDrivers.Load(dsn)
	if !ok {
		return nil, fmt.Errorf("unknown mock dsn: %s", dsn)
	}
	return &mockActivityConn{state: v.(*mockActivityDBState)}, nil
}

type mockActivityConn struct {
	state *mockActivityDBState
}

func (c *mockActivityConn) Prepare(query string) (driver.Stmt, error) { return nil, nil }
func (c *mockActivityConn) Close() error                              { return nil }
func (c *mockActivityConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}
func (c *mockActivityConn) BeginTx(_ context.Context, _ driver.TxOptions) (driver.Tx, error) {
	return &mockActivityTx{state: c.state}, nil
}

func (c *mockActivityConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()

	if strings.Contains(query, `FROM "school_activities"`) {
		a := c.state.activity
		return &mockRows{
			cols: []string{"id", "date", "name", "start_time", "end_time", "created_by", "updated_at"},
			rows: [][]driver.Value{{a.id, a.date, a.name, a.startTime, a.endTime, nil, a.updatedAt}},
		}, nil
	}
	if strings.Contains(query, `FROM "school_activity_classes"`) {
		return &mockRows{cols: []string{"school_activity_id", "class_id"}, rows: nil}, nil
	}
	if strings.Contains(query, "activity_logs") {
		c.state.auditLoggedCount++
		return &mockRows{cols: []string{"id"}, rows: [][]driver.Value{{int64(1)}}}, nil
	}
	return &mockRows{cols: []string{"id"}, rows: nil}, nil
}

func (c *mockActivityConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()

	if strings.Contains(query, `UPDATE "school_activities"`) {
		// GORM alphabetical order of map keys: end_time, name, start_time, updated_at, followed by WHERE id, updated_at
		if len(args) >= 6 {
			c.state.activity.endTime = fmt.Sprint(args[0].Value)
			c.state.activity.name = fmt.Sprint(args[1].Value)
			c.state.activity.startTime = fmt.Sprint(args[2].Value)
			if t, ok := args[3].Value.(time.Time); ok {
				c.state.activity.updatedAt = t
			}
		}
		return driver.RowsAffected(1), nil
	}
	if strings.Contains(query, `UPDATE "schedules"`) {
		if c.state.failScheduleErr != nil {
			return nil, c.state.failScheduleErr
		}
		// GORM alphabetical order of map keys: end_time, start_time, updated_at, WHERE school_activity_id
		if len(args) >= 4 {
			newEnd := fmt.Sprint(args[0].Value)
			newStart := fmt.Sprint(args[1].Value)
			targetActID, _ := args[3].Value.(int64)
			var affected int64
			for i := range c.state.schedules {
				if c.state.schedules[i].schoolActivityID == targetActID {
					c.state.schedules[i].startTime = newStart
					c.state.schedules[i].endTime = newEnd
					affected++
				}
			}
			return driver.RowsAffected(affected), nil
		}
		return driver.RowsAffected(0), nil
	}
	if strings.Contains(query, "activity_logs") {
		c.state.auditLoggedCount++
		return driver.RowsAffected(1), nil
	}
	return driver.RowsAffected(1), nil
}

type mockActivityTx struct {
	state *mockActivityDBState
}

func (t *mockActivityTx) Commit() error {
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	t.state.committed = true
	return nil
}

func (t *mockActivityTx) Rollback() error {
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	t.state.rolledBack = true
	return nil
}

type mockRows struct {
	cols []string
	rows [][]driver.Value
	idx  int
}

func (r *mockRows) Columns() []string { return r.cols }
func (r *mockRows) Close() error      { return nil }
func (r *mockRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.idx])
	r.idx++
	return nil
}

func openMockActivityGormDB(t *testing.T, state *mockActivityDBState) *gorm.DB {
	t.Helper()
	mockActivityDriverOnce.Do(func() {
		sql.Register("mock_activity_pg", &mockActivitySQLDriver{})
	})
	mockActivitySeqMu.Lock()
	mockActivityDriverSeq++
	dsn := fmt.Sprintf("mock_activity_%d", mockActivityDriverSeq)
	mockActivitySeqMu.Unlock()
	mockActivityDrivers.Store(dsn, state)
	t.Cleanup(func() { mockActivityDrivers.Delete(dsn) })

	sqlDB, err := sql.Open("mock_activity_pg", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	db, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
	}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

func TestUpdateSchoolActivitySyncsSchedulesMultiClass_T04_11(t *testing.T) {
	initialUpdatedAt := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	fixedNow := time.Date(2026, 12, 30, 11, 0, 0, 0, time.UTC)
	actDate := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)

	state := &mockActivityDBState{
		activity: mockActivityRow{
			id:        10,
			date:      actDate,
			name:      "Kegiatan Lama",
			startTime: "17:00:00",
			endTime:   "18:30:00",
			updatedAt: initialUpdatedAt,
		},
		schedules: []mockScheduleRow{
			{id: 101, schoolActivityID: 10, classID: 1, startTime: "17:00:00", endTime: "18:30:00"},
			{id: 102, schoolActivityID: 10, classID: 2, startTime: "17:00:00", endTime: "18:30:00"},
			{id: 103, schoolActivityID: 99, classID: 3, startTime: "07:00:00", endTime: "08:30:00"},
		},
	}
	db := openMockActivityGormDB(t, state)
	svc := &ScheduleService{
		db:         db,
		activities: repositories.NewSchoolActivityRepository(db),
		schedules:  repositories.NewScheduleRepository(db),
		audit:      NewAuditLogger(),
		now:        func() time.Time { return fixedNow },
	}

	newName := "Kegiatan Baru"
	newStart := "15:00"
	newEnd := "17:20"
	resp, err := svc.UpdateSchoolActivity(context.Background(), 1, 10, dto.UpdateSchoolActivityRequest{
		Name:      &newName,
		StartTime: &newStart,
		EndTime:   &newEnd,
		UpdatedAt: &initialUpdatedAt,
	})
	require.NoError(t, err)
	require.NotNil(t, resp)

	assert.True(t, state.committed)
	assert.False(t, state.rolledBack)
	assert.Equal(t, 1, state.auditLoggedCount)
	assert.Equal(t, "Kegiatan Baru", resp.Name)
	assert.Equal(t, "15:00", resp.StartTime)
	assert.Equal(t, "17:20", resp.EndTime)

	// Seluruh baris schedules milik kegiatan id=10 ikut berubah, jadwal lain tidak tersentuh
	assert.Equal(t, "15:00", state.schedules[0].startTime)
	assert.Equal(t, "17:20", state.schedules[0].endTime)
	assert.Equal(t, "15:00", state.schedules[1].startTime)
	assert.Equal(t, "17:20", state.schedules[1].endTime)
	assert.Equal(t, "07:00:00", state.schedules[2].startTime)
	assert.Equal(t, "08:30:00", state.schedules[2].endTime)

	// Pastikan toScheduleResponse menampilkan nama dan jam baru secara konsisten
	schedResp := toScheduleResponse(&models.Schedule{
		ID:               state.schedules[0].id,
		ScheduleDate:     actDate,
		StartTime:        state.schedules[0].startTime,
		EndTime:          state.schedules[0].endTime,
		ClassID:          state.schedules[0].classID,
		ScheduleType:     models.ScheduleTypeActivity,
		SchoolActivityID: &state.activity.id,
		SchoolActivity: &models.SchoolActivity{
			ID:        state.activity.id,
			Date:      actDate,
			Name:      state.activity.name,
			StartTime: state.activity.startTime,
			EndTime:   state.activity.endTime,
		},
	})
	require.NotNil(t, schedResp.ActivityName)
	assert.Equal(t, "Kegiatan Baru", *schedResp.ActivityName)
	assert.Equal(t, "15:00", schedResp.StartTime)
	assert.Equal(t, "17:20", schedResp.EndTime)
}

func TestUpdateSchoolActivityRollbackOnScheduleConflictOrInvalidTime_T04_11(t *testing.T) {
	initialUpdatedAt := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	actDate := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)

	// 1. Kegagalan update di schedules (mis. bentrok slot 23505) -> transaksi di-rollback
	stateConflict := &mockActivityDBState{
		activity: mockActivityRow{
			id:        10,
			date:      actDate,
			name:      "Kegiatan Lama",
			startTime: "17:00:00",
			endTime:   "18:30:00",
			updatedAt: initialUpdatedAt,
		},
		schedules: []mockScheduleRow{
			{id: 101, schoolActivityID: 10, classID: 1, startTime: "17:00:00", endTime: "18:30:00"},
		},
		failScheduleErr: &pgconn.PgError{Code: "23505", ConstraintName: "uq_schedules_class_slot"},
	}
	dbConflict := openMockActivityGormDB(t, stateConflict)
	svcConflict := &ScheduleService{
		db:         dbConflict,
		activities: repositories.NewSchoolActivityRepository(dbConflict),
		schedules:  repositories.NewScheduleRepository(dbConflict),
		audit:      NewAuditLogger(),
		now:        time.Now,
	}

	newStart := "15:00"
	newEnd := "17:20"
	_, err := svcConflict.UpdateSchoolActivity(context.Background(), 1, 10, dto.UpdateSchoolActivityRequest{
		StartTime: &newStart,
		EndTime:   &newEnd,
		UpdatedAt: &initialUpdatedAt,
	})
	require.Error(t, err)
	assert.Equal(t, utils.CodeScheduleSlotConflict, asAppError(err).Code)
	assert.True(t, stateConflict.rolledBack)
	assert.False(t, stateConflict.committed)
	assert.Equal(t, "17:00:00", stateConflict.schedules[0].startTime)
	assert.Equal(t, "18:30:00", stateConflict.schedules[0].endTime)

	// 2. Validasi end_time <= start_time -> tolak 422 dan rollback
	stateInvalidTime := &mockActivityDBState{
		activity: mockActivityRow{
			id:        10,
			date:      actDate,
			name:      "Kegiatan Lama",
			startTime: "17:00:00",
			endTime:   "18:30:00",
			updatedAt: initialUpdatedAt,
		},
		schedules: []mockScheduleRow{
			{id: 101, schoolActivityID: 10, classID: 1, startTime: "17:00:00", endTime: "18:30:00"},
		},
	}
	dbInvalid := openMockActivityGormDB(t, stateInvalidTime)
	svcInvalid := &ScheduleService{
		db:         dbInvalid,
		activities: repositories.NewSchoolActivityRepository(dbInvalid),
		schedules:  repositories.NewScheduleRepository(dbInvalid),
		audit:      NewAuditLogger(),
		now:        time.Now,
	}

	badStart := "17:20"
	badEnd := "15:00"
	_, err = svcInvalid.UpdateSchoolActivity(context.Background(), 1, 10, dto.UpdateSchoolActivityRequest{
		StartTime: &badStart,
		EndTime:   &badEnd,
		UpdatedAt: &initialUpdatedAt,
	})
	require.Error(t, err)
	assert.Equal(t, utils.CodeValidation, asAppError(err).Code)
	assert.True(t, stateInvalidTime.rolledBack)
	assert.False(t, stateInvalidTime.committed)
	assert.Equal(t, "17:00:00", stateInvalidTime.schedules[0].startTime)

	// 3. Stale updated_at -> 409 STALE_DATA
	staleTime := initialUpdatedAt.Add(-time.Minute)
	_, err = svcInvalid.UpdateSchoolActivity(context.Background(), 1, 10, dto.UpdateSchoolActivityRequest{
		StartTime: &newStart,
		EndTime:   &newEnd,
		UpdatedAt: &staleTime,
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, utils.ErrStaleData) || asAppError(err).Code == utils.CodeStaleData)
}
