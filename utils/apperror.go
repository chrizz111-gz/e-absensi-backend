package utils

import "net/http"

// FieldError menjelaskan satu kesalahan pada field request. Frontend memakai
// Field untuk menempelkan pesan ke input yang tepat dan Code untuk branching.
type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// AppError adalah error domain yang membawa status HTTP dan kode response.
// Service mengembalikan *AppError; middleware ErrorHandler menerjemahkannya
// menjadi envelope standar.
type AppError struct {
	HTTPStatus int
	Code       string
	Message    string
	Errors     []FieldError
	Data       interface{}
}

// Error mengimplementasikan interface error.
func (e *AppError) Error() string {
	return e.Message
}

// NewAppError membuat AppError baru.
func NewAppError(status int, code, message string) *AppError {
	return &AppError{HTTPStatus: status, Code: code, Message: message}
}

// WithMessage mengembalikan salinan AppError dengan pesan berbeda, sehingga
// error sentinel di bawah tetap aman dipakai berulang (tidak termutasi).
func (e *AppError) WithMessage(message string) *AppError {
	clone := *e
	clone.Message = message
	return &clone
}

// WithField mengembalikan salinan AppError dengan satu detail field tambahan.
func (e *AppError) WithField(field, code, message string) *AppError {
	return e.WithFields(FieldError{Field: field, Code: code, Message: message})
}

// WithFields mengembalikan salinan AppError dengan detail field tambahan.
func (e *AppError) WithFields(fields ...FieldError) *AppError {
	clone := *e
	clone.Errors = append(append([]FieldError(nil), e.Errors...), fields...)
	return &clone
}

// WithData mengembalikan salinan AppError dengan payload data tambahan.
func (e *AppError) WithData(data interface{}) *AppError {
	clone := *e
	clone.Data = data
	return &clone
}

// NewValidationError membuat AppError validasi (422) beserta detail field.
func NewValidationError(errs []FieldError) *AppError {
	return &AppError{
		HTTPStatus: http.StatusUnprocessableEntity,
		Code:       CodeValidation,
		Message:    "Validasi data gagal",
		Errors:     errs,
	}
}

