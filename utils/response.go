package utils

import "github.com/gin-gonic/gin"

// Kode standar response envelope (dipakai React & Flutter untuk branching).
const (
	CodeSuccess      = "SUCCESS"
	CodeCreated      = "CREATED"
	CodeUserList     = "USER_LIST"
	CodeValidation   = "VALIDATION_ERROR"
	CodeUnauthorized = "UNAUTHORIZED"
	CodeForbidden    = "FORBIDDEN"
	CodeConflict     = "CONFLICT"
	CodeNotFound     = "NOT_FOUND"
	CodeInternal     = "INTERNAL_ERROR"

	CodeStaleData              = "STALE_DATA"
	CodeLastAdminProtected     = "LAST_ADMIN_PROTECTED"
	CodeSelfActionForbidden    = "SELF_ACTION_FORBIDDEN"
	CodeAccountHasHistory      = "ACCOUNT_HAS_HISTORY"
	CodeAccountNotFound        = "ACCOUNT_NOT_FOUND"
	CodeEmailAlreadyExists     = "EMAIL_ALREADY_EXISTS"
	CodeAccountAlreadyInactive = "ACCOUNT_ALREADY_INACTIVE"
	CodeAccountAlreadyActive   = "ACCOUNT_ALREADY_ACTIVE"
	CodeRoleNotAssignable      = "ROLE_NOT_ASSIGNABLE"
	CodeInvalidRoleCombination = "INVALID_ROLE_COMBINATION"
	CodeAccountTypeNotEditable = "ACCOUNT_TYPE_NOT_EDITABLE"

	// Epic 3 - Master Data Management
	CodeAcademicYearNotFound             = "ACADEMIC_YEAR_NOT_FOUND"
	CodeAcademicYearInUse                = "ACADEMIC_YEAR_IN_USE"
	CodeAcademicYearAlreadyExists        = "ACADEMIC_YEAR_ALREADY_EXISTS"
	CodeAcademicYearInactiveOrNoEndDate  = "ACADEMIC_YEAR_INACTIVE_OR_NO_END_DATE"
	CodeSubjectNotFound           = "SUBJECT_NOT_FOUND"
	CodeSubjectInUse              = "SUBJECT_IN_USE"
	CodeSubjectAlreadyExists      = "SUBJECT_ALREADY_EXISTS"
	CodeClassNotFound             = "CLASS_NOT_FOUND"
	CodeClassInUse                = "CLASS_IN_USE"
	CodeClassAlreadyExists        = "CLASS_ALREADY_EXISTS"
	CodeTeacherNotFound           = "TEACHER_NOT_FOUND"
	CodeTeacherAlreadyExists      = "TEACHER_PROFILE_ALREADY_EXISTS"
	CodeNIPAlreadyExists          = "NIP_ALREADY_EXISTS"
	CodeAccountNotTeacherRole     = "ACCOUNT_NOT_TEACHER_ROLE"
	CodeRoleInUseActiveSchedule   = "ROLE_IN_USE_ACTIVE_SCHEDULE"
	CodeStudentNotFound           = "STUDENT_NOT_FOUND"

	// Epic 4 - Schedule Management
	CodeImportFileInvalid        = "IMPORT_FILE_INVALID"
	CodeImportNotValidated       = "IMPORT_NOT_VALIDATED"
	CodeScheduleNotFound         = "SCHEDULE_NOT_FOUND"
	CodeScheduleSlotConflict     = "SCHEDULE_SLOT_CONFLICT"
	CodeScheduleAlreadyActivity  = "SCHEDULE_ALREADY_ACTIVITY"
	CodeScheduleAlreadyLesson    = "SCHEDULE_ALREADY_LESSON"
	CodeScheduleInUse            = "SCHEDULE_IN_USE"
	CodeScheduleTemplateNotFound = "SCHEDULE_TEMPLATE_NOT_FOUND"
	CodeScheduleTemplateConflict = "SCHEDULE_TEMPLATE_CONFLICT"
	CodeSchoolHolidayNotFound    = "SCHOOL_HOLIDAY_NOT_FOUND"
	CodeSchoolHolidayConflict    = "SCHOOL_HOLIDAY_CONFLICT"
	CodeSchoolHolidaySyncFailed  = "SCHOOL_HOLIDAY_SYNC_FAILED"
	CodeSchoolActivityNotFound   = "SCHOOL_ACTIVITY_NOT_FOUND"
	CodeSchoolActivityInUse      = "SCHOOL_ACTIVITY_IN_USE"
	CodeDateIsHoliday            = "DATE_IS_HOLIDAY"
	CodeInvalidDateRange         = "INVALID_DATE_RANGE"

	// Epic 5 - Student Attendance
	CodeAttendanceRecorded          = "ATTENDANCE_RECORDED"
	CodeAttendanceFormNotAvailable  = "ATTENDANCE_FORM_NOT_AVAILABLE"
	CodeAttendanceAlreadyRecorded   = "ATTENDANCE_ALREADY_RECORDED"
	CodeAttendanceNotFound          = "ATTENDANCE_NOT_FOUND"
	CodeFallbackWindowExpired       = "FALLBACK_WINDOW_EXPIRED"
	CodeNoActiveScheduleOnDate      = "NO_ACTIVE_SCHEDULE_ON_DATE"
	CodeLeaveRequestDeadlinePassed  = "LEAVE_REQUEST_DEADLINE_PASSED"
	CodeLeaveRequestAlreadyActive   = "LEAVE_REQUEST_ALREADY_ACTIVE"
	CodeLeaveRequestAlreadyApproved = "LEAVE_REQUEST_ALREADY_APPROVED"
	CodeLeaveRequestAlreadyReviewed = "LEAVE_REQUEST_ALREADY_REVIEWED"
	CodeLeaveRequestNotFound        = "LEAVE_REQUEST_NOT_FOUND"
	CodeEvidenceFileRequired        = "EVIDENCE_FILE_REQUIRED"
	CodeEvidenceFileInvalid         = "EVIDENCE_FILE_INVALID"
	CodeStudentOutOfScope           = "STUDENT_OUT_OF_SCOPE"
	CodePermissionLetterNotFound    = "PERMISSION_LETTER_NOT_FOUND"
	CodeDispensationNotFound        = "DISPENSATION_NOT_FOUND"
	CodeDispensationAlreadyActive   = "DISPENSATION_ALREADY_ACTIVE"
	CodeDispensationAlreadyReviewed = "DISPENSATION_ALREADY_REVIEWED"
	CodeDispensationDeadlinePassed  = "DISPENSATION_DEADLINE_PASSED"

	// Epic 6 - Teacher Attendance & QR
	CodeQRCodeExpired                    = "QR_CODE_EXPIRED"
	CodeQRExpired                        = "QR_EXPIRED"
	CodeQRCodeInvalid                    = "QR_CODE_INVALID"
	CodeTeacherAttendanceAlreadyRecorded = "TEACHER_ATTENDANCE_ALREADY_RECORDED"
	CodeTeacherAttendanceNotFound        = "TEACHER_ATTENDANCE_NOT_FOUND"
	CodeScheduleTypeNotSupported         = "SCHEDULE_TYPE_NOT_SUPPORTED"
	CodeScheduleNotActive                = "SCHEDULE_NOT_ACTIVE"
	CodeScheduleWindowClosed             = "SCHEDULE_WINDOW_CLOSED"
	CodeReasonRequired                   = "REASON_REQUIRED"

	// Epic 7 - Teaching Journal
	CodeJournalNotFound         = "JOURNAL_NOT_FOUND"
	CodeJournalAlreadyExists    = "JOURNAL_ALREADY_EXISTS"
	CodeJournalEditWindowClosed = "JOURNAL_EDIT_WINDOW_CLOSED"
	CodeScheduleNotYetStarted   = "SCHEDULE_NOT_YET_STARTED"

	// Epic 8 - School Activity Attendance
	CodeActivityAttendanceNotFound = "ACTIVITY_ATTENDANCE_NOT_FOUND"
	CodeActivityNotFound           = "ACTIVITY_NOT_FOUND"
	CodeClassNotPartOfActivity     = "CLASS_NOT_PART_OF_ACTIVITY"
	CodeNoDataToExport             = "NO_DATA_TO_EXPORT"

	// Epic 9 & Audit Log
	CodeWaliKelasConflict             = "WALI_KELAS_ALREADY_ASSIGNED"
	CodeUserAlreadyWaliKelasElsewhere = "USER_ALREADY_WALI_KELAS_ELSEWHERE"
	CodeInvalidWaliKelasCandidate     = "INVALID_WALI_KELAS_CANDIDATE"
	CodeUserInactive                  = "USER_INACTIVE"
	CodeClassInactive                 = "CLASS_INACTIVE"
	CodeStudentAlreadyHasClass        = "STUDENT_ALREADY_HAS_CLASS"
	CodeStudentInactive               = "STUDENT_INACTIVE"
	CodeStudentNotClassMember         = "STUDENT_NOT_CLASS_MEMBER"
	CodePositionAlreadyHeldByOther    = "POSITION_ALREADY_HELD_BY_OTHER"
	CodeSiswaIntiSlotEmpty            = "SISWA_INTI_SLOT_EMPTY"
	CodeSiswaIntiTaken                = "SISWA_INTI_POSITION_TAKEN"
	CodeLogNotFound                   = "LOG_NOT_FOUND"
	CodeHolidayBlocked                = "HOLIDAY_BLOCKED"
	CodeNoScheduleOnDate              = "NO_SCHEDULE_ON_DATE"

	// Epic 10 - Academic Year Migration
	CodeMigrationInProgress            = "MIGRATION_IN_PROGRESS"
	CodeCooldownConfirmationRequired   = "COOLDOWN_CONFIRMATION_REQUIRED"

	// Epic 11 & 12 - Reporting & Notification
	CodeNotificationNotFound = "NOTIFICATION_NOT_FOUND"
	CodeExportForbidden      = "EXPORT_FORBIDDEN"
	CodeExportWebOnly        = "EXPORT_WEB_ONLY"
	CodeExportNotFound       = "EXPORT_NOT_FOUND"
	CodeExportFailed         = "EXPORT_FAILED"
	CodeExportExpired        = "EXPORT_EXPIRED"

	CodeRegisterSuccess = "AUTH_REGISTER_SUCCESS"
	CodeLoginSuccess    = "AUTH_LOGIN_SUCCESS"
	CodeLogoutSuccess   = "AUTH_LOGOUT_SUCCESS"
	CodeRefreshSuccess  = "AUTH_REFRESH_SUCCESS"

	CodeInvalidCredentials = "AUTH_INVALID_CREDENTIALS"
	CodeAccountLocked      = "AUTH_ACCOUNT_LOCKED"
	CodeAccountInactive    = "AUTH_ACCOUNT_INACTIVE"
	CodeTokenExpired       = "AUTH_TOKEN_EXPIRED"
	CodeSessionRevoked     = "AUTH_SESSION_REVOKED"

	CodeOTPRequested     = "OTP_REQUESTED"
	CodeOTPVerified      = "OTP_VERIFIED"
	CodePasswordChanged  = "AUTH_PASSWORD_CHANGED"
	CodePasswordSame     = "AUTH_PASSWORD_SAME"
	CodeOTPInvalid       = "OTP_INVALID"
	CodeOTPExpired       = "OTP_EXPIRED"
	CodeOTPTooMany       = "OTP_TOO_MANY_ATTEMPTS"
	CodeOTPResendTooSoon = "OTP_RESEND_TOO_SOON"
	CodeOTPResendLimit   = "OTP_RESEND_LIMIT"

	CodeResetTokenInvalid = "AUTH_RESET_TOKEN_INVALID"
	CodeResetTokenExpired = "AUTH_RESET_TOKEN_EXPIRED"

	CodeRateLimited           = "RATE_LIMITED"
	CodeGoogleLoginSuccess    = "AUTH_GOOGLE_SUCCESS"
	CodeGoogleDisabled        = "AUTH_GOOGLE_DISABLED"
	CodeGoogleTokenInvalid    = "AUTH_GOOGLE_TOKEN_INVALID"
	CodeGoogleEmailUnverified = "AUTH_GOOGLE_EMAIL_UNVERIFIED"
	CodeAuthAccountNotFound   = "AUTH_ACCOUNT_NOT_FOUND"
	CodePlatformNotSupported  = "PLATFORM_NOT_SUPPORTED"
)

