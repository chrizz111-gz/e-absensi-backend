package controllers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"e-absensi-backend/dto"
	"e-absensi-backend/services"
	"e-absensi-backend/utils"
)

// ActivityLogController menangani endpoint GET /api/v1/activity-logs & /:id (Epic 13).
type ActivityLogController struct {
	db *gorm.DB
}

// NewActivityLogController membuat instance ActivityLogController.
func NewActivityLogController(db *gorm.DB) *ActivityLogController {
	return &ActivityLogController{db: db}
}

// List menangani GET /api/v1/activity-logs.
func (ctrl *ActivityLogController) List(c *gin.Context) {
	page, limit, ok := parsePageAndLimit(c)
	if !ok {
		return
	}
	items, total, err := services.ListActivityLogs(
		c.Request.Context(),
		ctrl.db,
		page,
		limit,
		strings.TrimSpace(c.Query("epic_source")),
		strings.TrimSpace(c.Query("event_code")),
	)
	if err != nil {
		c.Error(err)
		return
	}
	totalPages := 0
	if total > 0 {
		totalPages = int((total + int64(limit) - 1) / int64(limit))
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar log aktivitas berhasil diambil", gin.H{
		"items": items,
		"meta": dto.PaginationResponse{
			Page:       page,
			Limit:      limit,
			Total:      total,
			TotalPages: totalPages,
		},
	})
}

// Get menangani GET /api/v1/activity-logs/:id (mengembalikan 404 LOG_NOT_FOUND bila tidak ada).
func (ctrl *ActivityLogController) Get(c *gin.Context) {
	id, ok := parseUserID(c)
	if !ok {
		return
	}
	rec, err := services.GetActivityLogByID(c.Request.Context(), ctrl.db, id)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Detail log aktivitas berhasil diambil", rec)
}
