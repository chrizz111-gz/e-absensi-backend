package models

import (
	"encoding/json"
	"time"
)

const (
	NotificationTypeJournalReminder      = "JOURNAL_REMINDER"
	NotificationTypeAlphaWarning         = "ALPHA_WARNING"
	NotificationTypeScheduleToActivity   = "SCHEDULE_TO_ACTIVITY"
	NotificationTypeActivityCancelled    = "ACTIVITY_CANCELLED"
	NotificationTypeLeaveRequestApproved = "LEAVE_REQUEST_APPROVED"
	NotificationTypeLeaveRequestRejected = "LEAVE_REQUEST_REJECTED"
	NotificationTypeDispensationApproved = "DISPENSATION_APPROVED"
	NotificationTypeDispensationRejected = "DISPENSATION_REJECTED"
	NotificationTypeClassInvite          = "CLASS_INVITE"
	NotificationTypeSiswaIntiAssigned    = "SISWA_INTI_ASSIGNED"
	NotificationTypeSiswaIntiRevoked     = "SISWA_INTI_REVOKED"
	NotificationTypeExportCompleted      = "EXPORT_COMPLETED"
	NotificationTypeExportFailed         = "EXPORT_FAILED"
)

// Notification merepresentasikan satu notifikasi in-app untuk user (Epic 12).
type Notification struct {
	ID             string          `gorm:"column:id;type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	UserID         int64           `gorm:"column:user_id;not null" json:"user_id"`
	Type           string          `gorm:"column:type;type:varchar(40);not null" json:"type"`
	Title          string          `gorm:"column:title;type:varchar(200);not null" json:"title"`
	Message        string          `gorm:"column:message;type:text;not null" json:"message"`
	LinkURL        *string         `gorm:"column:link_url;type:varchar(500)" json:"link_url"`
	Metadata       json.RawMessage `gorm:"column:metadata;type:jsonb" json:"metadata,omitempty"`
	IdempotencyKey string          `gorm:"column:idempotency_key;type:varchar(200);not null" json:"idempotency_key"`
	IsRead         bool            `gorm:"column:is_read;not null;default:false" json:"is_read"`
	ReadAt         *time.Time      `gorm:"column:read_at" json:"read_at"`
	CreatedAt      time.Time       `gorm:"column:created_at;not null;autoCreateTime" json:"created_at"`
}

func (Notification) TableName() string {
	return "notifications"
}