// Kode detail field (dipakai pada errors[].code).
const (
	FieldRequired                = "FIELD_REQUIRED"
	FieldInvalidEmail            = "INVALID_EMAIL"
	FieldTooShort                = "TOO_SHORT"
	FieldTooLong                 = "TOO_LONG"
	FieldInvalidNISN             = "INVALID_NISN"
	FieldInvalidUsername         = "INVALID_USERNAME"
	FieldInvalidOTP              = "INVALID_OTP_FORMAT"
	FieldPasswordMatch           = "PASSWORD_MISMATCH"
	FieldEmailTaken              = "EMAIL_TAKEN"
	FieldEmailAlreadyExists      = "EMAIL_ALREADY_EXISTS"
	FieldNISNTaken               = "NISN_TAKEN"
	FieldUsernameTaken           = "USERNAME_TAKEN"
	FieldInvalidID               = "INVALID_ID"
	FieldInvalidStatus           = "INVALID_STATUS"
	FieldInvalidConfirmedTeacher = "INVALID_CONFIRMED_TEACHER"
	FieldInvalidPage             = "INVALID_PAGE"
	FieldInvalidLimit            = "INVALID_LIMIT"
	FieldInvalidReason           = "INVALID_INACTIVE_REASON"
	FieldRoleNotFound            = "ROLE_NOT_FOUND"
	FieldRoleNotAssignable       = "ROLE_NOT_ASSIGNABLE"
	FieldInvalidRoleCombination  = "INVALID_ROLE_COMBINATION"
	FieldAccountTypeNotEditable  = "ACCOUNT_TYPE_NOT_EDITABLE"
	FieldInvalidBoolean          = "INVALID_BOOLEAN"
	FieldInvalidDate             = "INVALID_DATE"
	FieldInvalidTime             = "INVALID_TIME"
	FieldInvalidTimeRange        = "INVALID_TIME_RANGE"
	FieldInvalidDateRange        = "INVALID_DATE_RANGE"
	FieldInvalidSemester         = "INVALID_SEMESTER"
	FieldInvalidGradeLevel       = "INVALID_GRADE_LEVEL"
	FieldInvalidScheduleType     = "INVALID_SCHEDULE_TYPE"
	FieldSubjectInactive         = "SUBJECT_INACTIVE"
	FieldClassInactive           = "CLASS_INACTIVE"
)

