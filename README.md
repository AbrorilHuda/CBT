# Prototipe Jalur Kritis CAT Offline (Go + SQLite) — Iterasi 2

Prototipe ini dibuat untuk **membuktikan dengan angka** bahwa arsitektur satu binary **Go (tanpa CGO) + SQLite (`modernc.org/sqlite`)** sanggup menangani jalur kritis ujian CAT sekolah secara 100% offline di LAN tertutup pada satu laptop Windows (RAM 8 GB, SSD, CPU 2C/4T).

## Arsitektur & Keputusan Desain

- **Single binary, tanpa CGO**: memakai `modernc.org/sqlite` (pure Go) dan `net/http` standard library (Go 1.22+ `ServeMux`). File migrasi `migrations/*.sql` dan halaman Mode Gladi (`gladi.html`, `gladi_dashboard.html`) di-embed ke dalam binary (`//go:embed`).
- **Dependensi eksternal minimal (pure Go)**:
  - `modernc.org/sqlite`: driver SQLite pure Go tanpa CGO.
  - `golang.org/x/crypto/bcrypt`: hashing password untuk akun admin/guru/proktor.
  - `github.com/skip2/go-qrcode`: pustaka kecil pure Go tanpa dependensi tambahan untuk menghasilkan QR Code PNG pada endpoint `GET /qr` agar mudah dicetak/dipindai HP saat Mode Gladi.
- **Group commit adaptif (Single-goroutine batch writer)**: seluruh operasi tulis dikirim via channel ke satu goroutine penulis. Penulis langsung memproses item pertama dan segera menguras (non-blocking) seluruh item lain yang sudah menunggu di antrean hingga `batch-size` (default `200`) dalam **satu transaksi SQLite** — tanpa menunggu timer tetap 50 ms. Saat idle, latensi tulis turun ke orde beberapa milidetik; saat sibuk, request yang datang selama `COMMIT` berjalan otomatis membentuk batch berikutnya. Opsi `-batch-linger` (default `0ms`) tersedia jika ingin menahan singkat agar batch lebih padat. Respons HTTP dikirim hanya setelah `COMMIT` berhasil; jika `COMMIT` gagal, seluruh permintaan dalam batch menerima error.
- **Default `synchronous=full`**: mode aman dipilih sebagai default agar data tahan terhadap mati listrik mendadak / OS crash (tetap bisa diubah ke `normal` lewat `-sync normal` bila diperlukan).
- **Instrumentasi sisi server**: histogram latensi fixed-bucket tanpa dependensi (`internal/metrics`) mencatat p50/p95/p99 per endpoint, waktu tunggu antrean writer (`queue_wait`), durasi commit (`commit_duration`), koneksi aktif (`ConnState`), dan jumlah goroutine di `GET /debug/stats` serta reset antar skenario di `POST /debug/stats/reset` (hanya loopback atau header `X-Debug-Secret`).
- **Keamanan login murid**:
  - Setiap murid memiliki **PIN acak 8 karakter** (alfabet tanpa `0/O/1/I/l`), disimpan hanya sebagai `HMAC-SHA256(PIN, secret_server)` dan dibandingkan secara constant-time (tanpa bcrypt agar login serentak tidak membebani CPU).
  - Login murid wajib menyertakan `{nis, pin, token_ujian, device_id}`. `token_ujian` berfungsi sebagai pintu yang bisa dibuka/tutup oleh proktor (`POST /api/proktor/exams/{id}/token`).
  - **Rate limit login** in-memory per NIS dan per IP (default: 5 gagal -> tunda 60 detik, HTTP `429` + `Retry-After`).
  - **Proteksi takeover sesi**: login ulang dari `device_id` yang sama langsung menggantikan sesi lama (refresh/tab baru). Login dari `device_id` berbeda ditolak dengan HTTP `409` (`code: "needs_release"`) selama sesi lama aktif dalam 90 detik terakhir; diizinkan otomatis setelah sunyi > 90 detik, atau segera setelah proktor memanggil `POST /api/proktor/users/{id}/release`.
  - Kolom `kunci` tidak pernah dimasukkan ke DTO `StudentQuestion` (baik di `/api/exams/{id}/start` maupun `/api/gladi/pack`).

