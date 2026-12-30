package dto

import "time"

type SubmitDispensationPayload struct {
	StudentIDs      []int64 `json:"student_ids"`
	StudentID       *int64  `json:"student_id"`
	Date            string  `json:"date"`
	StartTime       string  `json:"start_time"`
	EndTime         string  `json:"end_time"`
	Reason          string  `json:"reason"`
	EvidenceFileURL string  `json:"evidence_file_url"`
}

type ReviewDispensationPayload struct {
	Note            string `json:"note"`
	RejectionReason string `json:"rejection_reason"`
}

type DispensationResponse struct {
	ID              int64                 `json:"id"`
	StudentID       int64                 `json:"student_id"`
	Student         *StudentSummary       `json:"student,omitempty"`
	ClassID         int64                 `json:"class_id"`
	Class           *ScheduleClassSummary `json:"class,omitempty"`
	Date            string                `json:"date"`
	Reason          string                `json:"reason"`
	EvidenceFileURL string                `json:"evidence_file_url"`
	Status          string                `json:"status"`
	ReviewedBy      *int64                `json:"reviewed_by,omitempty"`
	ReviewerName    *string               `json:"reviewer_name,omitempty"`
	ReviewedAt      *time.Time            `json:"reviewed_at,omitempty"`
	CreatedAt       time.Time             `json:"created_at"`
	UpdatedAt       time.Time             `json:"updated_at"`
}

type DispensationListFilter struct {
	Page      int
	Limit     int
	Date      string
	DateFrom  string
	DateTo    string
	ClassID   *int64
	StudentID *int64
	Status    string
}

type DispensationListResponse struct {
	Items []DispensationResponse `json:"items"`
	Meta  PaginationResponse     `json:"meta"`
}
