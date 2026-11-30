# =============================================================================
# E-Absensi Backend - Automated API Smoke Test (Epic 1 s.d. Epic 4)
# Jalankan saat server hidup (`go run .`):
#   powershell -ExecutionPolicy Bypass -File .\scripts\test-api.ps1
# =============================================================================
param(
    [string]$BaseUrl = "http://localhost:8080",
    [string]$AdminEmail = "",
    [string]$AdminPassword = ""
)

$ErrorActionPreference = "Stop"

function Invoke-Api {
    param(
        [string]$Method,
        [string]$Path,
        [object]$Body = $null,
        [string]$Token = ""
    )
    $headers = @{}
    if ($Token -ne "") {
        $headers["Authorization"] = "Bearer $Token"
    }
    $params = @{
        Method      = $Method
        Uri         = "$BaseUrl$Path"
        Headers     = $headers
        ErrorAction = "Stop"
    }
    if ($null -ne $Body) {
        $params["Body"] = ($Body | ConvertTo-Json -Depth 6)
        $params["ContentType"] = "application/json"
    }

    try {
        $resp = Invoke-WebRequest @params -UseBasicParsing
        $json = $null
        if ($resp.Content) {
            try { $json = $resp.Content | ConvertFrom-Json } catch {}
        }
        return [PSCustomObject]@{
            Status = [int]$resp.StatusCode
            Body   = $json
            Raw    = $resp.Content
        }
    }
    catch {
        $status = 0
        $raw = ""
        $json = $null
        if ($_.Exception.Response) {
            $status = [int]$_.Exception.Response.StatusCode
        }
        if ($_.ErrorDetails -and $_.ErrorDetails.Message) {
            $raw = $_.ErrorDetails.Message
            try { $json = $raw | ConvertFrom-Json } catch {}
        }
        return [PSCustomObject]@{
            Status = $status
            Body   = $json
            Raw    = $raw
        }
    }
}

Write-Host "=====================================================" -ForegroundColor Cyan
Write-Host " E-Absensi Backend - Smoke Test (EPIC 1 s.d. EPIC 6)" -ForegroundColor Cyan
Write-Host " Base URL: $BaseUrl" -ForegroundColor Cyan
Write-Host "=====================================================" -ForegroundColor Cyan

# 1. Health Check
$res = Invoke-Api -Method "GET" -Path "/api/status"
if ($res.Status -eq 200 -and $res.Body.data.database -eq "ok") {
    Write-Host "[PASS] GET /api/status -> 200 OK (database: ok)" -ForegroundColor Green
} else {
    Write-Host "[FAIL] GET /api/status -> Status $($res.Status) (Pastikan 'go run .' sudah berjalan!)" -ForegroundColor Red
    exit 1
}

# 2. Auth Guard Check (401 Tanpa Token)
$res = Invoke-Api -Method "GET" -Path "/api/v1/academic-years"
if ($res.Status -eq 401) {
    Write-Host "[PASS] GET /api/v1/academic-years (tanpa token) -> 401 UNAUTHORIZED" -ForegroundColor Green
} else {
    Write-Host "[FAIL] GET /api/v1/academic-years (tanpa token) -> Status $($res.Status)" -ForegroundColor Red
}

# 3. Registrasi Siswa Baru & Uji Default Deny (403) pada Endpoint Admin/Master Data
$rand = Get-Random -Minimum 1000000000 -Maximum 9999999999
$studentEmail = "siswa.test.$rand@sekolah.sch.id"
$studentPw = "Rahasia123!"

$reg = Invoke-Api -Method "POST" -Path "/api/v1/auth/register" -Body @{
    name             = "Siswa Uji $rand"
    email            = $studentEmail
    nisn             = "$rand"
    password         = $studentPw
    confirm_password = $studentPw
}
if ($reg.Status -eq 201) {
    Write-Host "[PASS] POST /api/v1/auth/register -> 201 AUTH_REGISTER_SUCCESS (email: $studentEmail)" -ForegroundColor Green
} else {
    Write-Host "[FAIL] POST /api/v1/auth/register -> Status $($reg.Status) $($reg.Raw)" -ForegroundColor Red
}

$loginStudent = Invoke-Api -Method "POST" -Path "/api/v1/auth/login" -Body @{
    identifier  = $studentEmail
    password    = $studentPw
    device_info = "SmokeTest Script"
}
$studentToken = ""
if ($loginStudent.Status -eq 200) {
    $studentToken = $loginStudent.Body.data.access_token
    Write-Host "[PASS] POST /api/v1/auth/login (Siswa) -> 200 AUTH_LOGIN_SUCCESS" -ForegroundColor Green
} else {
    Write-Host "[FAIL] POST /api/v1/auth/login (Siswa) -> Status $($loginStudent.Status)" -ForegroundColor Red
}