## Struktur Direktori

```text
cmd/
  server/      # HTTP API server + auto-submit + mode gladi + QR + cetak IP LAN
  seed/        # Pembuat data uji aman (-reset default false, kartu_ujian.csv, tanpa password bawaan)
  loadgen/     # Penguji beban ringan (pure Go goroutine, retry backoff+jitter, cetak histogram server)
  crashcheck/  # Alat uji ketahanan kill -9 / taskkill /F (verifikasi 0 jawaban hilang)
internal/
  auth/        # PIN HMAC-SHA256, rate limiter per NIS/IP, proteksi takeover, bcrypt admin/proktor
  exam/        # Pengacakan soal berbasis blok group_id, start, answers, heartbeat, submit, gladi pack
  metrics/     # Histogram latensi sisi server (fixed-bucket, tanpa dependensi)
  store/       # SQLite WAL, read/write pool, migrasi, adaptive group commit writer
  httpapi/     # Handler API, gzip, /debug/stats, /gladi, /gladi/dashboard, /qr
migrations/    # File migrasi SQL (.sql) yang di-embed ke binary
loadtest/      # Skrip k6 dengan retry backoff+jitter dan pembacaan kartu_ujian.csv
RESULTS.md     # Riwayat hasil Iterasi 1 + hasil pengukuran Iterasi 2
```

---

## 1. Cara Build untuk Windows (`windows/amd64`, Tanpa CGO)

### Di Windows (PowerShell)

```powershell
$env:CGO_ENABLED="0"
$env:GOOS="windows"
$env:GOARCH="amd64"

go build -trimpath -ldflags="-s -w" -o bin\cat-server.exe .\cmd\server
go build -trimpath -ldflags="-s -w" -o bin\cat-seed.exe .\cmd\seed
go build -trimpath -ldflags="-s -w" -o bin\cat-loadgen.exe .\cmd\loadgen
go build -trimpath -ldflags="-s -w" -o bin\cat-crashcheck.exe .\cmd\crashcheck
```

### Cross-compile dari Linux / macOS

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/cat-server.exe ./cmd/server
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/cat-seed.exe ./cmd/seed
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/cat-loadgen.exe ./cmd/loadgen
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/cat-crashcheck.exe ./cmd/crashcheck
```

---

## 2. Seed Data Uji (Aman, Tanpa Kredensial Bawaan)

```powershell
.\bin\cat-seed.exe -db cat.db -media media -csv kartu_ujian.csv -students 1000 -questions 40 -duration 90
```

Perilaku keamanan `cat-seed`:
- **`-reset` default `false`**: jika `cat.db` sudah berisi data, `cat-seed` akan **berhenti dengan pesan error** untuk mencegah kehilangan data tidak sengaja. Gunakan `-reset` secara eksplisit hanya jika ingin menghapus ulang.
- **Tidak ada kredensial bawaan**: akun `admin` dibuat menggunakan `-admin-password` jika diberikan, atau dibuatkan **password acak 12 karakter yang hanya dicetak sekali**. Kredensial pengembangan (`admin/admin123`, `guru1/guru123`) hanya tersedia jika flag `-dev` diberikan secara eksplisit.
- **`kartu_ujian.csv`**: berisi `nis,nama,pin` (8 karakter tanpa `0/O/1/I/l`) untuk dicetak bagi murid.

---

## 3. Menjalankan Server

Default memakai `synchronous=full` dan `batch-linger=0ms`:

```powershell
.\bin\cat-server.exe -addr :8080 -db cat.db -media media
```

Flag/env penting:
- `-sync full|normal` (`CAT_SYNC`, default `full`)
- `-batch-size 200` (`CAT_BATCH_SIZE`) & `-batch-linger 0ms` (`CAT_BATCH_LINGER`)
- `-session-active-window 90s` (`CAT_SESSION_ACTIVE_WINDOW`)
- `-login-max-fail 5` (`CAT_LOGIN_MAX_FAIL`) & `-login-lockout 60s` (`CAT_LOGIN_LOCKOUT`)
- `-debug-secret "..."` (`CAT_DEBUG_SECRET`, untuk `POST /debug/stats/reset` dari non-loopback)
- `-gladi` (`CAT_GLADI=1`, mengaktifkan Mode Gladi), `-gladi-green 15`, `-gladi-yellow 40`

Saat menyala, server otomatis mencetak seluruh IP LAN laptop beserta URL `/gladi`, `/gladi/dashboard`, dan `/qr`.

Buka port `8080` di Windows Firewall (PowerShell Administrator):
```powershell
New-NetFirewallRule -DisplayName "CAT Server 8080" -Direction Inbound -Protocol TCP -LocalPort 8080 -Action Allow
```

---

## 4. Menjalankan Uji Beban pada Satu Laptop (Afinitas Core & Prioritas)

Karena pengujian hanya menggunakan **satu laptop** (misal Intel i5 2C/4T = 4 logical processor: CPU 0, 1, 2, 3), pisahkan afinitas core dan prioritas proses agar penguji tidak merebut CPU server:

- Mask **`C`** (heksadesimal `0xC` = biner `1100`) -> logical CPU **2 dan 3** (untuk **server**, prioritas `/high`).
- Mask **`3`** (heksadesimal `0x3` = biner `0011`) -> logical CPU **0 dan 1** (untuk **penguji**, prioritas `/low` atau `BelowNormal`).
*(Pada CPU 8 thread, gunakan misalnya `F0` untuk server dan `0F` untuk penguji.)*

### Contoh di Command Prompt (CMD)

```cmd
:: 1. Jalankan server pada core 2-3 dengan prioritas tinggi
start "CAT Server" /affinity C /high bin\cat-server.exe -addr :8080 -db cat.db -media media -sync full -log-level error