// Error sentinel domain (dipakai berulang via WithMessage/WithField/WithData).
var (
	ErrInvalidCredentials = NewAppError(http.StatusUnauthorized, CodeInvalidCredentials, "Email/username atau password salah")
	ErrAccountInactive    = NewAppError(http.StatusForbidden, CodeAccountInactive, "Akun tidak aktif, hubungi admin")
	ErrAccountLocked      = NewAppError(http.StatusLocked, CodeAccountLocked, "Akun terkunci sementara karena percobaan login berlebih")
	ErrUnauthorized       = NewAppError(http.StatusUnauthorized, CodeUnauthorized, "Autentikasi diperlukan atau token tidak valid")
	ErrTokenExpired       = NewAppError(http.StatusUnauthorized, CodeTokenExpired, "Token telah kedaluwarsa")
	ErrSessionRevoked     = NewAppError(http.StatusUnauthorized, CodeSessionRevoked, "Sesi tidak valid atau telah berakhir")
	ErrForbidden          = NewAppError(http.StatusForbidden, CodeForbidden, "Anda tidak memiliki hak akses")
	ErrNotFound           = NewAppError(http.StatusNotFound, CodeNotFound, "Data tidak ditemukan")
	ErrConflict           = NewAppError(http.StatusConflict, CodeConflict, "Data sudah terdaftar")
	ErrInternal           = NewAppError(http.StatusInternalServerError, CodeInternal, "Terjadi kesalahan pada server")

	ErrUserNotFound           = NewAppError(http.StatusNotFound, CodeAccountNotFound, "Akun tidak ditemukan")
	ErrStaleData              = NewAppError(http.StatusConflict, CodeStaleData, "Data telah berubah, muat ulang lalu coba lagi")
	ErrLastAdmin              = NewAppError(http.StatusConflict, CodeLastAdminProtected, "Operasi ditolak: minimal satu Admin harus tetap ada")
	ErrSelfAction             = NewAppError(http.StatusForbidden, CodeSelfActionForbidden, "Anda tidak dapat melakukan operasi ini pada akun sendiri")
	ErrAccountHasHistory      = NewAppError(http.StatusConflict, CodeAccountHasHistory, "Akun tidak dapat dihapus karena masih memiliki riwayat data")
	ErrEmailAlreadyExists     = NewAppError(http.StatusConflict, CodeEmailAlreadyExists, "Email sudah terdaftar")
	ErrAccountAlreadyInactive = NewAppError(http.StatusConflict, CodeAccountAlreadyInactive, "Akun sudah nonaktif")
	ErrAccountAlreadyActive   = NewAppError(http.StatusConflict, CodeAccountAlreadyActive, "Akun sudah aktif")
	ErrRoleNotAssignable      = NewAppError(http.StatusUnprocessableEntity, CodeRoleNotAssignable, "Role tidak dapat diberikan lewat endpoint ini")
	ErrInvalidRoleCombination = NewAppError(http.StatusUnprocessableEntity, CodeInvalidRoleCombination, "Kombinasi role tidak valid")
	ErrAccountTypeNotEditable = NewAppError(http.StatusUnprocessableEntity, CodeAccountTypeNotEditable, "Data akun siswa dikelola di Data Master Siswa")

	// Epic 3 - Master Data Management
	ErrAcademicYearNotFound             = NewAppError(http.StatusNotFound, CodeAcademicYearNotFound, "Tahun ajaran tidak ditemukan")
	ErrAcademicYearInUse                = NewAppError(http.StatusConflict, CodeAcademicYearInUse, "Tahun ajaran tidak dapat dihapus karena sudah memiliki data kelas terkait")
	ErrAcademicYearAlreadyExists        = NewAppError(http.StatusConflict, CodeAcademicYearAlreadyExists, "Nama tahun ajaran sudah terdaftar")
	ErrAcademicYearInactiveOrNoEndDate  = NewAppError(http.StatusUnprocessableEntity, CodeAcademicYearInactiveOrNoEndDate, "Tahun ajaran tidak aktif atau belum memiliki tanggal selesai (end_date)")
	ErrSubjectNotFound           = NewAppError(http.StatusNotFound, CodeSubjectNotFound, "Mata pelajaran tidak ditemukan")
	ErrSubjectInUse              = NewAppError(http.StatusConflict, CodeSubjectInUse, "Mata pelajaran tidak dapat dihapus karena sedang digunakan. Silakan nonaktifkan (is_active = false) mata pelajaran ini")
	ErrSubjectAlreadyExists      = NewAppError(http.StatusConflict, CodeSubjectAlreadyExists, "Kode mata pelajaran sudah terdaftar")
	ErrClassNotFound             = NewAppError(http.StatusNotFound, CodeClassNotFound, "Kelas tidak ditemukan")
	ErrClassInUse                = NewAppError(http.StatusConflict, CodeClassInUse, "Kelas tidak dapat dihapus karena masih memiliki siswa atau jadwal terkait. Silakan nonaktifkan (is_active = false) kelas ini")
	ErrClassAlreadyExists        = NewAppError(http.StatusConflict, CodeClassAlreadyExists, "Nama kelas sudah terdaftar pada tahun ajaran ini")
	ErrTeacherNotFound           = NewAppError(http.StatusNotFound, CodeTeacherNotFound, "Data guru tidak ditemukan")
	ErrTeacherAlreadyExists      = NewAppError(http.StatusConflict, CodeTeacherAlreadyExists, "Akun ini sudah memiliki profil guru")
	ErrAccountNotTeacherRole     = NewAppError(http.StatusUnprocessableEntity, CodeAccountNotTeacherRole, "Akun yang dipilih harus memiliki role guru_mapel")
	ErrStudentNotFound           = NewAppError(http.StatusNotFound, CodeStudentNotFound, "Data siswa tidak ditemukan")

	// Epic 4 - Schedule Management
	ErrImportFileInvalid        = NewAppError(http.StatusUnprocessableEntity, CodeImportFileInvalid, "File Excel tidak valid atau format kolom tidak sesuai template")
	ErrImportNotValidated       = NewAppError(http.StatusUnprocessableEntity, CodeImportNotValidated, "Token import tidak valid atau telah kedaluwarsa, silakan ulangi preview")
	ErrScheduleNotFound         = NewAppError(http.StatusNotFound, CodeScheduleNotFound, "Jadwal tidak ditemukan")
	ErrScheduleSlotConflict     = NewAppError(http.StatusConflict, CodeScheduleSlotConflict, "Jadwal bentrok pada kelas atau guru di tanggal dan jam tersebut")
	ErrScheduleAlreadyActivity  = NewAppError(http.StatusConflict, CodeScheduleAlreadyActivity, "Jadwal ini sudah berstatus kegiatan")
	ErrScheduleAlreadyLesson    = NewAppError(http.StatusConflict, CodeScheduleAlreadyLesson, "Jadwal ini sudah berstatus pelajaran")
	ErrScheduleInUse            = NewAppError(http.StatusConflict, CodeScheduleInUse, "Jadwal tidak dapat diubah atau dihapus karena sudah memiliki data absensi atau jurnal terkait")
	ErrScheduleTemplateNotFound = NewAppError(http.StatusNotFound, CodeScheduleTemplateNotFound, "Pola jadwal mingguan tidak ditemukan")
	ErrScheduleTemplateConflict = NewAppError(http.StatusConflict, CodeScheduleTemplateConflict, "Pola jadwal bentrok pada kelas atau guru di hari dan jam tersebut")
	ErrSchoolHolidayNotFound    = NewAppError(http.StatusNotFound, CodeSchoolHolidayNotFound, "Hari libur tidak ditemukan")
	ErrSchoolHolidayConflict    = NewAppError(http.StatusConflict, CodeSchoolHolidayConflict, "Hari libur pada tanggal tersebut sudah terdaftar")
	ErrSchoolHolidaySyncFailed  = NewAppError(http.StatusBadGateway, CodeSchoolHolidaySyncFailed, "Gagal mengambil kalender libur nasional")
	ErrSchoolActivityNotFound   = NewAppError(http.StatusNotFound, CodeSchoolActivityNotFound, "Kegiatan sekolah tidak ditemukan")
	ErrSchoolActivityInUse      = NewAppError(http.StatusConflict, CodeSchoolActivityInUse, "Kegiatan sekolah tidak dapat dihapus karena sudah memiliki data absensi kegiatan")

	// Epic 5 - Student Attendance
	ErrAttendanceFormNotAvailable  = NewAppError(http.StatusForbidden, CodeAttendanceFormNotAvailable, "Form absensi belum terbuka untuk jadwal ini")
	ErrAttendanceAlreadyRecorded   = NewAppError(http.StatusConflict, CodeAttendanceAlreadyRecorded, "Absensi pada jadwal ini sudah pernah dicatat")
	ErrAttendanceNotFound          = NewAppError(http.StatusNotFound, CodeAttendanceNotFound, "Data absensi siswa tidak ditemukan")
	ErrLeaveRequestDeadlinePassed  = NewAppError(http.StatusUnprocessableEntity, CodeLeaveRequestDeadlinePassed, "Batas waktu pengajuan izin/sakit hari ini telah lewat (maksimal pukul 09:00 WIB)")
	ErrLeaveRequestAlreadyActive   = NewAppError(http.StatusConflict, CodeLeaveRequestAlreadyActive, "Siswa sudah memiliki pengajuan izin/sakit untuk tanggal ini")
	ErrLeaveRequestAlreadyApproved = NewAppError(http.StatusConflict, CodeLeaveRequestAlreadyApproved, "Pengajuan izin/sakit ini sudah disetujui")
	ErrLeaveRequestAlreadyReviewed = NewAppError(http.StatusConflict, CodeLeaveRequestAlreadyReviewed, "Pengajuan izin/sakit ini sudah diproses dan bersifat final")
	ErrFallbackWindowExpired       = NewAppError(http.StatusUnprocessableEntity, CodeFallbackWindowExpired, "Batas waktu input absensi fallback Wali Kelas adalah 7 hari kalender sejak tanggal jadwal")
	ErrNoActiveScheduleOnDate      = NewAppError(http.StatusUnprocessableEntity, CodeNoActiveScheduleOnDate, "Tidak ada jadwal pelajaran aktif pada tanggal tersebut")
	ErrLeaveRequestNotFound        = NewAppError(http.StatusNotFound, CodeLeaveRequestNotFound, "Pengajuan izin/sakit tidak ditemukan")
	ErrEvidenceFileRequired        = NewAppError(http.StatusUnprocessableEntity, CodeEvidenceFileRequired, "Bukti foto atau dokumen PDF wajib dilampirkan")
	ErrEvidenceFileInvalid         = NewAppError(http.StatusUnprocessableEntity, CodeEvidenceFileInvalid, "Format atau ukuran file bukti tidak valid (hanya JPG, PNG, WEBP, atau PDF maksimal 5 MB)")
	ErrStudentOutOfScope           = NewAppError(http.StatusForbidden, CodeStudentOutOfScope, "Siswa berada di luar cakupan kelas Anda")
	ErrPermissionLetterNotFound    = NewAppError(http.StatusNotFound, CodePermissionLetterNotFound, "Surat izin tidak ditemukan")
	ErrDispensationNotFound        = NewAppError(http.StatusNotFound, CodeDispensationNotFound, "Pengajuan dispensasi tidak ditemukan")
	ErrDispensationAlreadyActive   = NewAppError(http.StatusConflict, CodeDispensationAlreadyActive, "Siswa sudah memiliki pengajuan dispensasi aktif pada tanggal tersebut")
	ErrDispensationAlreadyReviewed = NewAppError(http.StatusConflict, CodeDispensationAlreadyReviewed, "Pengajuan dispensasi sudah pernah diverifikasi Wali Kelas")
	ErrDispensationDeadlinePassed  = NewAppError(http.StatusUnprocessableEntity, CodeDispensationDeadlinePassed, "Batas waktu pengajuan dispensasi untuk tanggal ini sudah lewat")

	// Epic 6 - Teacher Attendance & QR
	ErrQRCodeExpired                    = NewAppError(http.StatusBadRequest, CodeQRCodeExpired, "QR Code atau kode cadangan sudah kedaluwarsa, silakan generate ulang")
	ErrQRExpired                        = NewAppError(http.StatusUnprocessableEntity, CodeQRExpired, "Jadwal pelajaran sudah berakhir sehingga QR tidak dapat dikonfirmasi lagi")
	ErrQRCodeInvalid                    = NewAppError(http.StatusBadRequest, CodeQRCodeInvalid, "QR Code atau kode cadangan tidak valid")
	ErrTeacherAttendanceAlreadyRecorded = NewAppError(http.StatusConflict, CodeTeacherAttendanceAlreadyRecorded, "Kehadiran guru untuk jadwal ini sudah tercatat")
	ErrTeacherAttendanceNotFound        = NewAppError(http.StatusNotFound, CodeTeacherAttendanceNotFound, "Data kehadiran guru tidak ditemukan")
	ErrScheduleTypeNotSupported         = NewAppError(http.StatusUnprocessableEntity, CodeScheduleTypeNotSupported, "Operasi ini hanya berlaku untuk jadwal bertipe pelajaran")
	ErrScheduleNotActive                = NewAppError(http.StatusUnprocessableEntity, CodeScheduleNotActive, "Tidak ada jadwal pelajaran yang sedang berlangsung saat ini")
	ErrScheduleWindowClosed             = NewAppError(http.StatusUnprocessableEntity, CodeScheduleWindowClosed, "Jadwal pelajaran sudah berakhir sehingga konfirmasi tidak dapat dilakukan")
	ErrReasonRequired                   = NewAppError(http.StatusUnprocessableEntity, CodeReasonRequired, "Alasan koreksi wajib diisi")

	// Epic 7 - Teaching Journal
	ErrJournalNotFound         = NewAppError(http.StatusNotFound, CodeJournalNotFound, "Jurnal mengajar tidak ditemukan")
	ErrJournalAlreadyExists    = NewAppError(http.StatusConflict, CodeJournalAlreadyExists, "Jurnal mengajar untuk jadwal ini sudah pernah diisi")
	ErrJournalEditWindowClosed = NewAppError(http.StatusForbidden, CodeJournalEditWindowClosed, "Batas waktu pengisian atau perubahan jurnal hanya diizinkan pada hari yang sama dengan tanggal jadwal")
	ErrScheduleNotYetStarted   = NewAppError(http.StatusUnprocessableEntity, CodeScheduleNotYetStarted, "Jadwal hari depan belum dapat diisi jurnalnya")

	// Epic 8 - School Activity Attendance
	ErrActivityAttendanceNotFound = NewAppError(http.StatusNotFound, CodeActivityAttendanceNotFound, "Data absensi kegiatan tidak ditemukan")
	ErrActivityNotFound           = NewAppError(http.StatusNotFound, CodeActivityNotFound, "Kegiatan sekolah tidak ditemukan")
	ErrClassNotPartOfActivity     = NewAppError(http.StatusUnprocessableEntity, CodeClassNotPartOfActivity, "Kelas tidak terdaftar sebagai peserta kegiatan sekolah ini")
	ErrNoDataToExport             = NewAppError(http.StatusUnprocessableEntity, CodeNoDataToExport, "Tidak ada data absensi kegiatan yang sesuai dengan filter untuk diekspor")

	// Epic 9 & Audit Log & Leave
	ErrWaliKelasConflict             = NewAppError(http.StatusConflict, CodeWaliKelasConflict, "Guru/user ini sudah menjadi Wali Kelas aktif pada kelas lain")
	ErrUserAlreadyWaliKelasElsewhere = NewAppError(http.StatusConflict, CodeUserAlreadyWaliKelasElsewhere, "User ini sudah menjadi Wali Kelas pada kelas lain")
	ErrInvalidWaliKelasCandidate     = NewAppError(http.StatusUnprocessableEntity, CodeInvalidWaliKelasCandidate, "Kandidat Wali Kelas harus guru aktif atau user aktif yang memenuhi syarat")
	ErrUserInactive                  = NewAppError(http.StatusUnprocessableEntity, CodeUserInactive, "User tidak aktif sehingga tidak dapat ditugaskan")
	ErrClassInactive                 = NewAppError(http.StatusUnprocessableEntity, CodeClassInactive, "Kelas tidak aktif sehingga tidak dapat diubah anggotanya")
	ErrStudentAlreadyHasClass        = NewAppError(http.StatusConflict, CodeStudentAlreadyHasClass, "Siswa sudah terdaftar di kelas lain")
	ErrStudentInactive               = NewAppError(http.StatusUnprocessableEntity, CodeStudentInactive, "Siswa tidak aktif sehingga tidak dapat ditambahkan ke kelas")
	ErrStudentNotClassMember         = NewAppError(http.StatusUnprocessableEntity, CodeStudentNotClassMember, "Siswa bukan anggota kelas tersebut")
	ErrPositionAlreadyHeldByOther    = NewAppError(http.StatusConflict, CodePositionAlreadyHeldByOther, "Siswa sudah menduduki jabatan Siswa Inti lain di kelas ini")
	ErrSiswaIntiSlotEmpty            = NewAppError(http.StatusNotFound, CodeSiswaIntiSlotEmpty, "Jabatan Siswa Inti tersebut belum ditempati siswa")
	ErrSiswaIntiTaken                = NewAppError(http.StatusConflict, CodeSiswaIntiTaken, "Jabatan Siswa Inti ini sudah ditempati siswa lain di kelas tersebut")
	ErrLogNotFound                   = NewAppError(http.StatusNotFound, CodeLogNotFound, "Log aktivitas tidak ditemukan")
	ErrHolidayBlocked                = NewAppError(http.StatusUnprocessableEntity, CodeHolidayBlocked, "Pengajuan izin tidak dapat dilakukan pada hari libur sekolah/nasional")
	ErrNoScheduleOnDate              = NewAppError(http.StatusUnprocessableEntity, CodeNoScheduleOnDate, "Tidak ada jadwal KBM atau kegiatan sekolah wajib pada tanggal tersebut")

	ErrOTPInvalid       = NewAppError(http.StatusBadRequest, CodeOTPInvalid, "Kode OTP salah")
	ErrOTPExpired       = NewAppError(http.StatusBadRequest, CodeOTPExpired, "Kode OTP sudah kedaluwarsa, silakan minta kode baru")
	ErrOTPTooMany       = NewAppError(http.StatusTooManyRequests, CodeOTPTooMany, "Terlalu banyak percobaan OTP, silakan minta kode baru")
	ErrOTPResendTooSoon = NewAppError(http.StatusTooManyRequests, CodeOTPResendTooSoon, "Mohon tunggu sebelum meminta kode baru")
	ErrOTPResendLimit   = NewAppError(http.StatusTooManyRequests, CodeOTPResendLimit, "Batas permintaan OTP per jam tercapai")

	ErrPasswordSame      = NewAppError(http.StatusBadRequest, CodePasswordSame, "Kata sandi baru tidak boleh sama dengan kata sandi sebelumnya")
	ErrResetTokenInvalid = NewAppError(http.StatusUnauthorized, CodeResetTokenInvalid, "Token verifikasi tidak valid atau sudah digunakan")
	ErrResetTokenExpired = NewAppError(http.StatusUnauthorized, CodeResetTokenExpired, "Token verifikasi sudah kedaluwarsa, silakan minta kode OTP baru")

	ErrRateLimited           = NewAppError(http.StatusTooManyRequests, CodeRateLimited, "Terlalu banyak permintaan, silakan coba lagi nanti")
	ErrGoogleDisabled        = NewAppError(http.StatusServiceUnavailable, CodeGoogleDisabled, "Login Google belum dikonfigurasi")
	ErrGoogleTokenInvalid    = NewAppError(http.StatusUnauthorized, CodeGoogleTokenInvalid, "Token Google tidak valid")
	ErrGoogleEmailUnverified = NewAppError(http.StatusUnauthorized, CodeGoogleEmailUnverified, "Email Google belum terverifikasi")
	ErrAccountNotFound       = NewAppError(http.StatusNotFound, CodeAuthAccountNotFound, "Akun belum terdaftar, silakan registrasi terlebih dahulu")
	ErrPlatformNotSupported  = NewAppError(http.StatusForbidden, CodePlatformNotSupported, "Role akun Anda tidak didukung di platform mobile")

	// Epic 2, 3, 4 & 10
	ErrRoleInUseActiveSchedule      = NewAppError(http.StatusConflict, CodeRoleInUseActiveSchedule, "Role guru_mapel tidak dapat dicabut karena masih memiliki jadwal aktif pada tahun ajaran berjalan")
	ErrNIPAlreadyExists             = NewAppError(http.StatusConflict, CodeNIPAlreadyExists, "NIP sudah terdaftar pada guru lain")
	ErrDateIsHoliday                = NewAppError(http.StatusUnprocessableEntity, CodeDateIsHoliday, "Tanggal yang dipilih merupakan hari libur aktif")
	ErrInvalidDateRange             = NewAppError(http.StatusUnprocessableEntity, CodeInvalidDateRange, "Rentang tanggal tidak valid")
	ErrMigrationInProgress          = NewAppError(http.StatusConflict, CodeMigrationInProgress, "Proses migrasi tahun ajaran sedang berjalan")
	ErrCooldownConfirmationRequired = NewAppError(http.StatusUnprocessableEntity, CodeCooldownConfirmationRequired, "Migrasi terakhir baru dijalankan kurang dari 30 hari lalu; konfirmasi cooldown diperlukan")

	// Epic 11 & 12
	ErrNotificationNotFound = NewAppError(http.StatusNotFound, CodeNotificationNotFound, "Notifikasi tidak ditemukan")
	ErrExportForbidden      = NewAppError(http.StatusForbidden, CodeExportForbidden, "Anda tidak berhak mengakses export job ini")
	ErrExportWebOnly        = NewAppError(http.StatusForbidden, CodeExportWebOnly, "Hasil export lintas sekolah hanya dapat diunduh melalui Web/Desktop")
	ErrExportNotFound       = NewAppError(http.StatusNotFound, CodeExportNotFound, "Export job tidak ditemukan")
	ErrExportFailed         = NewAppError(http.StatusConflict, CodeExportFailed, "Proses export gagal")
	ErrExportExpired        = NewAppError(http.StatusGone, CodeExportExpired, "Link unduh export telah kedaluwarsa (> 24 jam)")
)