// APIResponse adalah envelope standar seluruh endpoint.
type APIResponse struct {
	Success bool         `json:"success"`
	Code    string       `json:"code"`
	Message string       `json:"message"`
	Data    interface{}  `json:"data,omitempty"`
	Errors  []FieldError `json:"errors,omitempty"`
}

// SuccessResponse mengirim response sukses dengan data opsional.
func SuccessResponse(c *gin.Context, status int, code, message string, data interface{}) {
	c.JSON(status, APIResponse{
		Success: true,
		Code:    code,
		Message: message,
		Data:    data,
	})
}

// ErrorResponse mengirim response gagal tanpa detail field.
func ErrorResponse(c *gin.Context, status int, code, message string) {
	c.JSON(status, APIResponse{
		Success: false,
		Code:    code,
		Message: message,
	})
}

// ErrorResponseWithDetails mengirim response gagal beserta detail field dan
// data tambahan (misalnya sisa percobaan OTP).
func ErrorResponseWithDetails(c *gin.Context, status int, code, message string, errs []FieldError, data interface{}) {
	c.JSON(status, APIResponse{
		Success: false,
		Code:    code,
		Message: message,
		Data:    data,
		Errors:  errs,
	})
}

// AbortWithError mengirim response gagal lalu menghentikan rantai handler
// (dipakai middleware).
func AbortWithError(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, APIResponse{
		Success: false,
		Code:    code,
		Message: message,
	})
}