:: 2. Jalankan penguji ringan Go (cmd/loadgen) pada core 0-1 dengan prioritas rendah
start "Loadgen" /affinity 3 /low /b /wait bin\cat-loadgen.exe -base-url http://127.0.0.1:8080 -token TOKEN_UJIAN -csv kartu_ujian.csv -clients 300 -stagger 5s -scenario normal -stress=true -retry=true

:: Atau uji burst ekstrem STAGGER=0 pada 1000 klien untuk membuktikan retry+backoff+jitter
start "Loadgen 1000" /affinity 3 /low /b /wait bin\cat-loadgen.exe -base-url http://127.0.0.1:8080 -token TOKEN_UJIAN -csv kartu_ujian.csv -clients 1000 -stagger 0s -scenario spike-start -retry=true
```

### Contoh dengan k6 (sudah mendukung PIN CSV & `RETRY=1` default)

```cmd
start "k6" /affinity 3 /low /b /wait k6 run -e BASE_URL=http://127.0.0.1:8080 -e VUS=300 -e TOKEN=TOKEN_UJIAN -e CSV_PATH=../kartu_ujian.csv -e RETRY=1 -e STAGGER_SEC=5 loadtest\alur_normal.js
```

> **Penting — Mengapa angka sisi server lebih dipercaya:** Pada pengujian satu mesin, penguji (`k6`/`loadgen`) berbagi CPU, scheduler, dan TCP loopback stack dengan server, sehingga latensi sisi klien sering membengkak oleh antrean scheduler klien sendiri. Selalu jadikan histogram **sisi server** (`GET /debug/stats`: `endpoints.*.p95_ms`, `writer.queue_wait`, `writer.commit_duration`) sebagai acuan utama performa server. Reset statistik antar skenario dengan `curl -X POST http://127.0.0.1:8080/debug/stats/reset`.

---

## 5. Uji Ketahanan (`crashcheck`) & Penjelasan `normal` vs `full`

```powershell
.\bin\cat-crashcheck.exe -mode auto -server-bin .\bin\cat-server.exe -db crash.db -media media -csv kartu_ujian.csv -sync full -clients 200 -kill-after 5s -log ack-full.jsonl
```