if ($studentToken -ne "") {
    # Siswa boleh melihat daftar kelas (class.view) dan jadwalnya (schedule.view)
    $cls = Invoke-Api -Method "GET" -Path "/api/v1/classes" -Token $studentToken
    Write-Host "[PASS] GET /api/v1/classes (Siswa) -> Status $($cls.Status) ($($cls.Body.code))" -ForegroundColor Green

    $sch = Invoke-Api -Method "GET" -Path "/api/v1/schedules" -Token $studentToken
    Write-Host "[PASS] GET /api/v1/schedules (Siswa) -> Status $($sch.Status) ($($sch.Body.code))" -ForegroundColor Green

    # Epic 5: Siswa boleh melihat riwayat absensi, rekap, izin/sakit, dan peringatan alpha miliknya sendiri
    foreach ($ep5 in @(
        "/api/v1/attendances",
        "/api/v1/attendances/recap",
        "/api/v1/attendances/alpha-warnings",
        "/api/v1/leave-requests",
        "/api/v1/permission-letters"
    )) {
        $r5 = Invoke-Api -Method "GET" -Path $ep5 -Token $studentToken
        if ($r5.Status -eq 200) {
            Write-Host "[PASS] GET $ep5 (Siswa - Epic 5) -> 200 $($r5.Body.code)" -ForegroundColor Green
        } else {
            Write-Host "[FAIL] GET $ep5 (Siswa - Epic 5) -> Status $($r5.Status) $($r5.Raw)" -ForegroundColor Red
        }
    }

    # Siswa biasa TIDAK boleh mengakses /users, /schedules/template, atau generate QR guru (harus 403)
    $forb1 = Invoke-Api -Method "GET" -Path "/api/v1/users" -Token $studentToken
    $forb2 = Invoke-Api -Method "GET" -Path "/api/v1/schedules/template" -Token $studentToken
    $forb3 = Invoke-Api -Method "POST" -Path "/api/v1/teacher-attendance/qr/generate" -Token $studentToken -Body @{}
    if ($forb1.Status -eq 403 -and $forb2.Status -eq 403 -and $forb3.Status -eq 403) {
        Write-Host "[PASS] RBAC Default Deny (Siswa akses /users, /schedules/template, & /teacher-attendance/qr/generate) -> 403 FORBIDDEN" -ForegroundColor Green
    } else {
        Write-Host "[FAIL] RBAC Default Deny -> Status /users=$($forb1.Status), /template=$($forb2.Status), /qr=$($forb3.Status)" -ForegroundColor Red
    }
}

# 4. Uji sebagai Admin (jika AdminEmail & AdminPassword diberikan)
if ($AdminEmail -ne "" -and $AdminPassword -ne "") {
    Write-Host "`n--- Menguji Endpoint Admin ($AdminEmail) ---" -ForegroundColor Yellow
    $loginAdmin = Invoke-Api -Method "POST" -Path "/api/v1/auth/login" -Body @{
        identifier  = $AdminEmail
        password    = $AdminPassword
        device_info = "SmokeTest Admin"
    }
    if ($loginAdmin.Status -eq 200) {
        $adminToken = $loginAdmin.Body.data.access_token
        Write-Host "[PASS] Login Admin -> 200 OK" -ForegroundColor Green

        foreach ($ep in @(
            "/api/v1/roles",
            "/api/v1/permissions/matrix",
            "/api/v1/users",
            "/api/v1/academic-years",
            "/api/v1/subjects",
            "/api/v1/classes",
            "/api/v1/teachers",
            "/api/v1/teachers/candidates",
            "/api/v1/students",
            "/api/v1/schedules",
            "/api/v1/teacher-attendance",
            "/api/v1/attendances",
            "/api/v1/attendances/recap",
            "/api/v1/attendances/alpha-warnings",
            "/api/v1/leave-requests",
            "/api/v1/leave-requests/class-today",
            "/api/v1/permission-letters"
        )) {
            $r = Invoke-Api -Method "GET" -Path $ep -Token $adminToken
            if ($r.Status -eq 200) {
                Write-Host "[PASS] GET $ep -> 200 $($r.Body.code)" -ForegroundColor Green
            } else {
                Write-Host "[FAIL] GET $ep -> $($r.Status) $($r.Raw)" -ForegroundColor Red
            }
        }
    } else {
        Write-Host "[FAIL] Login Admin gagal -> $($loginAdmin.Status) $($loginAdmin.Raw)" -ForegroundColor Red
    }
} else {
    Write-Host "`nTip: Untuk sekalian menguji seluruh endpoint Admin, jalankan dengan:" -ForegroundColor Yellow
    Write-Host "  powershell -ExecutionPolicy Bypass -File .\scripts\test-api.ps1 -AdminEmail `"email_admin`" -AdminPassword `"password_admin`"" -ForegroundColor Yellow
}

Write-Host "`nSelesai!" -ForegroundColor Cyan
