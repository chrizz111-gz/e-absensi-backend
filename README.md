# E-Absensi Backend

Backend REST API untuk sistem **E-Absensi** sekolah. Dibangun dengan **Go + Gin + GORM + PostgreSQL**.

**Epic 1 — Authentication & Account** tersedia (registrasi, login, sesi/JWT, OTP 8 karakter, ganti/reset password, Google Sign-In + registrasi siswa via Google, otorisasi role, rate limit). **Epic 2 — User & Role Management** selesai, meliputi fondasi RBAC (permission middleware, daftar role) dan CRUD user/role. **Epic 3 — Master Data Management** selesai (Tahun Ajaran, Mata Pelajaran, Kelas, Data Guru, Data Siswa). **Epic 4 — Schedule Management** selesai (Pola Jadwal Mingguan, Eager Expansion, Hari Libur Nasional/Sekolah, Kegiatan Sekolah, Lihat Jadwal dengan scoping per role, Ubah & Hapus Jadwal). **Epic 5 — Student Attendance** selesai (Ceklis Absensi Guru, Fallback Wali Kelas, Edit Status Absensi, Lihat/Rekap/Export Excel, Pengajuan & Verifikasi Izin/Sakit, Upload Surat Pulang Tatib & Dispensasi, Widget Izin Kelas Hari Ini, serta Akumulasi Alpha & Peringatan Dini 3/5/9 Hari). **Epic 6 — Teacher Attendance & QR** selesai (Generate QR & Kode Cadangan 6 Karakter TTL 30 Detik, Konfirmasi Kehadiran, Self-Confirmation, Koreksi Manual, Background Auto-Absent, Rekap/Keterangan, dan Export Excel). **Epic 7 — Teaching Journal** selesai (Isi/Ubah Jurnal Mengajar, Lihat & Unduh PDF, Rekap/Export Excel, Koreksi Admin, serta Pengingat Jurnal Otomatis). **Epic 8 — School Activity Attendance** selesai (Peserta Kegiatan, Input/Ubah Absensi Kegiatan, Sinkronisasi Otomatis Izin/Sakit, Rekap/Koreksi, dan Export Excel). **Epic 9 — Homeroom Management** selesai (Penugasan Wali Kelas, Daftar Eligible & Undang Siswa ke Kelas, Penetapan/Pencabutan Siswa Inti, Anggota Kelas). **Epic 10 — Academic Year Migration** selesai (Preview & Eksekusi Kenaikan Kelas/Semester, Worker Auto-Deaktivasi Tanpa Kelas 30 Hari & Auto-Arsip Alumni 30 Hari, Riwayat Migrasi). **Epic 13 — Activity Log** selesai (`GET /activity-logs` & `GET /activity-logs/:id`).

> Dokumen ini ditujukan terutama untuk **tim frontend (Mobile, Web, Desktop)**. Berisi cara menjalankan server, konfigurasi, skenario uji, dan catatan integrasi. Untuk **kontrak API lengkap** (endpoint, kode error, role), lihat **[ENDPOINTS.md](ENDPOINTS.md)**.

---

## Daftar Isi