> **Klarifikasi penting `normal` vs `full`:** `crashcheck` dengan mematikan paksa proses (`taskkill /F` / `kill -9`) **tidak membedakan** `synchronous=normal` dan `synchronous=full`. Pada kill proses, OS tetap hidup sehingga buffer WAL di page cache OS tetap ditulis ke SSD — keduanya menghasilkan 0 jawaban hilang. Perbedaan `full` baru terlihat jika **listrik mati mendadak atau OS crash/BSOD** (di mode `normal`, beberapa transaksi terakhir di WAL yang belum `fsync` bisa hilang; di mode `full`, setiap `COMMIT` sudah di-`fsync` ke disk). Karena laptop ujian di sekolah bisa saja mengalami gangguan daya/crash dan latensi `full` dengan group commit adaptif tetap sangat rendah, **`full` dijadikan default**.

---

## 6. Mode Gladi (Verifikasi WiFi & Server di Sekolah Sehari Sebelum Ujian)

1. Jalankan server dengan flag `-gladi`:
   ```powershell
   .\bin\cat-server.exe -addr :8080 -db cat.db -media media -gladi
   ```
2. Buka `http://<IP-LAPTOP>:8080/gladi/dashboard` di browser laptop server, login memakai akun admin/proktor.
3. Tampilkan QR Code (`http://<IP-LAPTOP>:8080/qr`) di layar/proyektor atau cetak di kertas agar murid/guru memindai dan membuka `http://<IP-LAPTOP>:8080/gladi` dari HP masing-masing lewat WiFi sekolah.
4. Halaman `/gladi` otomatis mengunduh paket soal + seluruh gambar gladi (tanpa kunci jawaban), melakukan beberapa simpan jawaban & heartbeat dengan retry+backoff, lalu mengirim laporan ke server.
5. Pantau lampu lalu lintas di `/gladi/dashboard`:
   - **HIJAU**: p95 waktu unduh < 15 dtk dan 0 kegagalan -> siap ujian.
   - **KUNING**: p95 waktu unduh < 40 dtk -> perlu perhatian (mis. kurangi ukuran gambar / bagi gelombang).
   - **MERAH**: p95 >= 40 dtk atau banyak gagal -> WiFi/router belum layak untuk jumlah perangkat serentak tersebut.
6. Setelah gladi selesai, klik **Hapus Data Gladi** dan matikan flag `-gladi` (atau nonaktifkan lewat tombol Toggle Gladi) sebelum ujian sesungguhnya.

---

## 7. Keterbatasan Uji & Klaim Kapasitas yang Sah

### Keterbatasan Uji
- Pengujian dilakukan pada **satu laptop Windows (i5-6300U 2C/4T, 8 GB RAM, SSD)** menggunakan **loopback (`127.0.0.1`)** tanpa mesin penguji terpisah, tanpa LAN kabel multi-klien, dan tanpa puluhan/ratusan HP fisik di router WiFi sekolah.
- Pengujian loopback **tidak** mengukur kapasitas airtime WiFi, jumlah klien maksimum router/access point, interferensi kanal radio, maupun kehilangan paket di jaringan sekolah.

### Klaim Kapasitas yang Sah
- **Sisi server (Go + SQLite)** terbukti menangani **hingga sekitar 300 siswa serentak** dengan sangat lega pada satu laptop Windows 8 GB (latensi p95 sisi server jauh di bawah ambang batas, error 0%, RAM < 60 MB).
- **Skala 1000 siswa nyata dan kapasitas jaringan WiFi/LAN sekolah BELUM terbukti** oleh uji loopback ini dan **wajib diverifikasi langsung di lokasi sekolah** menggunakan **Mode Gladi (`/gladi`)** sehari sebelum ujian (atau dibagi bergelombang sesuai hasil lampu lalu lintas gladi).

---

## 8. Tes Otomatis & CI (`-race`)

```powershell
go vet ./...
go test ./...
```

> **Catatan `-race`:** Mesin Windows pengembangan tidak memiliki `gcc`/MinGW sehingga `go test -race ./...` belum dijalankan secara lokal di Windows. Workflow GitHub Actions di [.github/workflows/ci.yml](.github/workflows/ci.yml) disediakan untuk menjalankan `go vet ./...`, `go test -race -v ./...` di runner Linux (`ubuntu-latest`), serta cross-compile `windows/amd64` tanpa CGO.
