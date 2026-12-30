package routes

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"e-absensi-backend/config"
	"e-absensi-backend/controllers"
	"e-absensi-backend/middlewares"
	"e-absensi-backend/models"
	"e-absensi-backend/services"
	"e-absensi-backend/utils"
)

// RegisterRoutes memasang seluruh route API ke router Gin.
func RegisterRoutes(r *gin.Engine, db *gorm.DB) {
	r.Use(middlewares.CORS(config.CORSAllowedOrigins()))
	r.Use(middlewares.ErrorHandler())

	api := r.Group("/api")
	{
		api.GET("/status", func(c *gin.Context) {
			dbStatus := "ok"
			if sqlDB, err := db.DB(); err != nil || sqlDB.Ping() != nil {
				dbStatus = "down"
			}
			utils.SuccessResponse(c, http.StatusOK, utils.CodeSuccess, "Sistem Backend E-Absensi Siap!", gin.H{
				"database": dbStatus,
			})
		})
	}

	var googleVerifier utils.GoogleVerifier
	if clientIDs := config.GoogleClientIDs(); len(clientIDs) > 0 {
		googleVerifier = utils.NewMultiIDTokenVerifier(clientIDs)
	}
	authService := services.NewAuthService(db, googleVerifier)
	authController := controllers.NewAuthController(authService)

	mailer := utils.NewEmailSender()
	otpService := services.NewOTPService(db, mailer)
	passwordService := services.NewPasswordService(db, otpService)
	otpController := controllers.NewOTPController(otpService, passwordService)
	rbacController := controllers.NewRBACController(db)

	auditLogger := services.NewAuditLogger()
	userService := services.NewUserService(db, auditLogger)
	userController := controllers.NewUserController(userService)

	// Epic 3 Services & Controllers
	academicYearService := services.NewAcademicYearService(db, auditLogger)
	academicYearController := controllers.NewAcademicYearController(academicYearService)

	subjectService := services.NewSubjectService(db, auditLogger)
	subjectController := controllers.NewSubjectController(subjectService)

	classService := services.NewClassService(db, auditLogger)
	classController := controllers.NewClassController(classService)

	teacherService := services.NewTeacherService(db, auditLogger)
	teacherController := controllers.NewTeacherController(teacherService)

	studentService := services.NewStudentService(db, auditLogger)
	studentController := controllers.NewStudentController(studentService)

	// Epic 4 Service & Controller
	scheduleService := services.NewScheduleService(db, auditLogger)
	scheduleController := controllers.NewScheduleController(scheduleService)

	// Epic 6 Service, Background Worker (F6.3), & Controller
	teacherAttendanceService := services.NewTeacherAttendanceService(db, auditLogger)
	teacherAttendanceService.StartAutoAbsentWorker(context.Background(), time.Minute)
	teacherAttendanceController := controllers.NewTeacherAttendanceController(teacherAttendanceService)

	// Epic 5 Service & Controller
	studentAttendanceService := services.NewStudentAttendanceService(db, auditLogger, teacherAttendanceService)
	studentAttendanceController := controllers.NewStudentAttendanceController(studentAttendanceService)

	// Epic 7 Service, Background Worker (F7.5), & Controller
	teachingJournalService := services.NewTeachingJournalService(db, auditLogger)
	teachingJournalService.StartReminderWorker(context.Background(), time.Minute)
	teachingJournalController := controllers.NewTeachingJournalController(teachingJournalService)

	// Epic 8 Service, Event Listener (F8.3), & Controller
	activityAttendanceService := services.NewActivityAttendanceService(db, auditLogger)
	studentAttendanceService.RegisterLeaveReviewListener(activityAttendanceService)
	activityAttendanceController := controllers.NewActivityAttendanceController(activityAttendanceService)

	// Epic 9 (Homeroom Management), Epic 10 (Academic Year Migration), Epic 11 (Reporting), Epic 12 (Notification), Epic 13 (Activity Log), Epic 14 (Dashboard)
	notificationService := services.NewNotificationService(db, auditLogger)
	notificationController := controllers.NewNotificationController(notificationService)

	scheduleService.SetNotifier(notificationService)
	scheduleService.StartNationalHolidaySyncWorker(context.Background(), 24*time.Hour)
	studentAttendanceService.SetNotifier(notificationService)
	teachingJournalService.SetNotifier(notificationService)

	dispensationService := services.NewDispensationService(db, auditLogger, notificationService)
	dispensationController := controllers.NewDispensationController(dispensationService)

	homeroomService := services.NewHomeroomService(db, auditLogger)
	homeroomService.SetNotifier(notificationService)
	homeroomController := controllers.NewHomeroomController(homeroomService)

	academicYearMigrationService := services.NewAcademicYearMigrationService(db, auditLogger)
	academicYearMigrationService.StartLifecycleWorker(context.Background(), time.Hour)
	academicYearMigrationController := controllers.NewAcademicYearMigrationController(academicYearMigrationService)

	reportingService := services.NewReportingService(db, auditLogger, notificationService)
	reportingService.StartExportCleanupWorker(context.Background(), time.Hour)
	reportingController := controllers.NewReportingController(reportingService)

	dashboardService := services.NewDashboardService(db)
	dashboardController := controllers.NewDashboardController(dashboardService)

	activityLogController := controllers.NewActivityLogController(db)

	// Static file serving untuk bukti foto/PDF izin, sakit, & surat tatib/dispensasi
	r.Static("/uploads", "./uploads")

	// Endpoint terautentikasi (/api/v1). Permission dicek langsung ke DB
	// (user_roles -> role_permissions -> permissions) dengan prinsip default deny.
	apiV1 := r.Group("/api/v1")
	apiV1.Use(middlewares.AuthRequired(db))
	{
		// Epic 2: endpoint read-only RBAC (F2.7 melarang endpoint matriks permission).
		apiV1.GET("/roles",
			middlewares.RequirePermission(db, models.PermissionRoleAssign),
			rbacController.ListRoles,
		)

		// Epic 2: CRUD user (khusus Admin + permission granular).
		users := apiV1.Group("/users")
		users.Use(middlewares.RequireRoles(models.RoleAdmin))
		{
			users.GET("",
				middlewares.RequirePermission(db, models.PermissionAccountView),
				userController.List,
			)
			users.GET("/:id",
				middlewares.RequirePermission(db, models.PermissionAccountView),
				userController.Get,
			)
			users.POST("",
				middlewares.RequirePermission(db, models.PermissionAccountCreate),
				userController.Create,
			)
			users.PATCH("/:id/status",
				middlewares.RequirePermission(db, models.PermissionAccountSetStatus),
				userController.SetStatus,
			)
			users.PUT("/:id/roles",
				middlewares.RequirePermission(db, models.PermissionRoleAssign),
				userController.ReplaceRoles,
			)
			users.PATCH("/:id",
				middlewares.RequirePermission(db, models.PermissionAccountUpdate),
				userController.Update,
			)
			users.DELETE("/:id",
				middlewares.RequirePermission(db, models.PermissionAccountDelete),
				userController.Delete,
			)
		}

		// Epic 3 F3.5: Tahun Ajaran (POST & DELETE khusus Admin; GET & PATCH Admin + Waka Kurikulum).
		academicYears := apiV1.Group("/academic-years")
		{
			academicYears.GET("",
				middlewares.RequirePermission(db, models.PermissionAcademicYearView),
				academicYearController.List,
			)
			academicYears.GET("/active", academicYearController.GetActive)
			academicYears.GET("/:id",
				middlewares.RequirePermission(db, models.PermissionAcademicYearView),
				academicYearController.Get,
			)
			academicYears.POST("",
				middlewares.RequirePermission(db, models.PermissionAcademicYearCreate),
				academicYearController.Create,
			)
			academicYears.PATCH("/:id",
				middlewares.RequirePermission(db, models.PermissionAcademicYearUpdate),
				academicYearController.Update,
			)
			academicYears.DELETE("/:id",
				middlewares.RequirePermission(db, models.PermissionAcademicYearDelete),
				academicYearController.Delete,
			)
		}

		// Epic 3 F3.4: Mata Pelajaran (CRUD Admin & Waka Kurikulum; GET juga Guru Mapel).
		subjects := apiV1.Group("/subjects")
		{
			subjects.GET("",
				middlewares.RequirePermission(db, models.PermissionSubjectView),
				subjectController.List,
			)
			subjects.GET("/:id",
				middlewares.RequirePermission(db, models.PermissionSubjectView),
				subjectController.Get,
			)
			subjects.POST("",
				middlewares.RequirePermission(db, models.PermissionSubjectCreate),
				subjectController.Create,
			)
			subjects.PATCH("/:id",
				middlewares.RequirePermission(db, models.PermissionSubjectUpdate),
				subjectController.Update,
			)
			subjects.DELETE("/:id",
				middlewares.RequirePermission(db, models.PermissionSubjectDelete),
				subjectController.Delete,
			)
		}

		// Epic 3 F3.3 & Epic 9: Kelas & Homeroom Management.
		classes := apiV1.Group("/classes")
		{
			classes.GET("",
				middlewares.RequirePermission(db, models.PermissionClassView),
				classController.List,
			)
			classes.GET("/wali-kelas",
				middlewares.RequirePermission(db, models.PermissionHomeroomView),
				homeroomController.ListWaliKelas,
			)
			// Epic 8 F8.1: Daftar kegiatan sekolah milik kelas Wali Kelas.
			classes.GET("/my/school-activities",
				middlewares.RequirePermission(db, models.PermissionActivityAttendanceViewClass),
				activityAttendanceController.ListMySchoolActivities,
			)
			// Epic 5 F5.9: Ringkasan izin/sakit kelas hari ini untuk Wali Kelas.
			classes.GET("/my/leave-summary",
				middlewares.RequirePermission(db, models.PermissionLeaveRequestViewClassSummary),
				studentAttendanceController.GetClassTodayLeaveSummary,
			)
			classes.GET("/:id",
				middlewares.RequirePermission(db, models.PermissionClassView),
				classController.Get,
			)
			classes.GET("/:id/eligible-students",
				middlewares.RequirePermission(db, models.PermissionClassMemberInvite),
				homeroomController.EligibleStudents,
			)
			classes.GET("/:id/members",
				middlewares.RequireAnyPermission(db,
					models.PermissionClassMemberView,
					models.PermissionHomeroomView,
				),
				homeroomController.GetMembers,
			)
			classes.POST("",
				middlewares.RequirePermission(db, models.PermissionClassCreate),
				classController.Create,
			)
			classes.POST("/:id/members",
				middlewares.RequirePermission(db, models.PermissionClassMemberInvite),
				homeroomController.InviteStudent,
			)
			classes.POST("/:id/invite-student",
				middlewares.RequirePermission(db, models.PermissionClassMemberInvite),
				homeroomController.InviteStudent,
			)
			classes.PATCH("/:id",
				middlewares.RequirePermission(db, models.PermissionClassUpdate),
				classController.Update,
			)
			classes.PATCH("/:id/wali-kelas",
				middlewares.RequirePermission(db, models.PermissionHomeroomAssign),
				homeroomController.AssignWaliKelas,
			)
			classes.PUT("/:id/siswa-inti/:position",
				middlewares.RequirePermission(db, models.PermissionSiswaIntiAssign),
				homeroomController.AssignSiswaInti,
			)
			classes.PATCH("/:id/siswa-inti/:position",
				middlewares.RequirePermission(db, models.PermissionSiswaIntiAssign),
				homeroomController.AssignSiswaInti,
			)
			classes.DELETE("/:id/siswa-inti/:position",
				middlewares.RequirePermission(db, models.PermissionSiswaIntiAssign),
				homeroomController.RevokeSiswaInti,
			)
			classes.DELETE("/:id",
				middlewares.RequirePermission(db, models.PermissionClassDelete),
				classController.Delete,
			)
		}

		// Epic 3 F3.2: Data Guru (GET, POST, PATCH untuk Admin & Waka Kurikulum; TANPA DELETE).
		teachers := apiV1.Group("/teachers")
		{
			teachers.GET("/candidates",
				middlewares.RequirePermission(db, models.PermissionTeacherView),
				teacherController.Candidates,
			)
			teachers.GET("/available-users",
				middlewares.RequirePermission(db, models.PermissionTeacherView),
				teacherController.Candidates,
			)
			teachers.GET("",
				middlewares.RequirePermission(db, models.PermissionTeacherView),
				teacherController.List,
			)
			teachers.GET("/:id",
				middlewares.RequirePermission(db, models.PermissionTeacherView),
				teacherController.Get,
			)
			teachers.POST("",
				middlewares.RequirePermission(db, models.PermissionTeacherCreate),
				teacherController.Create,
			)
			teachers.PATCH("/:id",
				middlewares.RequirePermission(db, models.PermissionTeacherUpdate),
				teacherController.Update,
			)
		}

		// Epic 3 F3.1: Data Siswa (GET & PATCH; TANPA POST & TANPA DELETE).
		students := apiV1.Group("/students")
		{
			students.GET("",
				middlewares.RequirePermission(db, models.PermissionStudentView),
				studentController.List,
			)
			students.GET("/:id",
				middlewares.RequirePermission(db, models.PermissionStudentView),
				studentController.Get,
			)
			students.PATCH("/:id",
				middlewares.RequirePermission(db, models.PermissionStudentUpdate),
				studentController.Update,
			)
		}

		// Epic 4: pola jadwal mingguan, jadwal harian, hari libur, kegiatan.
		schedules := apiV1.Group("/schedules")
		{
			schedules.GET("",
				middlewares.RequirePermission(db, models.PermissionScheduleView),
				scheduleController.List,
			)
			schedules.DELETE("/bulk-by-date",
				middlewares.RequirePermission(db, models.PermissionScheduleDelete),
				scheduleController.BulkDeleteByDate,
			)
			schedules.DELETE("/by-date",
				middlewares.RequirePermission(db, models.PermissionScheduleDelete),
				scheduleController.BulkDeleteByDate,
			)
			schedules.GET("/:id",
				middlewares.RequirePermission(db, models.PermissionScheduleView),
				scheduleController.Get,
			)
			schedules.PATCH("/:id",
				middlewares.RequirePermission(db, models.PermissionScheduleUpdate),
				scheduleController.Update,
			)
			schedules.DELETE("/:id",
				middlewares.RequirePermission(db, models.PermissionScheduleDelete),
				scheduleController.Delete,
			)

			// Epic 5 F5.1 & F5.2: Form Ceklis Absensi Siswa & Submit Absensi per Jadwal
			schedules.GET("/:id/attendance-form",
				middlewares.RequireAnyPermission(db,
					models.PermissionAttendanceInput,
					models.PermissionAttendanceInputFallback,
					models.PermissionAttendanceView,
				),
				studentAttendanceController.GetAttendanceForm,
			)
			schedules.POST("/:id/attendances",
				middlewares.RequireAnyPermission(db,
					models.PermissionAttendanceInput,
					models.PermissionAttendanceUpdate,
				),
				studentAttendanceController.SubmitScheduleAttendances,
			)
			schedules.POST("/:id/attendances/fallback",
				middlewares.RequirePermission(db, models.PermissionAttendanceInputFallback),
				studentAttendanceController.SubmitScheduleAttendancesFallback,
			)

			// Epic 7 F7.1: Isi Jurnal Mengajar per Jadwal
			schedules.POST("/:id/journal",
				middlewares.RequirePermission(db, models.PermissionJournalFill),
				teachingJournalController.FillJournal,
			)
			// Epic 7 F7.4: Isi Manual Jurnal oleh Admin
			schedules.POST("/:id/journal/admin-fill",
				middlewares.RequirePermission(db, models.PermissionJournalManage),
				teachingJournalController.AdminFillJournal,
			)

		}

		// Epic 4: Pola jadwal mingguan (schedule_templates).
		scheduleTemplates := apiV1.Group("/schedule-templates")
		{
			scheduleTemplates.GET("/template",
				middlewares.RequirePermission(db, models.PermissionScheduleTemplateImport),
				scheduleController.DownloadTemplate,
			)
			scheduleTemplates.POST("/import/preview",
				middlewares.RequirePermission(db, models.PermissionScheduleTemplateImport),
				scheduleController.PreviewTemplateImport,
			)
			scheduleTemplates.POST("/import/confirm",
				middlewares.RequirePermission(db, models.PermissionScheduleTemplateImport),
				scheduleController.ConfirmTemplateImport,
			)
			scheduleTemplates.GET("",
				middlewares.RequirePermission(db, models.PermissionScheduleTemplateView),
				scheduleController.ListTemplates,
			)
			scheduleTemplates.GET("/:id",
				middlewares.RequirePermission(db, models.PermissionScheduleTemplateView),
				scheduleController.GetTemplate,
			)
			scheduleTemplates.POST("",
				middlewares.RequirePermission(db, models.PermissionScheduleTemplateManage),
				scheduleController.CreateTemplate,
			)
			scheduleTemplates.PATCH("/:id",
				middlewares.RequirePermission(db, models.PermissionScheduleTemplateManage),
				scheduleController.UpdateTemplate,
			)
			scheduleTemplates.DELETE("/:id",
				middlewares.RequirePermission(db, models.PermissionScheduleTemplateManage),
				scheduleController.DeleteTemplate,
			)
		}

		// Epic 4: Hari libur nasional/sekolah.
		schoolHolidays := apiV1.Group("/school-holidays")
		{
			schoolHolidays.GET("",
				middlewares.RequirePermission(db, models.PermissionSchoolHolidayView),
				scheduleController.ListHolidays,
			)
			schoolHolidays.POST("/sync-national",
				middlewares.RequirePermission(db, models.PermissionSchoolHolidayManage),
				scheduleController.SyncNationalHolidays,
			)
			schoolHolidays.POST("/sync",
				middlewares.RequirePermission(db, models.PermissionSchoolHolidayManage),
				scheduleController.SyncNationalHolidays,
			)
			schoolHolidays.POST("",
				middlewares.RequirePermission(db, models.PermissionSchoolHolidayManage),
				scheduleController.CreateHoliday,
			)
			schoolHolidays.PATCH("/:id",
				middlewares.RequirePermission(db, models.PermissionSchoolHolidayManage),
				scheduleController.UpdateHoliday,
			)
			schoolHolidays.DELETE("/:id",
				middlewares.RequirePermission(db, models.PermissionSchoolHolidayManage),
				scheduleController.DeleteHoliday,
			)
		}

		// Epic 4: Kegiatan sekolah terpusat.
		schoolActivities := apiV1.Group("/school-activities")
		{
			schoolActivities.GET("",
				middlewares.RequirePermission(db, models.PermissionSchoolActivityView),
				scheduleController.ListSchoolActivities,
			)
			schoolActivities.GET("/:id",
				middlewares.RequirePermission(db, models.PermissionSchoolActivityView),
				scheduleController.GetSchoolActivity,
			)
			schoolActivities.POST("",
				middlewares.RequirePermission(db, models.PermissionSchoolActivityManage),
				scheduleController.CreateSchoolActivity,
			)
			schoolActivities.POST("/from-schedules",
				middlewares.RequirePermission(db, models.PermissionSchoolActivityManage),
				scheduleController.CreateSchoolActivityFromSchedules,
			)
			schoolActivities.PATCH("/:id",
				middlewares.RequirePermission(db, models.PermissionSchoolActivityManage),
				scheduleController.UpdateSchoolActivity,
			)
			schoolActivities.POST("/:id/revert",
				middlewares.RequirePermission(db, models.PermissionSchoolActivityManage),
				scheduleController.DeleteSchoolActivity,
			)
			schoolActivities.DELETE("/:id",
				middlewares.RequirePermission(db, models.PermissionSchoolActivityManage),
				scheduleController.DeleteSchoolActivity,
			)
			// Epic 8 F8.1 & F8.2: Peserta & Absensi Kegiatan Sekolah.
			schoolActivities.GET("/:id/classes/:class_id/participants",
				middlewares.RequirePermission(db, models.PermissionActivityAttendanceViewParticipants),
				activityAttendanceController.GetParticipants,
			)
			schoolActivities.POST("/:id/classes/:class_id/attendances",
				middlewares.RequirePermission(db, models.PermissionActivityAttendanceFill),
				activityAttendanceController.SubmitActivityAttendance,
			)
		}

		// Epic 6 F6.1-F6.5: Kehadiran Guru & QR
		teacherAttendance := apiV1.Group("/teacher-attendance")
		{
			teacherAttendance.POST("/qr/generate",
				middlewares.RateLimit(config.RateLimitRPS, config.RateLimitBurst),
				middlewares.RequirePermission(db, models.PermissionTeacherAttendanceGenerateQR),
				teacherAttendanceController.GenerateQR,
			)
			teacherAttendance.POST("/confirm",
				middlewares.RateLimit(config.RateLimitRPS, config.RateLimitBurst),
				middlewares.RequirePermission(db, models.PermissionTeacherAttendanceConfirm),
				teacherAttendanceController.Confirm,
			)
			teacherAttendance.GET("/qr/active-schedule",
				middlewares.RequirePermission(db, models.PermissionTeacherAttendanceGenerateQR),
				teacherAttendanceController.GetActiveScheduleForQR,
			)
			teacherAttendance.POST("/manual",
				middlewares.RequirePermission(db, models.PermissionTeacherAttendanceCorrect),
				teacherAttendanceController.CreateManual,
			)
			teacherAttendance.GET("/export",
				middlewares.RequirePermission(db, models.PermissionTeacherAttendanceExport),
				teacherAttendanceController.Export,
			)
			teacherAttendance.GET("",
				middlewares.RequirePermission(db, models.PermissionTeacherAttendanceView),
				teacherAttendanceController.List,
			)
			teacherAttendance.GET("/:id",
				middlewares.RequirePermission(db, models.PermissionTeacherAttendanceView),
				teacherAttendanceController.Get,
			)
			teacherAttendance.PATCH("/:id/keterangan",
				middlewares.RequirePermission(db, models.PermissionTeacherAttendanceAnnotate),
				teacherAttendanceController.Annotate,
			)
			teacherAttendance.PATCH("/:id/correct",
				middlewares.RequirePermission(db, models.PermissionTeacherAttendanceCorrect),
				teacherAttendanceController.CorrectStatus,
			)
			teacherAttendance.PATCH("/:id/status",
				middlewares.RequirePermission(db, models.PermissionTeacherAttendanceCorrect),
				teacherAttendanceController.CorrectStatus,
			)
		}

		// Epic 5 F5.3-F5.5 & F5.10: Absensi Siswa, Rekap, Export, & Peringatan Dini Alpha
		attendances := apiV1.Group("/attendances")
		{
			attendances.GET("",
				middlewares.RequirePermission(db, models.PermissionAttendanceView),
				studentAttendanceController.ListAttendances,
			)
			attendances.GET("/recap",
				middlewares.RequirePermission(db, models.PermissionAttendanceView),
				studentAttendanceController.RecapAttendances,
			)
			attendances.GET("/export",
				middlewares.RequirePermission(db, models.PermissionAttendanceExport),
				studentAttendanceController.ExportAttendances,
			)
			attendances.GET("/alpha-warnings",
				middlewares.RequirePermission(db, models.PermissionAttendanceView),
				studentAttendanceController.ListAlphaWarnings,
			)
			attendances.PATCH("/:id",
				middlewares.RequirePermission(db, models.PermissionAttendanceUpdate),
				studentAttendanceController.UpdateAttendance,
			)
		}

		// Epic 5 F5.6, F5.7, F5.9: Pengajuan & Verifikasi Izin/Sakit Siswa
		leaveRequests := apiV1.Group("/leave-requests")
		{
			leaveRequests.POST("",
				middlewares.RequirePermission(db, models.PermissionLeaveRequestSubmit),
				studentAttendanceController.SubmitLeaveRequest,
			)
			leaveRequests.GET("",
				middlewares.RequirePermission(db, models.PermissionAttendanceView),
				studentAttendanceController.ListLeaveRequests,
			)
			leaveRequests.GET("/class-today",
				middlewares.RequirePermission(db, models.PermissionLeaveRequestViewClassSummary),
				studentAttendanceController.GetClassTodayLeaveSummary,
			)
			leaveRequests.PATCH("/:id/approve",
				middlewares.RequirePermission(db, models.PermissionLeaveRequestReview),
				studentAttendanceController.ApproveLeaveRequest,
			)
			leaveRequests.PATCH("/:id/reject",
				middlewares.RequirePermission(db, models.PermissionLeaveRequestReview),
				studentAttendanceController.RejectLeaveRequest,
			)
		}

		// Epic 5 F5.8: Upload & Lihat Surat Izin Pulang (Tatib) & Surat Dispensasi
		permissionLetters := apiV1.Group("/permission-letters")
		{
			permissionLetters.POST("",
				middlewares.RequirePermission(db, models.PermissionPermissionLetterUpload),
				studentAttendanceController.UploadPermissionLetter,
			)
			permissionLetters.GET("",
				middlewares.RequireAnyPermission(db,
					models.PermissionPermissionLetterView,
					models.PermissionPermissionLetterViewAll,
					models.PermissionAttendanceView,
				),
				studentAttendanceController.ListPermissionLetters,
			)
		}

		// Epic 5 FP-01: Pengajuan, Peninjauan, & Riwayat Dispensasi
		dispensations := apiV1.Group("/dispensations")
		{
			dispensations.POST("",
				middlewares.RequirePermission(db, models.PermissionDispensationSubmit),
				dispensationController.Submit,
			)
			dispensations.GET("",
				middlewares.RequirePermission(db, models.PermissionDispensationView),
				dispensationController.List,
			)
			dispensations.GET("/:id",
				middlewares.RequirePermission(db, models.PermissionDispensationView),
				dispensationController.Get,
			)
			dispensations.PATCH("/:id/approve",
				middlewares.RequirePermission(db, models.PermissionDispensationReview),
				dispensationController.Approve,
			)
			dispensations.PATCH("/:id/reject",
				middlewares.RequirePermission(db, models.PermissionDispensationReview),
				dispensationController.Reject,
			)
		}

		// Epic 7 F7.1-F7.4: Jurnal Mengajar (Teaching Journal)
		journals := apiV1.Group("/journals")
		{
			journals.GET("",
				middlewares.RequireAnyPermission(db, models.PermissionJournalView, models.PermissionJournalViewAll),
				teachingJournalController.List,
			)
			journals.GET("/export",
				middlewares.RequireAnyPermission(db, models.PermissionJournalView, models.PermissionJournalViewAll),
				teachingJournalController.ExportExcel,
			)
			journals.GET("/:id/pdf",
				middlewares.RequireAnyPermission(db, models.PermissionJournalView, models.PermissionJournalViewAll),
				teachingJournalController.DownloadPDF,
			)
			journals.GET("/:id/download",
				middlewares.RequireAnyPermission(db, models.PermissionJournalView, models.PermissionJournalViewAll),
				teachingJournalController.DownloadPDF,
			)
			journals.PATCH("/:id",
				middlewares.RequirePermission(db, models.PermissionJournalFill),
				teachingJournalController.UpdateJournal,
			)
			journals.PATCH("/:id/correct",
				middlewares.RequirePermission(db, models.PermissionJournalManage),
				teachingJournalController.CorrectJournal,
			)
		}

		// Epic 8 F8.4 & F8.5: Rekap, Koreksi, & Export Absensi Kegiatan Sekolah.
		activityAttendances := apiV1.Group("/activity-attendances")
		{
			activityAttendances.GET("",
				middlewares.RequireAnyPermission(db,
					models.PermissionActivityAttendanceViewClass,
					models.PermissionActivityAttendanceViewAll,
				),
				activityAttendanceController.List,
			)
			activityAttendances.GET("/export",
				middlewares.RequireAnyPermission(db,
					models.PermissionActivityAttendanceViewAll,
					models.PermissionActivityAttendanceExportClass,
				),
				activityAttendanceController.ExportExcel,
			)
			activityAttendances.POST("/correct",
				middlewares.RequirePermission(db, models.PermissionActivityAttendanceManage),
				activityAttendanceController.CorrectCreate,
			)
			activityAttendances.PATCH("/:id/correct",
				middlewares.RequirePermission(db, models.PermissionActivityAttendanceManage),
				activityAttendanceController.Correct,
			)
		}

		// Epic 10: Academic Year Migration (F10.1 & F10.4)
		migrationGroup := apiV1.Group("/academic-year-migration")
		{
			migrationGroup.GET("/preview",
				middlewares.RequirePermission(db, models.PermissionAcademicYearMigrate),
				academicYearMigrationController.Preview,
			)
			migrationGroup.POST("/run",
				middlewares.RequirePermission(db, models.PermissionAcademicYearMigrate),
				academicYearMigrationController.Run,
			)
			migrationGroup.GET("/history",
				middlewares.RequirePermission(db, models.PermissionAcademicYearViewMigrationHistory),
				academicYearMigrationController.ListHistory,
			)
			migrationGroup.GET("/history/:id",
				middlewares.RequirePermission(db, models.PermissionAcademicYearViewMigrationHistory),
				academicYearMigrationController.GetHistory,
			)
		}

		// Epic 11: Attendance & Journal Reporting + Async Export (F11.1-F11.4)
		reports := apiV1.Group("/reports")
		{
			reports.GET("/summary",
				middlewares.RequireAnyPermission(db,
					models.PermissionReportViewAll,
					models.PermissionReportViewKesiswaan,
				),
				reportingController.GetSummary,
			)
			reports.POST("/export",
				middlewares.RequireAnyPermission(db,
					models.PermissionReportViewAll,
					models.PermissionReportViewKesiswaan,
				),
				middlewares.RequirePermission(db, models.PermissionReportExport),
				reportingController.ExportSummary,
			)
			reports.GET("/export",
				middlewares.RequirePermission(db, models.PermissionReportExport),
				reportingController.ListExports,
			)
			reports.GET("/export/:job_id",
				middlewares.RequirePermission(db, models.PermissionReportExport),
				reportingController.GetExport,
			)
			reports.GET("/export/:job_id/download",
				middlewares.RequirePermission(db, models.PermissionReportExport),
				reportingController.DownloadExport,
			)
			reports.GET("/my-summary",
				middlewares.RequirePermission(db, models.PermissionReportViewSelf),
				reportingController.GetMySummary,
			)
			reports.POST("/my-summary/export",
				middlewares.RequirePermission(db, models.PermissionReportViewSelf),
				middlewares.RequirePermission(db, models.PermissionReportExport),
				reportingController.ExportMySummary,
			)
			reports.GET("/class-summary",
				middlewares.RequirePermission(db, models.PermissionReportViewClass),
				reportingController.GetClassSummary,
			)
			reports.POST("/class-summary/export",
				middlewares.RequirePermission(db, models.PermissionReportViewClass),
				middlewares.RequirePermission(db, models.PermissionReportExport),
				reportingController.ExportClassSummary,
			)
		}

		// Epic 12: In-App Notifications (F12.1)
		notifications := apiV1.Group("/notifications")
		{
			notifications.GET("",
				middlewares.RequirePermission(db, models.PermissionNotificationView),
				notificationController.List,
			)
			notifications.GET("/unread-count",
				middlewares.RequirePermission(db, models.PermissionNotificationView),
				notificationController.UnreadCount,
			)
			notifications.PATCH("/read-all",
				middlewares.RequirePermission(db, models.PermissionNotificationMarkRead),
				notificationController.MarkAllRead,
			)
			notifications.PATCH("/:id/read",
				middlewares.RequirePermission(db, models.PermissionNotificationMarkRead),
				notificationController.MarkRead,
			)
		}

		// Epic 14: Dashboard Summary
		apiV1.GET("/dashboard/summary", dashboardController.GetSummary)

		// Epic 13: Audit / Activity Logs
		activityLogs := apiV1.Group("/activity-logs")
		{
			activityLogs.GET("",
				middlewares.RequirePermission(db, models.PermissionActivityLogView),
				activityLogController.List,
			)
			activityLogs.GET("/:id",
				middlewares.RequirePermission(db, models.PermissionActivityLogView),
				activityLogController.Get,
			)
		}
	}

	v1 := r.Group("/api/v1/auth")
	v1.Use(middlewares.RateLimit(config.RateLimitRPS, config.RateLimitBurst))
	{
		v1.POST("/register", authController.Register)
		v1.POST("/login", authController.Login)
		v1.POST("/google", authController.GoogleLogin)
		v1.POST("/login/google", authController.GoogleLogin)
		v1.POST("/register/google", authController.GoogleLogin)
		v1.POST("/refresh", authController.Refresh)
		v1.POST("/refresh-token", authController.Refresh)

		// Reset password (publik) - F1.5 & F1.6.
		v1.POST("/forgot-password", otpController.RequestResetPasswordOTP)
		v1.POST("/forgot-password/request-otp", otpController.RequestResetPasswordOTP)
		v1.POST("/forgot-password/resend", otpController.RequestResetPasswordOTP)
		v1.POST("/forgot-password/verify-otp", otpController.VerifyResetPasswordOTP)
		v1.POST("/forgot-password/reset", otpController.ResetPassword)

		authed := v1.Group("")
		authed.Use(middlewares.AuthRequired(db))
		{
			authed.GET("/me", authController.Me)
			authed.POST("/logout", authController.Logout)
			authed.POST("/logout-all", authController.LogoutAll)

			// Ganti password (butuh login) - F1.4 & F1.6.
			authed.POST("/change-password/request", otpController.RequestChangePasswordOTP)
			authed.POST("/change-password/request-otp", otpController.RequestChangePasswordOTP)
			authed.POST("/change-password/resend", otpController.RequestChangePasswordOTP)
			authed.POST("/change-password/verify-otp", otpController.VerifyChangePasswordOTP)
			authed.POST("/change-password/confirm", otpController.ConfirmChangePassword)
			authed.POST("/change-password", otpController.ConfirmChangePassword)
		}
	}
}
