package controllers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"e-absensi-backend/services"
	"e-absensi-backend/utils"
)

// NotificationController menangani endpoint Epic 12 (In-App Notification).
type NotificationController struct {
	svc *services.NotificationService
}

func NewNotificationController(svc *services.NotificationService) *NotificationController {
	return &NotificationController{svc: svc}
}

// List menangani GET /api/v1/notifications.
func (h *NotificationController) List(c *gin.Context) {
	userID, ok := currentActorID(c)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(strings.TrimSpace(c.DefaultQuery("page", "1")))
	perPageRaw := strings.TrimSpace(c.Query("per_page"))
	if perPageRaw == "" {
		perPageRaw = strings.TrimSpace(c.DefaultQuery("limit", "20"))
	}
	perPage, _ := strconv.Atoi(perPageRaw)
	unreadOnly := strings.EqualFold(strings.TrimSpace(c.Query("unread_only")), "true")

	result, err := h.svc.List(c.Request.Context(), userID, page, perPage, unreadOnly)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Daftar notifikasi berhasil diambil", result)
}

// UnreadCount menangani GET /api/v1/notifications/unread-count.
func (h *NotificationController) UnreadCount(c *gin.Context) {
	userID, ok := currentActorID(c)
	if !ok {
		return
	}
	result, err := h.svc.UnreadCount(c.Request.Context(), userID)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Jumlah notifikasi belum dibaca berhasil diambil", result)
}

// MarkRead menangani PATCH /api/v1/notifications/:id/read.
func (h *NotificationController) MarkRead(c *gin.Context) {
	userID, ok := currentActorID(c)
	if !ok {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		c.Error(utils.ErrNotificationNotFound)
		return
	}
	result, err := h.svc.MarkRead(c.Request.Context(), userID, id)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Notifikasi ditandai sudah dibaca", result)
}

// MarkAllRead menangani PATCH /api/v1/notifications/read-all.
func (h *NotificationController) MarkAllRead(c *gin.Context) {
	userID, ok := currentActorID(c)
	if !ok {
		return
	}
	updated, err := h.svc.MarkAllRead(c.Request.Context(), userID)
	if err != nil {
		c.Error(err)
		return
	}
	utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Semua notifikasi ditandai sudah dibaca", gin.H{
		"updated_count": updated,
	})
}