- [Tech Stack](#tech-stack)
- [Struktur Proyek](#struktur-proyek)
- [Menjalankan Server (Lokal)](#menjalankan-server-lokal)
- [Quick Start (Coba Cepat)](#quick-start-coba-cepat)
- [Environment Variables](#environment-variables)
- [Dokumentasi API per Epic](#dokumentasi-api-per-epic)
  - [Epic 1 — Authentication & Account](#epic-1--authentication--account)
  - [Epic 2 — User & Role Management](#epic-2--user--role-management)
  - [Epic 3 — Master Data Management](#epic-3--master-data-management)
  - [Epic 4 — Schedule Management](#epic-4--schedule-management)
  - [Epic 5 — Student Attendance](#epic-5--student-attendance)
  - [Epic 6 — Teacher Attendance & QR](#epic-6--teacher-attendance--qr)
  - [Epic 7 — Teaching Journal](#epic-7--teaching-journal)
  - [Epic 8 — School Activity Attendance](#epic-8--school-activity-attendance)
  - [Epic 9 — Homeroom Management](#epic-9--homeroom-management)
  - [Epic 10 — Academic Year Migration](#epic-10--academic-year-migration)
  - [Epic 13 — Activity Log](#epic-13--activity-log)
- [Skenario Uji Manual](#skenario-uji-manual)
- [Catatan untuk Tim Frontend](#catatan-untuk-tim-frontend)
- [Konfigurasi CORS](#konfigurasi-cors)
- [Roadmap](#roadmap)

---

## Tech Stack

| Komponen         | Teknologi                                |
| ---------------- | ---------------------------------------- |
| Bahasa           | Go 1.26                                  |
| Web framework    | Gin                                      |
| ORM              | GORM                                     |
| Database         | PostgreSQL 18                            |
| Auth             | JWT (HS256), refresh token dengan rotasi |
| Password hashing | bcrypt                                   |
| Google Sign-In   | `google.golang.org/api/idtoken`          |

Arsitektur: **Controller → Service → Repository** (routing tipis, logika di service, query di repository).

---

## Struktur Proyek

```
e-absensi-backend/
├── main.go                 # Entrypoint: load .env, connect DB, jalankan server
├── config/                 # Konfigurasi app + koneksi database
├── models/                 # Model GORM (Epic 1-10 & 13: users, roles, permissions, master data, schedules, attendances, leave, alpha, jurnal, absensi kegiatan, migrasi TA, activity_logs)
├── repositories/           # Query database (Epic 1-10 termasuk agregasi rekap, alpha tracking, jurnal, & absensi kegiatan)
├── services/               # Logika bisnis (Epic 1-10 & 13 termasuk QR TTL 30s, auto-absent, reminder jurnal, lifecycle worker F10.2/F10.3)
├── controllers/            # Handler HTTP (Epic 1-10 & 13 termasuk upload bukti foto/PDF & export .xlsx/.pdf)
├── middlewares/            # AuthRequired, RequireRoles, RequirePermission, RequireAnyPermission, RateLimit, ErrorHandler
├── routes/                 # Registrasi seluruh route API (/api/v1)
├── dto/                    # Request/Response DTO (Epic 1-10)
├── utils/                  # JWT, password, OTP, mailer, XLSX builder/reader, response envelope, error
├── scripts/                # Script helper (gen-secrets, test-api.ps1 smoke test)
└── .env                    # Kredensial (JANGAN di-commit)
```

---

## Menjalankan Server (Lokal)

### Prasyarat

- Go 1.26+
- PostgreSQL 18 (service `postgresql-x64-18`)

### 1. Siapkan database

Skema database berada di **repo terpisah** (dikelola tim DB) dan **tidak ikut** ter-clone bersama repo ini. Clone dulu ke folder `database/`:

```bash
git clone https://github.com/Akyrr/absensi.git database
```

Kalau folder `database/` sudah ada, ambil update terbaru:

```powershell
git -C database pull
```

Semua file migrasi sekarang berada di `database\sql\`. Jalankan sesuai epic secara berurutan lewat `psql` (Windows: `C:\Program Files\PostgreSQL\18\bin\psql.exe`):

```powershell
$env:PGPASSWORD="<password>"
# Epic 1
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\001_epic1_auth.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\002_access_and_encoding.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\003_add_failed_login_at.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\005_otp_length_comment.sql

# Epic 2 (wajib untuk endpoint role/permission)
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\004_epic2_user_role_management.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\006_drop_username_format_check.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\007_activity_logs.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\008_add_archived_at.sql

# Epic 3 & Epic 4 (Master Data & Jadwal)
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\009_activity_logs_target.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\010_academic_years.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\011_subjects.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\012_teachers.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\013_classes.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\014_students.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\015_teacher_subjects.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\016_schedules.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\017_permissions_epic3_epic4.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\018_backfill_students.sql

# Epic 5 & Epic 6 (Absensi Siswa, Izin/Sakit, Alpha Tracking, & Kehadiran Guru/QR)
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\019_teacher_attendances.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\020_student_attendances.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\021_leave_requests.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\022_permission_letters.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\023_alpha_tracking.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\024_permissions_epic5_epic6.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\025_teacher_attendance_correction.sql

# Epic 7 & Epic 8 (Jurnal Mengajar & Absensi Kegiatan Sekolah)
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\026_teaching_journals.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\027_journal_reminder_logs.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\028_activity_attendances.sql
psql -U <user> -h 127.0.0.1 -d absensi -f database\sql\029_permissions_epic7_epic8.sql
```

> `005` hanya menyinkronkan komentar tabel OTP, tidak mengubah struktur.
> Seed permission berlapis ada di `004` (Epic 2), `017` (Epic 3 & 4), `024` (Epic 5 & 6), dan `029` (Epic 7 & 8).
> `018_backfill_students.sql` membackfill profil siswa dari akun lama.
> Untuk DB yang sudah berjalan, jalankan **hanya file baru** yang belum pernah diterapkan.

### 2. Konfigurasi `.env`

Salin template lalu isi secret JWT secara otomatis (secret **tidak** disimpan di repo):

```powershell
Copy-Item .env.example .env
./scripts/gen-secrets.ps1
```

> **macOS/Linux:** `cp .env.example .env && ./scripts/gen-secrets.sh`
>
> File `.env` sudah masuk `.gitignore` — **jangan pernah** di-commit. Alternatif cepat: minta file `.env` dev ke maintainer lewat chat privat.
> Nilai lain (Google, SMTP, dll.) opsional — lihat [Environment Variables](#environment-variables).

### 3. Jalankan

```bash
go mod download
go run .
```

Server default berjalan di **`http://localhost:8080`**.

Cek kesehatan:

```bash
curl http://localhost:8080/api/status
```

```json
{
  "success": true,
  "code": "SUCCESS",
  "message": "Sistem Backend E-Absensi Siap!",
  "data": { "database": "ok" }
}
```

### Menjalankan test

```bash
go test ./...
```

Untuk menjalankan **Automated API Smoke Test (EPIC 1 s.d. EPIC 6; Epic 7 & 8 belum termasuk)** saat server sedang berjalan (`go run .`):

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\test-api.ps1
```

---

## Quick Start (Coba Cepat)

Setelah server berjalan (`go run .`), buka **terminal kedua** untuk mengirim request.

> **Windows PowerShell:** jangan pakai `curl.exe -d '{...}'` untuk mengirim JSON — PowerShell 5.1 **membuang tanda kutip ganda** sehingga server menerima JSON rusak (`unexpected EOF` / `invalid character`). Pakai **`Invoke-RestMethod`** (paling praktis) atau `curl.exe -d "@file.json"`. Lihat catatan lengkap di [Catatan untuk Tim Frontend](#catatan-untuk-tim-frontend).

**1. Helper (opsional, tempel sekali per sesi PowerShell):**

```powershell
function Call($method, $path, $body, $token) {
  $headers = @{}
  if ($token) { $headers["Authorization"] = "Bearer $token" }
  $p = @{ Method=$method; Uri="http://localhost:8080$path"; Headers=$headers }
  if ($body) { $p["Body"] = ($body | ConvertTo-Json); $p["ContentType"] = "application/json" }
  try { Invoke-RestMethod @p | ConvertTo-Json -Depth 6 }
  catch { "STATUS $([int]$_.Exception.Response.StatusCode): $($_.ErrorDetails.Message)" }
}
```

**2. Cek server hidup:**

```powershell
Call Get "/api/status"
```

**3. Registrasi siswa:**

```powershell
$body = @{
  name     = "Budi Santoso"
  email    = "budi@example.com"
  nisn             = "1234567890"
  password         = "Rahasia123!"
  confirm_password = "Rahasia123!"
  username         = "budi"
} | ConvertTo-Json

Invoke-RestMethod -Method Post -Uri http://localhost:8080/api/v1/auth/register `
  -ContentType "application/json" -Body $body | ConvertTo-Json -Depth 5
```

**4. Login → ambil token:**

```powershell
$login = Invoke-RestMethod -Method Post -Uri http://localhost:8080/api/v1/auth/login `
  -ContentType "application/json" `
  -Body (@{ identifier="budi@example.com"; password="Rahasia123!" } | ConvertTo-Json)

$tok = $login.data.access_token    # access token (15 menit)
$ref = $login.data.refresh_token   # refresh token (7 hari)
$login.data.user.roles             # -> siswa
```

**5. Pakai token:**

```powershell
Call Post "/api/v1/auth/logout-all" @{} $tok
```

> **OTP di mode dev:** karena `SMTP_HOST` kosong, kode OTP (6 karakter alfanumerik uppercase, `A-Z` + `2-9`) dicetak ke **konsol tempat server berjalan**:
> `[DEV-EMAIL] OTP purpose=change_password untuk Budi <budi@example.com> => A7K2Q9`

---

## Environment Variables

| Variabel                   | Default                    | Keterangan                                                                                                                                   |
| -------------------------- | -------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| `APP_ENV`                  | `development`              | `development` atau `production`                                                                                                              |
| `APP_PORT`                 | `8080`                     | Port HTTP server                                                                                                                             |
| `DB_USER`                  | —                          | User PostgreSQL                                                                                                                              |
| `DB_PASSWORD`              | —                          | Password PostgreSQL                                                                                                                          |
| `DB_HOST`                  | —                          | Host DB (mis. `127.0.0.1`)                                                                                                                   |
| `DB_PORT`                  | —                          | Port DB (mis. `5432`)                                                                                                                        |
| `DB_NAME`                  | —                          | Nama database (`absensi`)                                                                                                                    |
| `DB_SSLMODE`               | —                          | Umumnya `disable` untuk lokal                                                                                                                |
| `JWT_SECRET`               | —                          | Secret access token                                                                                                                          |
| `JWT_REFRESH_SECRET`       | —                          | Secret refresh token                                                                                                                         |
| `JWT_ACCESS_TTL`           | `15m`                      | Masa berlaku access token                                                                                                                    |
| `JWT_REFRESH_TTL`          | `168h`                     | Masa berlaku refresh token (7 hari)                                                                                                          |
| `GOOGLE_CLIENT_ID`         | _(kosong)_                 | Client ID OAuth Google. **Kosong = fitur Google Sign-In nonaktif**                                                                           |
| `SMTP_HOST`                | _(kosong)_                 | Host SMTP. **Kosong = OTP di-log ke konsol (mode dev)**                                                                                      |
| `SMTP_PORT`                | `2525`                     | Port SMTP                                                                                                                                    |
| `SMTP_USER`                | _(kosong)_                 | User SMTP                                                                                                                                    |
| `SMTP_PASS`                | _(kosong)_                 | Password SMTP                                                                                                                                |
| `SMTP_FROM`                | `E-Absensi <no-reply@...>` | Alamat pengirim                                                                                                                              |
| `OTP_LENGTH`               | `8`                        | Panjang OTP dalam karakter (4–10), charset `A-Z` + `2-9`                                                                                     |
| `OTP_TTL`                  | `5m`                       | Masa berlaku kode OTP                                                                                                                        |
| `OTP_RESEND_COOLDOWN`      | `60s`                      | Jeda minimum sebelum kirim ulang OTP                                                                                                         |
| `OTP_MAX_RESEND_PER_HOUR`  | `5`                        | Batas jumlah pengiriman OTP per jam                                                                                                          |
| `OTP_MAX_ATTEMPTS`         | `5`                        | Maks percobaan salah sebelum kode hangus                                                                                                     |
| `PASSWORD_RESET_TOKEN_TTL` | `10m`                      | Umur reset token setelah OTP diverifikasi                                                                                                    |
| `RATE_LIMIT_RPS`           | `5`                        | Rate limit per-IP (request/detik). `0` = nonaktif                                                                                            |
| `RATE_LIMIT_BURST`         | `10`                       | Burst rate limit per-IP                                                                                                                      |
| `CORS_ALLOWED_ORIGINS`     | _(kosong)_                 | Daftar origin web yang diizinkan (dipisah koma). Kosong = default dev (React `:3000` & `:5173`). Lihat [Konfigurasi CORS](#konfigurasi-cors) |

---

## Dokumentasi API per Epic

Kontrak API lengkap dipindah ke file terpisah agar dokumen ini tetap ringkas:

➡️ **[ENDPOINTS.md](ENDPOINTS.md)** — konvensi response, alur autentikasi (JWT & sesi), daftar endpoint, kode error, role, dan rate limit.

### Epic 1 — Authentication & Account

Tersedia di prefix **`/api/v1/auth`**:

- Registrasi siswa (`POST /register`) dengan `confirm_password` wajib.
- Login email/username, Google Sign-In, refresh token dengan rotasi, logout satu device/semua device.
- OTP ganti & reset password: **6 karakter alfanumerik uppercase**, charset `A-Z` + `2-9`, maks **5 percobaan**.
- Password policy 8–72 byte, wajib huruf kecil/besar/angka/simbol, tanpa spasi; password baru tidak boleh sama dengan password lama.
- Access token **15 menit** (header `Authorization: Bearer`), refresh token **7 hari**.
- Otorisasi role (`RequireRoles`) dan rate limit per-IP.

### Epic 2 — User & Role Management

Tersedia di prefix **`/api/v1`**:

- `GET /roles` (`role.assign`) dan `GET /permissions/matrix` (`permission.view`) — read-only RBAC.
- CRUD user admin:
  - `GET /users` — pagination (`page`, `limit`), pencarian `q` pada nama/email/NISN (escape `%`/`_`), filter `role[]`, `status`, dan `include_archived`, urut default `name A-Z`. Response memakai `data.items` + `data.meta`.
  - `GET /users/{id}` — detail user + role.
  - `POST /users` — buat akun staf tanpa password; hanya menerima `name`, `email`, dan `roles[]`; `roles[]` hanya role `assignable=true`.
  - `PATCH /users/{id}/status` — aktif/nonaktif; nonaktif wajib `inactive_reason`, mencabut semua sesi, tidak boleh menonaktifkan diri sendiri/Admin aktif terakhir, dan menolak status yang sama dengan `409 ACCOUNT_ALREADY_ACTIVE`/`ACCOUNT_ALREADY_INACTIVE`.
  - `PUT /users/{id}/roles` — ganti role assignable, role terkunci (`wali_kelas`, `siswa_inti`, `siswa`) dipertahankan; kombinasi tidak valid memakai `422 INVALID_ROLE_COMBINATION`.
  - `PATCH /users/{id}` — ubah nama/email; `updated_at` opsional untuk optimistic locking; email berubah mengosongkan `google_id`; simpan tanpa perubahan tetap sukses tanpa event baru.
  - `DELETE /users/{id}` — hanya akun staf, bukan diri sendiri/Admin terakhir, dan menolak akun yang masih punya riwayat data.

Semua endpoint `/users` wajib **Bearer token + role `admin` + permission granular** (`account.view`, `account.create`, `account.update`, `account.set_status`, `account.delete`, `role.assign`). Response user **tidak pernah** memuat `password_hash` atau `google_id`.

### Epic 3 — Master Data Management

Tersedia di prefix **`/api/v1`**:

- **F3.5 Tahun Ajaran (`/academic-years`)**:
  - `GET /academic-years` & `GET /academic-years/{id}` (`academic_year.view` — Admin & Waka Kurikulum).
  - `POST /academic-years` (`academic_year.create` — **khusus Admin**; Waka Kurikulum `403`). Jika `is_active: true`, tahun ajaran lain otomatis dinonaktifkan dalam 1 transaksi.
  - `PATCH /academic-years/{id}` (`academic_year.update` — Admin & Waka Kurikulum). Wajib menyertakan `updated_at` (_optimistic locking_).
  - `DELETE /academic-years/{id}` (`academic_year.delete` — **khusus Admin**). Menolak dengan `409 ACADEMIC_YEAR_IN_USE` bila sudah memiliki kelas.
- **F3.4 Mata Pelajaran (`/subjects`)**:
  - `GET /subjects` & `GET /subjects/{id}` (`subject.view` — Admin, Waka Kurikulum, Guru Mapel).
  - `POST /subjects` (`subject.create`), `PATCH /subjects/{id}` (`subject.update`, wajib `updated_at`), `DELETE /subjects/{id}` (`subject.delete`) — Admin & Waka Kurikulum.
  - Jika mapel sedang dipakai guru/jadwal, `DELETE` mengembalikan `409 SUBJECT_IN_USE` dengan pesan mengarahkan untuk menonaktifkan (`is_active: false`).
- **F3.3 Kelas (`/classes`)**:
  - `GET /classes` & `GET /classes/{id}` (`class.view` — seluruh 7 role). Pada `GET /classes/{id}`, jika diakses oleh `siswa`/`siswa_inti` untuk kelas selain kelasnya sendiri, daftar anggota siswa (`students`) disembunyikan untuk mencegah kebocoran data.
  - `POST /classes` (`class.create`), `PATCH /classes/{id}` (`class.update`, wajib `updated_at`), `DELETE /classes/{id}` (`class.delete`) — Admin & Waka Kurikulum.
  - Jika kelas masih memiliki siswa/jadwal, `DELETE` mengembalikan `409 CLASS_IN_USE`.
- **F3.2 Data Guru (`/teachers`)**:
  - `GET /teachers/candidates` (atau `/teachers/available-users`) — helper dropdown akun ber-role `guru_mapel` yang belum punya profil guru.
  - `GET /teachers`, `GET /teachers/{id}` (`teacher.view`), `POST /teachers` (`teacher.create`), `PATCH /teachers/{id}` (`teacher.update`, wajib `updated_at`) — Admin & Waka Kurikulum. **Tidak ada endpoint `DELETE`**.
  - `POST /teachers` memvalidasi `user_id` harus ber-role `guru_mapel` (`422 ACCOUNT_NOT_TEACHER_ROLE`), belum memiliki profil guru (`409 TEACHER_PROFILE_ALREADY_EXISTS`), `nip` wajib diisi, dan `subject_ids` minimal 1 mapel aktif.
- **F3.1 Data Siswa (`/students`)**:
  - `GET /students` & `GET /students/{id}` (`student.view` — Admin, Waka Kurikulum, Waka Kesiswaan, Wali Kelas). **Server-side scoping**: untuk Wali Kelas, data otomatis dibatasi hanya siswa pada kelas tanggung jawabnya (`403 FORBIDDEN` bila mengakses siswa/kelas lain).
  - `PATCH /students/{id}` (`student.update` — Admin & Waka Kurikulum, wajib `updated_at`). Hanya memproses whitelist (`name`, `nisn`, `class_id`, `unassign_class`) dan menyinkronkan `name` serta `nisn` ke tabel `users` dalam 1 transaksi. **Tidak ada endpoint `POST` maupun `DELETE`**.

### Epic 4 — Schedule Management

Tersedia di prefix **`/api/v1/schedules`** (jadwal berbasis tanggal spesifik `YYYY-MM-DD`, **tanpa endpoint tambah manual satuan**):

- **F4.1 Download Template (`GET /schedules/template`)**: Khusus Admin (`schedule.download_template`, Waka Kurikulum `403`). Mengunduh file `.xlsx` dengan 6 kolom baku (`Tanggal (YYYY-MM-DD)`, `Jam Mulai (HH:MM)`, `Jam Selesai (HH:MM)`, `Nama Kelas`, `Kode Mata Pelajaran`, `Email Guru`) + 1 baris contoh.
- **F4.2 Import Excel 2 Langkah (`POST /schedules/import/preview` & `POST /schedules/import/confirm`)**: Khusus Admin (`schedule.import`).
  - _Preview_: Unggah `multipart/form-data` field `file` (`.xlsx`). Mengelompokkan baris menjadi `valid_rows`, `skipped_rows` (slot `class_id + date + start_time` sudah ada di DB), dan `error_rows`, serta menerbitkan `import_token` (berlaku 30 menit).
  - _Confirm_: Kirim `{ "import_token": "..." }` untuk melakukan _batch insert_ baris valid dalam 1 transaksi (`ON CONFLICT DO NOTHING`).
- **F4.3 Lihat Jadwal (`GET /schedules` & `GET /schedules/{id}`)**: Permission `schedule.view` (seluruh role) dengan filter `date_from`, `date_to` (default 1 minggu berjalan Senin–Minggu), `class_id`, `teacher_id`, `subject_id`, `type` (`pelajaran`|`kegiatan`).
  - **Scoping otomatis per role**: Admin/Waka melihat seluruh sekolah; Guru Mapel dipaksa hanya `teacher_id` miliknya; Wali Kelas/Siswa Inti/Siswa dipaksa hanya `class_id` kelasnya (`403 FORBIDDEN` bila mengakses kelas lain).
- **F4.4 Ubah Jadwal (`PATCH /schedules/{id}`)**: Admin & Waka Kurikulum (`schedule.update`). Wajib `updated_at` (`409 STALE_DATA`) dan menolak bentrok slot kelas/guru (`409 SCHEDULE_SLOT_CONFLICT`).
- **F4.6 Konversi Kegiatan (`PATCH /schedules/{id}/convert-to-activity` & `PATCH /schedules/{id}/revert-to-lesson`)**: Admin & Waka Kurikulum (`schedule.convert_activity`).
  - _Convert_: Wajib `activity_name` & `updated_at`, mengubah `type = "kegiatan"`, mengembalikan `subject_id: null` di response, dan tetap mempertahankan `teacher_id`.
  - _Revert_: Mengembalikan `type = "pelajaran"` dan mengosongkan `activity_name` (menolak `409 SCHEDULE_IN_USE` bila sudah memiliki data absensi kegiatan).
- **F4.5 Hapus Jadwal (`DELETE /schedules/{id}`)**: Khusus Admin (`schedule.delete`, Waka Kurikulum `403`). Menolak `409 SCHEDULE_IN_USE` bila jadwal sudah dipakai absensi/jurnal/kegiatan.

### Epic 5 — Student Attendance

Tersedia di prefix **`/api/v1`** (`/schedules/{id}/attendance-form`, `/schedules/{id}/attendances`, `/attendances`, `/leave-requests`, `/permission-letters`):

- **F5.1 Input Absensi Siswa via Ceklis (`Guru Mapel`)**:
  - `GET /schedules/{id}/attendance-form` & `POST /schedules/{id}/attendances` (`attendance.input`).
  - **Gerbang Kehadiran Guru (Epic 6 → Epic 5):** Form ceklis absensi siswa hanya terbuka setelah guru mengonfirmasi kehadirannya (`F6.2`) pada jadwal tersebut (`status` = `hadir` atau `guru_pengganti`). Jika belum konfirmasi, server menolak dengan `403 ATTENDANCE_FORM_NOT_AVAILABLE`.
  - Seluruh siswa kelas otomatis ditampilkan dengan default `hadir`, sedangkan siswa yang memiliki pengajuan izin/sakit berstatus `disetujui` pada hari tersebut otomatis ter-_pre-fill_ (`izin`/`sakit`) dan terkunci (`is_locked_by_leave_request: true`, `source = "auto_from_leave_request"`).
  - Submit ceklis mencatat `source = "ceklis_guru"`, menolak duplikasi submit (`409 ATTENDANCE_ALREADY_RECORDED`), dan langsung memicu perhitungan ulang Alpha harian (`F5.10`) dalam 1 transaksi DB.
- **F5.2 Input Absensi Fallback (`Wali Kelas`)**:
  - Menggunakan endpoint `GET /schedules/{id}/attendance-form` & `POST /schedules/{id}/attendances` (`attendance.input_fallback`).
  - Hanya terbuka untuk Wali Kelas dari kelas jadwal tersebut **setelah** jam selesai pelajaran (`end_time`) lewat dan guru tidak hadir (`status = "tidak_hadir"`). Mencatat `source = "fallback_wali_kelas"`.
- **F5.3 Ubah Status Absensi Siswa (`PATCH /attendances/{id}`)**:
  - Permission `attendance.update`, wajib menyertakan `updated_at` (_optimistic locking_ → `409 STALE_DATA`), mencatat `source = "manual_edit"`, dan menghitung ulang Alpha harian (`F5.10`).
  - **Batas Waktu & Cakupan Role:** Guru Mapel hanya dapat mengubah absensi pada **hari yang sama**; Wali Kelas dapat mengubah untuk siswa di kelas perwaliannya dalam semester aktif; Admin & Waka Kurikulum untuk seluruh sekolah.
- **F5.4 & F5.5 Lihat, Rekap, & Export Absensi Siswa**:
  - `GET /attendances` (`attendance.view`): Daftar detail absensi berhalaman + ringkasan jumlah status (`total`, `hadir`, `izin`, `sakit`, `alpha`, `dispensasi`). Siswa & Siswa Inti di-scope ketat hanya melihat data dirinya sendiri.
  - `GET /attendances/recap` (`attendance.view`): Rekap agregasi per siswa dengan dukungan `preset=today|this_week|this_month` atau `date_from`/`date_to`, lengkap dengan jumlah hari Alpha harian dan status peringatan dini (`3/5/9` hari).
  - `GET /attendances/export` (`attendance.export` — Admin, Waka Kurikulum, Waka Kesiswaan, Wali Kelas): Mengunduh file `.xlsx` rekap absensi siswa dan mencatat event `ATTENDANCE_EXPORTED`.
- **F5.6 & F5.7 Pengajuan & Verifikasi Izin/Sakit Siswa (`/leave-requests`)**:
  - `POST /leave-requests` (`leave_request.submit` — Siswa & Siswa Inti): Pengajuan `izin` atau `sakit` untuk diri sendiri pada hari ini **sebelum pukul `09:00` WIB** (`422 LEAVE_REQUEST_DEADLINE_PASSED` bila lewat). Mendukung `multipart/form-data` (upload file bukti `JPG/PNG/WEBP/PDF <= 5 MB`) maupun JSON. Maksimal 1 pengajuan per siswa per tanggal (`409 LEAVE_REQUEST_ALREADY_ACTIVE`).
  - `PATCH /leave-requests/{id}/approve` & `PATCH /leave-requests/{id}/reject` (`leave_request.review` — Wali Kelas): Keputusan bersifat final (`409 LEAVE_REQUEST_ALREADY_REVIEWED` bila sudah diproses).
    - **Approve (`disetujui`):** Otomatis mengisi `student_attendances` pada seluruh jadwal pelajaran kelas di tanggal tersebut dengan `status = izin/sakit` dan `source = "auto_from_leave_request"`.
    - **Reject (`ditolak`):** Otomatis mengisi `student_attendances` pada seluruh jadwal pelajaran kelas di tanggal tersebut dengan `status = "alpha"` dan `source = "auto_from_leave_request"`, lalu menghitung ulang Alpha (`F5.10`).
- **F5.8 Upload Surat Izin Pulang (Tatib) & Surat Dispensasi (`/permission-letters`)**:
  - `POST /permission-letters` (`permission_letter.upload` — khusus `siswa_inti`): Mengunggah bukti foto/PDF surat `pulang_tatib` atau `dispensasi` untuk siswa di kelas yang sama (`403 STUDENT_OUT_OF_SCOPE` jika siswa kelas lain). Bersifat _append-only_ (tanpa edit/hapus).
  - `GET /permission-letters` (`attendance.view`): Melihat daftar surat izin sesuai cakupan role.
- **F5.9 Status Izin/Sakit Kelas Hari Ini (`GET /leave-requests/class-today` & `GET /leave-requests`)**:
  - Widget khusus untuk Siswa Inti & Guru Mapel guna melihat siapa saja siswa di kelas yang mengajukan izin/sakit hari ini (`draft`/`disetujui`/`ditolak`) **tanpa** mengekspos alasan pribadi (`reason`) maupun file bukti (`evidence_file_url`).
- **F5.10 Perhitungan Akumulasi Alpha & Peringatan Dini (`GET /attendances/alpha-warnings`)**:
  - Siswa dihitung **1 hari Alpha** (`alpha_daily_summaries.is_alpha = true`) apabila **> 75%** (`lesson_alpha * 4 > lesson_total * 3`) dari total jam pelajaran terjadwal di kelasnya pada hari tersebut berstatus `alpha` murni.
  - Saat akumulasi hari Alpha siswa dalam 1 tahun ajaran melintasi ambang **3 hari**, **5 hari**, atau **9 hari**, sistem otomatis mencatat `alpha_warning_logs` dan event `ALPHA_WARNING_TRIGGERED`.

### Epic 6 — Teacher Attendance & QR

Tersedia di prefix **`/api/v1/teacher-attendance`**:

- **F6.1 Generate QR Code & Kode Cadangan (`POST /teacher-attendance/qr/generate`)**:
  - Permission `teacher_attendance.generate_qr` (`siswa_inti`, `wali_kelas`).
  - Otomatis mendeteksi jadwal bertipe `pelajaran` yang sedang berlangsung saat ini (`Asia/Jakarta`, `start_time <= now <= end_time`) pada kelas pemanggil (`422 SCHEDULE_NOT_ACTIVE` bila tidak ada jadwal aktif, `422 SCHEDULE_TYPE_NOT_SUPPORTED` bila jadwal bertipe `kegiatan`).
  - Menghasilkan `qr_token` (32 karakter hex) dan `backup_code` (6 karakter alfanumerik huruf besar tanpa karakter ambigu `0/O/1/I/L`) di _in-memory cache_ dengan **TTL 30 detik** (`expires_in_seconds: 30`). Hanya 1 pasang token/kode aktif per `schedule_id` pada satu waktu.
- **F6.2 Konfirmasi Kehadiran Guru (`POST /teacher-attendance/confirm`)**:
  - Permission `teacher_attendance.confirm` (`guru_mapel`).
  - Menerima `qr_token` (`confirmation_method = "qr_scan"`) atau `backup_code` (`confirmation_method = "kode_cadangan"`). Menolak dengan `400 QR_CODE_INVALID` atau `400 QR_CODE_EXPIRED` bila token tidak valid/kedaluwarsa, serta `409 TEACHER_ATTENDANCE_ALREADY_RECORDED` bila sudah tercatat.
  - **Deteksi Otomatis Guru Pengganti:** Jika guru yang scan adalah guru terjadwal → `status = "hadir"`; jika guru lain → `status = "guru_pengganti"` (`is_substitute: true`).
  - Mengembalikan `attendance_form_unlocked: true` sehingga aplikasi mobile guru dapat langsung membuka form ceklis absensi siswa (`F5.1`).
- **F6.3 Pencatatan Otomatis Guru Tidak Hadir (Background Worker & On-Read Sync)**:
  - Setiap jadwal `pelajaran` yang telah melewati `end_time` tanpa konfirmasi kehadiran otomatis dicatat ke `teacher_attendances` dengan `status = "tidak_hadir"` dan menulis audit log `TEACHER_ATTENDANCE_MARKED_ABSENT` (`actor_user_id = NULL`), sekaligus membuka gerbang _fallback_ untuk Wali Kelas (`F5.2`).
- **F6.4 Lihat Rekap, Tambah Keterangan, & Koreksi Status Kehadiran Guru**:
  - `GET /teacher-attendance` & `GET /teacher-attendance/{id}` (`teacher_attendance.view`): Menyajikan daftar kehadiran guru berhalaman beserta objek `summary` (`total_sessions`, `total_hadir`, `total_guru_pengganti`, `total_tidak_hadir`, `attendance_rate_percent`). Untuk `guru_mapel`, data dipaksa _server-side_ hanya untuk jadwal miliknya.
  - `PATCH /teacher-attendance/{id}/keterangan` (`teacher_attendance.annotate` — Admin & Waka Kurikulum): Mengisi/mengubah catatan `keterangan` dengan _optimistic locking_ `updated_at` (`409 STALE_DATA`).
  - `PATCH /teacher-attendance/{id}/correct` (alias `/status`, `teacher_attendance.annotate` — Admin & Waka Kurikulum): Mengoreksi status kehadiran guru (`hadir`, `guru_pengganti`, `tidak_hadir`) dengan `confirmation_method = "koreksi_admin"`, wajib menyertakan `reason` (`422 REASON_REQUIRED`) dan `updated_at` (`409 STALE_DATA`).
- **F6.5 Export Laporan Kehadiran Guru (`GET /teacher-attendance/export`)**:
  - Permission `teacher_attendance.export` (Admin & Waka Kurikulum). Mengunduh file `.xlsx` laporan kehadiran guru sesuai filter `date_from`, `date_to`, `preset` (`this_week`|`this_month`), `teacher_id`, `class_id`, dan `status`.

### Epic 7 — Teaching Journal

Tersedia di prefix **`/api/v1`** (`/schedules/{id}/journal`, `/journals`):

- **F7.1 Isi & Ubah Jurnal Mengajar (`POST /schedules/{id}/journal`, `PATCH /journals/{id}`)**:
  - Permission `journal.fill` (`guru_mapel`). Hanya guru yang tercatat sebagai `schedules.teacher_id` pada jadwal tersebut, dan hanya pada **hari yang sama** dengan tanggal jadwal (`403 JOURNAL_EDIT_WINDOW_CLOSED` bila lewat).
  - `POST` membuat satu jurnal per jadwal (`409 JOURNAL_ALREADY_EXISTS` bila sudah ada). `PATCH` menerima `materi` dan/atau `deskripsi_kegiatan` serta wajib `updated_at` (`409 STALE_DATA`).
  - Jurnal berlaku untuk jadwal `pelajaran` maupun `kegiatan`, dan **tidak bergantung** pada konfirmasi kehadiran guru (Epic 6).
- **F7.2 Lihat & Unduh Jurnal (`GET /journals`, `GET /journals/{id}/download`)**:
  - `journal.view` untuk Guru Mapel (hanya jurnal miliknya) dan `journal.view_all` untuk Admin & Waka Kurikulum (seluruh sekolah).
  - `GET /journals` default rentang **bulan berjalan**; filter `date_from`, `date_to`, `teacher_id`, `class_id`, `subject_id`, `is_filled`, `page`, `limit`. Response memuat `items`, `summary` (`total_schedules`, `total_filled`, `total_unfilled`, `completion_rate_percent`), dan `meta`.
  - Jurnal yang belum diisi pada jadwal yang sudah lewat diberi `status_label: "Guru Mapel tidak mengisi jurnal"`.
  - `GET /journals/{id}/download` menghasilkan PDF ringkas; Guru Mapel hanya dapat mengunduh jurnal miliknya.
- **F7.3 Export Rekap Jurnal (`GET /journals/export`)**:
  - Permission `journal.view_all` (Admin & Waka Kurikulum). Menghasilkan `.xlsx` rekap seluruh jadwal beserta status pengisian dan mencatat event `JOURNAL_EXPORTED`.
- **F7.4 Koreksi Jurnal oleh Admin (`PATCH /journals/{id}/correct`)**:
  - Permission `journal.manage` (khusus Admin), wajib `materi`, `deskripsi_kegiatan`, dan `updated_at`; **tanpa batas hari yang sama**. Mencatat event `JOURNAL_CORRECTED`.
- **F7.5 Pengingat Jurnal Otomatis (Background Worker)**:
  - Worker berjalan setiap 1 menit. Jadwal yang `end_time`-nya sudah lewat dan belum punya jurnal dicatat **sekali** ke `journal_reminder_logs` dan event `JOURNAL_REMINDER_TRIGGERED`. Tidak ada endpoint publik untuk log pengingat ini.

### Epic 8 — School Activity Attendance

Tersedia di prefix **`/api/v1`**:

- **F8.1 Lihat Peserta Kegiatan (`GET /schedules/{id}/activity-participants`)**:
  - Permission `activity_attendance.view_participants` / `activity_attendance.view_all`; role `wali_kelas` (kelas perwaliannya), Admin, Waka Kurikulum, dan Waka Kesiswaan. Hanya untuk jadwal `type = "kegiatan"` (`422 SCHEDULE_TYPE_NOT_SUPPORTED`).
  - Response memuat `schedule`, `is_already_recorded`, dan `participants` (default `hadir`; siswa dengan izin/sakit disetujui otomatis terisi dan ditandai `pre_filled_from_leave: true`).
- **F8.2 Input/Ubah Absensi Kegiatan (`POST /schedules/{id}/activity-attendance`)**:
  - Permission `activity_attendance.fill`; **role efektif hanya `wali_kelas` dari kelas jadwal tersebut**. Dijaga dua lapis: middleware permission (seed `029` hanya memberi grant ke `wali_kelas`) dan validasi `FindIDsByWaliKelas` di service (`403 FORBIDDEN` untuk role lain atau wali kelas dari kelas lain).
  - Body `items[]` berisi `student_id`, `status`, dan `note` opsional. Status valid: `hadir`, `izin`, `sakit`, `alpha`, `dispensasi`. Upsert; `201 CREATED` saat baru dan `200 SUCCESS` saat memperbarui (`is_update: true`).
- **F8.3 Sinkronisasi Otomatis Izin/Sakit**:
  - Saat Wali Kelas menyetujui/menolak pengajuan izin/sakit (Epic 5), seluruh jadwal `kegiatan` kelas tersebut pada tanggal itu ikut di-upsert dengan source `auto_from_leave_request` (`izin`/`sakit` saat disetujui, `alpha` saat ditolak).
- **F8.4 Lihat, Filter, & Koreksi Absensi Kegiatan (`GET /activity-attendance`, `PATCH /activity-attendance/{id}/correct`)**:
  - `activity_attendance.view_participants` / `view_all`: Wali Kelas melihat kelasnya, Admin/Waka melihat seluruh sekolah.
  - Filter: `date_from`, `date_to` (default bulan berjalan), `class_id`, `activity_name`, `status`, `page`, `limit`.
  - Koreksi memakai `activity_attendance.manage` (Admin & Waka Kurikulum), wajib `status`, `alasan_koreksi`, dan `updated_at` (`409 STALE_DATA`), serta mencatat `ACTIVITY_ATTENDANCE_CORRECTED`.
- **F8.5 Export Absensi Kegiatan (`GET /activity-attendance/export`)**:
  - Permission `activity_attendance.view_participants` / `view_all`. Menghasilkan `.xlsx`; bila tidak ada data, server membalas `200 SUCCESS` dengan `data.exported_count: 0`.

**Kontrak umum:**

- **Base URL (lokal):** `http://localhost:8080`
- Semua response memakai envelope `{ success, code, message, data }` (+ `errors[]` saat error validasi/konflik).
- `errors[]` berbentuk objek `{ field, code, message }`, bukan array string.
- Branching di frontend **wajib** memakai field `code`, bukan `message`.
- Detail endpoint, status HTTP, dan kode error: lihat **[ENDPOINTS.md](ENDPOINTS.md)**.

---

## Skenario Uji Manual

Daftar skenario untuk memverifikasi Epic 1 & 2 secara manual (PowerShell). Kolom **Hasil**: ✅ = sudah diverifikasi pada server lokal; ⬜ = belum diuji ulang setelah perubahan terakhir.

| #   | Skenario                       | Aksi                                                           | Diharapkan                                                                       | Hasil                                     |
| --- | ------------------------------ | -------------------------------------------------------------- | -------------------------------------------------------------------------------- | ----------------------------------------- |
| 1   | Health check                   | `GET /api/status`                                              | 200 `SUCCESS`                                                                    | ✅ `SUCCESS`                              |
| 2   | Registrasi baru                | `POST /register` (email/NISN baru)                             | 201 `AUTH_REGISTER_SUCCESS`, role `siswa`                                        | ✅ 201 `AUTH_REGISTER_SUCCESS`            |
| 3   | Registrasi duplikat            | `POST /register` (email sama)                                  | 409 `CONFLICT`                                                                   | ✅ 409 `CONFLICT`                         |
| 4   | Validasi field                 | `POST /register` (email/NISN/password tidak valid)             | 422 `VALIDATION_ERROR` + `errors[]`                                              | ✅ 422 `VALIDATION_ERROR`                 |
| 5   | Login benar                    | `POST /login`                                                  | 200 `AUTH_LOGIN_SUCCESS`                                                         | ✅ 200 `AUTH_LOGIN_SUCCESS`               |
| 6   | Refresh (rotasi)               | `POST /refresh` token valid                                    | 200 `AUTH_REFRESH_SUCCESS`, token baru                                           | ✅ 200 `AUTH_REFRESH_SUCCESS`             |
| 7   | Refresh token lama             | `POST /refresh` token **lama** (sudah dipakai)                 | 401 `AUTH_SESSION_REVOKED`                                                       | ✅ 401 `AUTH_SESSION_REVOKED`             |
| 8   | Request OTP ganti pw           | `POST /change-password/request`                                | 200 `OTP_REQUESTED`, `attempts_remaining=5`, `expires_at`                        | ⬜ belum diuji ulang                      |
| 9   | Cooldown OTP                   | request lagi < 60 detik                                        | 429 `OTP_RESEND_TOO_SOON` + `retry_after_seconds` + header `Retry-After`         | ⬜ belum diuji ulang                      |
| 10  | OTP salah                      | `POST /change-password/verify-otp` kode ngawur                 | 400 `OTP_INVALID` + `attempts_remaining` menurun                                 | ⬜ belum diuji ulang                      |
| 11  | OTP benar                      | `POST /change-password/verify-otp` kode dari konsol            | 200 `OTP_VERIFIED` + `reset_token`                                               | ⬜ belum diuji ulang                      |
| 12  | Simpan password baru           | `POST /change-password/confirm` dengan `reset_token`           | 200 `AUTH_PASSWORD_CHANGED`                                                      | ⬜ belum diuji ulang                      |
| 13  | Sesi lama dicabut              | `POST /refresh` token sebelum ganti pw                         | 401 `AUTH_SESSION_REVOKED`                                                       | ⬜ belum diuji ulang                      |
| 14  | Password lama mati             | `POST /login` password lama                                    | 401 `AUTH_INVALID_CREDENTIALS`                                                   | ⬜ belum diuji ulang                      |
| 15  | Password baru jalan            | `POST /login` password baru                                    | 200 `AUTH_LOGIN_SUCCESS`                                                         | ⬜ belum diuji ulang                      |
| 16  | Reset (forgot)                 | `POST /forgot-password` → `verify-otp` → `reset`               | 200 `OTP_REQUESTED` → `OTP_VERIFIED` → `AUTH_PASSWORD_CHANGED`                   | ⬜ belum diuji ulang                      |
| 17  | Anti-enumerasi                 | `POST /forgot-password` email **tak terdaftar**                | 200 `OTP_REQUESTED` (tidak membocorkan)                                          | ✅ 200 `OTP_REQUESTED`                    |
| 18  | Google belum diatur            | `POST /google` (`GOOGLE_CLIENT_ID` kosong)                     | 503 `AUTH_GOOGLE_DISABLED`                                                       | ✅ 503 `AUTH_GOOGLE_DISABLED`             |
| 19  | Logout satu device             | `POST /logout`                                                 | 200 `AUTH_LOGOUT_SUCCESS`                                                        | ✅ 200 `AUTH_LOGOUT_SUCCESS`              |
| 20  | Logout semua                   | `POST /logout-all`                                             | 200 `AUTH_LOGOUT_SUCCESS`                                                        | ✅ 200 `AUTH_LOGOUT_SUCCESS`              |
| 21  | Lockout akun                   | 5× login gagal                                                 | gagal #1–4 = 401, **#5 = 429 `AUTH_ACCOUNT_LOCKED`**                             | ✅ #1–4 401, #5 429                       |
| 22  | CORS origin diizinkan          | `OPTIONS` dengan `Origin: http://localhost:3000`               | 204 + `Access-Control-Allow-Origin`                                              | ✅ 204 + header                           |
| 23  | CORS origin terlarang          | `OPTIONS` dengan `Origin: http://evil.example.com`             | 403                                                                              | ✅ 403                                    |
| 24  | Rate limit                     | 40 request cepat ke `/login`                                   | sebagian `429 RATE_LIMITED` + `Retry-After: 60`                                  | ✅ 11 lolos / 29 = 429, `Retry-After: 60` |
| 25  | OTP 5× salah                   | salah 5× lalu coba kode benar                                  | salah #1–4 = 400, **#5 = 429 `OTP_TOO_MANY_ATTEMPTS`**; kode benar tetap ditolak | ⬜ belum diuji ulang                      |
| 26  | Password lemah                 | register/ganti dengan `aaaaaaaa`                               | 422 `VALIDATION_ERROR` + `errors[].code = PASSWORD_*`                            | ⬜ belum diuji ulang                      |
| 27  | Konfirmasi beda                | `confirm_password` ≠ `new_password`                            | 422 `VALIDATION_ERROR` + `PASSWORD_MISMATCH`                                     | ⬜ belum diuji ulang                      |
| 28  | Password sama                  | password baru = password lama                                  | 400 `AUTH_PASSWORD_SAME`                                                         | ⬜ belum diuji ulang                      |
| 29  | Reset token dipakai 2×         | `POST /change-password/confirm` dengan token yang sama         | 401 `AUTH_RESET_TOKEN_INVALID`                                                   | ⬜ belum diuji ulang                      |
| 30  | Daftar role                    | `GET /roles` dengan token Admin                                | 200 `SUCCESS`, data `roles[]` + `assignable`                                     | ✅ 200, 7 role                            |
| 31  | Matriks permission             | `GET /permissions/matrix` dengan token Admin                   | 200 `SUCCESS`, data `roles`, `permissions`, `grants`                             | ✅ 200, 7 permission/7 grant              |
| 32  | Default deny                   | `GET /roles` dengan token siswa                                | 403 `FORBIDDEN`                                                                  | ✅ 403 `FORBIDDEN`                        |
| 33  | Tanpa token                    | `GET /roles` tanpa header Bearer                               | 401 `UNAUTHORIZED`                                                               | ✅ 401 `UNAUTHORIZED`                     |
| 34  | Daftar user (Admin)            | `GET /users` dengan token Admin                                | 200 `USER_LIST`, `data.items` + `data.meta` default `page=1`, `limit=20`         | ✅ 200 `USER_LIST`                        |
| 35  | Urutan default                 | `GET /users`                                                   | Nama terurut A–Z                                                                 | ✅ `Budi Santoso` → `Phase Three Admin`   |
| 36  | Escape wildcard `q`            | `GET /users?q=%25` dan `?q=_`                                  | Hanya mencocokkan karakter literal `%`/`_`                                       | ✅ masing-masing 1 user                   |
| 37  | Filter role & status           | `GET /users?role[]=guru_mapel&status=active`                   | 200, hanya user dengan role/status tersebut                                      | ✅ 200                                    |
| 38  | Validasi query                 | `?page=0`, `?limit=101`, `?status=deleted`, role tidak dikenal | 422 `VALIDATION_ERROR`                                                           | ✅ 422                                    |
| 39  | Detail user                    | `GET /users/{id}`                                              | 200, `data` `UserAdminResponse` + `roles[]`                                      | ✅ 200                                    |
| 40  | Buat akun staf                 | `POST /users` (`roles: ["guru_mapel"]`)                        | 201 `CREATED`, `password_hash=NULL`, `is_active=true`                            | ✅ 201                                    |
| 41  | Email duplikat (create)        | `POST /users` dengan email terdaftar                           | 409 `EMAIL_ALREADY_EXISTS`                                                       | ✅ 409                                    |
| 42  | Role terkunci (create)         | `POST /users` (`roles: ["wali_kelas"]`)                        | 422 `ROLE_NOT_ASSIGNABLE`                                                        | ✅ 422                                    |
| 43  | Ubah profil                    | `PATCH /users/{id}` dengan/tanpa `updated_at`                  | 200 `SUCCESS`                                                                    | ✅ 200                                    |
| 44  | Optimistic locking             | `PATCH /users/{id}` dengan `updated_at` lama                   | 409 `STALE_DATA`                                                                 | ✅ 409                                    |
| 45  | Email berubah → Google dicabut | `PATCH /users/{id}` email baru                                 | `google_id` di DB menjadi `NULL`                                                 | ✅ `NULL`                                 |
| 46  | Email duplikat (update)        | `PATCH /users/{id}` email milik user lain                      | 409 `EMAIL_ALREADY_EXISTS`                                                       | ✅ 409                                    |
| 47  | Email tidak valid              | `PATCH /users/{id}` email rusak                                | 422 `INVALID_EMAIL`                                                              | ✅ 422                                    |
| 48  | Ganti role + role terkunci     | `PUT /users/{id}/roles` pada user ber-role `wali_kelas`        | 200, `wali_kelas` tetap ada                                                      | ✅ `waka_kurikulum,wali_kelas`            |
| 49  | Nonaktif + cabut sesi          | `PATCH /users/{id}/status` `is_active=false`                   | 200; semua sesi user `revoked_at` terisi; refresh lama 401                       | ✅ 0 sesi aktif                           |
| 50  | Aktifkan kembali               | `PATCH /users/{id}/status` `is_active=true`                    | 200; `inactive_reason`/`deactivated_at` NULL, `failed_login_attempts=0`          | ✅                                        |
| 51  | Reason wajib/valid             | `is_active=false` tanpa/`inactive_reason` salah                | 422 `FIELD_REQUIRED` / `INVALID_INACTIVE_REASON`                                 | ✅ 422                                    |
| 52  | Akun siswa dikunci             | `PATCH`/`DELETE /users/{id}` target siswa                      | 422 `ACCOUNT_TYPE_NOT_EDITABLE`                                                  | ✅ 422                                    |
| 53  | Aksi pada diri sendiri         | `DELETE`/`PATCH status`/cabut admin sendiri                    | 403 `SELF_ACTION_FORBIDDEN`                                                      | ✅ 403                                    |
| 54  | Non-admin                      | `GET /users` dengan token siswa                                | 403 `FORBIDDEN`                                                                  | ✅ 403                                    |
| 55  | Hapus akun staf                | `DELETE /users/{id}`                                           | 200 `SUCCESS`                                                                    | ✅ 200                                    |
| 56  | Hapus akun berriwayat          | `DELETE` user yang direferensikan tabel riwayat                | 409 `ACCOUNT_HAS_HISTORY`                                                        | ✅ 409                                    |
| 57  | Tanpa token (users)            | `GET /users` tanpa header Bearer                               | 401 `UNAUTHORIZED`                                                               | ✅ 401                                    |
| 58  | Status sudah sama              | `PATCH status` nonaktif lagi / aktif lagi                      | 409 `ACCOUNT_ALREADY_INACTIVE` / `ACCOUNT_ALREADY_ACTIVE`                        | ✅ 409                                    |
| 59  | Role kosong/tidak valid        | `PUT /users/{id}/roles` `[]` atau campur staf+siswa            | 422 `INVALID_ROLE_COMBINATION`                                                   | ✅ 422                                    |

> **Belum diuji (butuh kredensial eksternal, bukan bug):** jalur **sukses** Google Sign-In (perlu `GOOGLE_CLIENT_ID` + `id_token` asli) dan pengiriman email via **SMTP asli** (selama `SMTP_HOST` kosong, OTP dicetak ke konsol).

---

## Catatan untuk Tim Frontend

**Umum**

- Gunakan field `code` untuk logika percabangan.
- Simpan `access_token` & `refresh_token` di secure storage (Keychain/Keystore, untuk web hindari `localStorage` bila memungkinkan).
- Setiap `401 AUTH_TOKEN_EXPIRED` → panggil `/refresh` **sekali**, lalu ulangi request. Bila refresh gagal → paksa login ulang.
- Setiap `AUTH_SESSION_REVOKED` → bersihkan token & login ulang.
- Setelah **ganti/reset password** atau **logout-all** → paksa login ulang (sesi lama hangus).
- Perhatikan `device_info` saat login untuk memudahkan audit sesi.
- **OTP sekarang 8 karakter alfanumerik uppercase** (contoh `A7K2Q9B3`), memakai `A-Z` + `2-9`; karakter `0/O/1/I/L` dihindari agar tidak ambigu.
- Alur ganti/reset password: `request` → `verify-otp` (dapat `reset_token`) → `confirm`/`reset` (kirim `reset_token` + `new_password` + `confirm_password`).
- `reset_token` berumur pendek dan **sekali pakai**; minta OTP baru otomatis membatalkan token lama.
- Response OTP menyertakan `attempts_remaining`, `expires_at`, dan `retry_after_seconds` (saat cooldown).
- Field error menyebut nama kolom: contoh `{ "field": "email", "code": "EMAIL_ALREADY_EXISTS", "message": "..." }` untuk manajemen akun; registrasi memakai `EMAIL_TAKEN`.
- `confirm_password` wajib pada register, change password, dan reset password; nilainya harus sama dengan password baru.
- `GET /roles` wajib Bearer token dengan permission `role.assign`. Endpoint `GET /permissions/matrix` tidak diekspos sesuai aturan F2.7 PRD.
- Semua endpoint `/api/v1/users` wajib **Bearer token + role `admin`**. UI Admin sebaiknya tetap menyembunyikan aksi yang tidak diizinkan, tetapi server adalah sumber kebenaran.
- Response user **tidak pernah** memuat `password_hash` atau `google_id`. `POST /users` membuat akun staf tanpa password; jangan mengirim field password ke endpoint tersebut.
- Payload `roles` memakai **nama role** (contoh `guru_mapel`), bukan `id`. Hanya role dengan `assignable: true` yang boleh dikirim. Role terkunci (`wali_kelas`, `siswa_inti`, `siswa`) dipertahankan otomatis saat `PUT /users/{id}/roles`.
- `PATCH /users/{id}` menerima `updated_at` **opsional** dari response detail. Bila dikirim dan sudah tidak cocok, server membalas `409 STALE_DATA`; GET ulang detail lalu ulangi perubahan — jangan retry dengan `updated_at` lama.
- Menonaktifkan akun mencabut seluruh sesinya; user tersebut akan menerima `401 UNAUTHORIZED` pada request berikutnya. Aktivasi mereset alasan nonaktif dan counter login gagal.
- Aksi pada akun sendiri (`DELETE`, ubah status, cabut role Admin sendiri) ditolak `403 SELF_ACTION_FORBIDDEN`. Penghapusan akun yang masih punya riwayat data ditolak `409 ACCOUNT_HAS_HISTORY`.
- `GET /users` mendukung `q` (nama/email/NISN), `role[]` (nama role, boleh lebih dari satu), `status=active|inactive`, `include_archived`, `page`, dan `limit`. Karakter `%`/`_` pada `q` dicari sebagai teks literal. Akun terarsip disembunyikan secara default.
- **Alur QR Kehadiran Guru → Ceklis Absensi Siswa (Epic 6 & Epic 5):**
  1. `siswa_inti` atau `wali_kelas` memanggil `POST /api/v1/teacher-attendance/qr/generate` untuk menampilkan QR (`qr_token`) dan kode cadangan 6 karakter (`backup_code`) di layar kelas. Pasang _countdown timer_ **30 detik** (`expires_in_seconds: 30`) di UI; jika habis, panggil endpoint generate ulang.
  2. `guru_mapel` memindai QR atau mengetik kode cadangan ke `POST /api/v1/teacher-attendance/confirm`. Jika sukses (`attendance_form_unlocked: true`), arahkan langsung ke halaman form ceklis absensi siswa `GET /api/v1/schedules/{id}/attendance-form`.
  3. Pada form ceklis absensi siswa, baris siswa dengan `is_locked_by_leave_request: true` harus ditampilkan dalam kondisi _disabled/locked_ di UI karena status `izin`/`sakit`-nya sudah disetujui Wali Kelas.
  4. Jika jam pelajaran sudah selesai (`end_time` lewat) dan guru tidak hadir (`status = "tidak_hadir"`), Wali Kelas dapat membuka form yang sama (`form_mode: "fallback_wali_kelas"`) dan menyubmit absensi siswa.
- **Jurnal Mengajar (Epic 7):** form isi/ubah jurnal hanya aktif untuk guru terjadwal pada **hari yang sama**. Setelah lewat hari tersebut, perubahan hanya bisa dilakukan Admin lewat `PATCH /journals/{id}/correct`. Gunakan `updated_at` dari response untuk optimistic locking.
- **Absensi Kegiatan (Epic 8):** form peserta dan submit absensi kegiatan hanya untuk jadwal `type = "kegiatan"`. `POST /schedules/{id}/activity-attendance` hanya bisa dipakai **Wali Kelas dari kelas jadwal tersebut**; role lain akan menerima `403 FORBIDDEN`.
- **Upload Bukti Izin/Sakit (`POST /api/v1/leave-requests`) & Surat Tatib/Dispensasi (`POST /api/v1/permission-letters`):**
  - Gunakan `Content-Type: multipart/form-data` dengan field file `evidence_file` (mendukung `.jpg`, `.jpeg`, `.png`, `.webp`, `.pdf` maksimal **5 MB**). File yang berhasil diunggah dapat diakses melalui path statis `/uploads/...`.

**Mobile & Desktop**

- Simpan token di secure storage platform.
- Google Sign-In: gunakan SDK native (Google Sign-In Android/iOS, atau `google_sign_in`) untuk memperoleh `id_token`, lalu kirim ke `/auth/google`.

**Web**

- Google Sign-In: Google Identity Services (GIS) → `id_token` → `/auth/google`.
- CORS sudah aktif. Origin dev default (React): `http://localhost:3000` (CRA) dan `http://localhost:5173` (Vite). Detail & cara ganti: lihat [Konfigurasi CORS](#konfigurasi-cors).

**Windows PowerShell (pengujian manual)**

- **Jangan** kirim JSON inline dengan `curl.exe -d '{...}'` di PowerShell 5.1 — tanda kutip ganda dibuang sehingga server menerima JSON rusak (`unexpected EOF` / `invalid character`). Pilih salah satu:
  - **`Invoke-RestMethod`** (paling praktis):
    ```powershell
    Invoke-RestMethod -Method Post -Uri http://localhost:8080/api/v1/auth/login `
      -ContentType "application/json" `
      -Body (@{ identifier="budi@example.com"; password="Rahasia123!" } | ConvertTo-Json)
    ```
  - **File body** (bila tetap ingin `curl.exe`): simpan `{"identifier":"...","password":"..."}` ke `body.json`, lalu
    ```powershell
    curl.exe -s -X POST http://localhost:8080/api/v1/auth/login -H "Content-Type: application/json" -d "@body.json"
    ```
- Kirim token lewat header: `Authorization: Bearer <access_token>`.
- Untuk melihat **status code** + isi body saat gagal, bungkus dengan `try/catch`:
  ```powershell
  try {
    Invoke-RestMethod -Method Post -Uri $url -ContentType "application/json" -Body ($body | ConvertTo-Json)
  } catch {
    "STATUS $([int]$_.Exception.Response.StatusCode): $($_.ErrorDetails.Message)"
  }
  ```
- Kode **OTP** (mode dev) tercetak di **konsol tempat server berjalan**, bukan di response.

---

## Konfigurasi CORS

CORS mengatur **website (origin) mana yang browser-nya boleh memanggil API**. Ini **hanya berlaku untuk frontend web** — mobile & desktop tidak terpengaruh.

- **Default (dev, bila `CORS_ALLOWED_ORIGINS` kosong):**
  `http://localhost:3000`, `http://localhost:5173`, `http://127.0.0.1:3000`, `http://127.0.0.1:5173`
  (React CRA = `:3000`, Vite = `:5173`.)
- **Mengganti origin** — isi `CORS_ALLOWED_ORIGINS` (dipisah koma), contoh:
  ```
  CORS_ALLOWED_ORIGINS=http://localhost:3000,https://absensi.sekolah.sch.id
  ```
- **Production** — isi domain asli, contoh:
  ```
  CORS_ALLOWED_ORIGINS=https://absensi.sekolah.sch.id,https://admin.absensi.sekolah.sch.id
  ```

Detail teknis: method `GET, POST, PUT, PATCH, DELETE, OPTIONS`; header `Origin, Content-Type, Accept, Authorization`; `Allow-Credentials: true`; preflight `OPTIONS` ditangani otomatis; hasil preflight di-cache 12 jam.

> **Kenapa daftar eksplisit, bukan `*`?** Karena kita memakai `Allow-Credentials: true` (agar browser mengirim header `Authorization`). Aturan CORS melarang kombinasi `*` + credentials, dan daftar eksplisit juga mencegah website lain memanggil API kita.

> **Catatan:** CORS **bukan** pengganti autentikasi. Endpoint yang butuh login tetap wajib menyertakan token yang valid. CORS hanya gerbang "website mana" — bukan "user mana".

---

## Roadmap

- [x] **Epic 1 — Authentication & Account**
  - [x] Registrasi, login manual, sesi + refresh (rotasi)
  - [x] OTP ganti & reset password
  - [x] Google Sign-In (login, auto-link staf, & registrasi siswa)
  - [x] Otorisasi role (`RequireRoles`) & invalidasi sesi saat password berubah
  - [x] Rate limit per-IP
  - [x] CORS untuk frontend web
- [x] **Epic 2 — User & Role Management**
  - [x] Fondasi RBAC: `RequirePermission`, `GET /roles`, `GET /permissions/matrix`
  - [x] CRUD user & role (Fase 3)
- [x] **Epic 3 — Master Data Management**
  - [x] Tahun Ajaran (`F3.5`), Mata Pelajaran (`F3.4`), Kelas (`F3.3`), Data Guru (`F3.2`), Data Siswa (`F3.1`)
- [x] **Epic 4 — Schedule Management**
  - [x] Template Excel (`F4.1`), Import 2 Langkah Preview & Confirm (`F4.2`), Lihat Jadwal & Scoping Role (`F4.3`), Ubah Jadwal (`F4.4`), Konversi Kegiatan (`F4.6`), Hapus Jadwal (`F4.5`)
- [x] **Epic 5 — Student Attendance**
  - [x] Form & Submit Ceklis Absensi Guru (`F5.1`), Fallback Wali Kelas (`F5.2`), Ubah Status Absensi (`F5.3`), Lihat/Rekap/Export Excel (`F5.4`–`F5.5`), Pengajuan & Verifikasi Izin/Sakit (`F5.6`–`F5.7`), Upload Surat Pulang Tatib & Dispensasi (`F5.8`), Widget Kelas Hari Ini (`F5.9`), Akumulasi Alpha & Peringatan Dini 3/5/9 Hari (`F5.10`)
- [x] **Epic 6 — Teacher Attendance & QR**
  - [x] Generate QR & Kode Cadangan 30 Detik (`F6.1`), Konfirmasi Kehadiran & Deteksi Guru Pengganti (`F6.2`), Background Auto-Absent (`F6.3`), Rekap/Keterangan/Koreksi Status (`F6.4`), Export Excel (`F6.5`)
- [x] **Epic 7 — Teaching Journal**
  - [x] Isi & Ubah Jurnal (`F7.1`), Lihat & Unduh PDF (`F7.2`), Export Excel (`F7.3`), Koreksi Admin (`F7.4`), Pengingat Jurnal Otomatis (`F7.5`)
- [x] **Epic 8 — School Activity Attendance**
  - [x] Lihat Peserta Kegiatan (`F8.1`), Input/Ubah Absensi Kegiatan (`F8.2`), Sinkronisasi Otomatis Izin/Sakit (`F8.3`), Lihat/Filter/Koreksi (`F8.4`), Export Excel (`F8.5`)
- [x] **Epic 9 — Homeroom Management**
  - [x] Penugasan Wali Kelas (`F9.1`), Daftar Kelas & Wali Kelas (`F9.2`), Daftar Eligible & Undang Siswa (`F9.3`), Penetapan/Pencabutan Siswa Inti (`F9.4`), Anggota Kelas (`F9.5`)
- [x] **Epic 10 — Academic Year Migration**
  - [x] Preview & Eksekusi Migrasi Semester/Kenaikan Kelas (`F10.1`), Auto-Deaktivasi Tanpa Kelas 30 Hari (`F10.2`), Auto-Arsip Alumni 30 Hari (`F10.3`), Riwayat Migrasi (`F10.4`)
- [x] **Epic 13 — Activity Log**
  - [x] Audit log terstruktur dengan `is_system_actor` & `idempotency_key` (`GET /activity-logs`, `GET /activity-logs/:id`)
- [ ] **Epic 11, 12, 14** (Reporting, Notification, Dashboard)
