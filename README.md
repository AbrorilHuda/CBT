# Prototipe Jalur Kritis CAT Offline (Go + SQLite)

Prototipe ini dibuat untuk **membuktikan dengan angka** bahwa arsitektur satu binary **Go (tanpa CGO) + SQLite (`modernc.org/sqlite`)** sanggup menangani jalur kritis ujian CAT sekolah secara 100% offline di LAN tertutup pada satu laptop Windows (RAM 8 GB, SSD) untuk skala **30 / 100 / 300 / 1000 siswa**.

## Arsitektur & Keputusan Desain

- **Single binary, tanpa CGO**: memakai `modernc.org/sqlite` (pure Go) dan `net/http` standard library (Go 1.22+ `ServeMux` routing, tanpa framework maupun router tambahan). File migrasi `migrations/*.sql` di-embed ke dalam binary (`//go:embed`).
- **Single-goroutine batch writer**: seluruh operasi tulis (`login`/`auth_sessions`, `start`/`exam_sessions`, `answers`, `heartbeat`/`last_seen`, `submit`, dan `auto-submit`) dikirim lewat channel ke **satu goroutine penulis** yang mengelompokkan operasi menjadi **satu transaksi SQLite** setiap `50ms` atau `200` item (keduanya configurable). Respons HTTP dikirim **hanya setelah `COMMIT` berhasil**; jika `COMMIT` gagal, semua permintaan dalam batch menerima error.
- **Read/Write separation**: pembacaan memakai pool koneksi `read-only` (`mode=ro`, `query_only=ON`) terpisah dari koneksi tulis tunggal (`MaxOpenConns=1`) dengan `journal_mode=WAL`, `busy_timeout=5000`, `temp_store=MEMORY`, dan `synchronous` yang bisa dipilih (`normal` atau `full`).
- **Timestamp UNIX (INTEGER)**: seluruh kolom waktu (`mulai`, `selesai`, `started_at`, `deadline_at`, `updated_at`, `created_at`, `last_seen`) memakai Unix timestamp detik (server time sebagai acuan tunggal) agar bebas masalah zona waktu dan cepat diindeks.
- **Keamanan jalur murid**: login murid memakai perbandingan token ujian constant-time (tanpa bcrypt agar 1000 login serentak tidak membebani CPU), cookie sesi opaque `HttpOnly` (hash SHA-256 disimpan di DB), aturan 1 sesi aktif per murid, proteksi kepemilikan sesi antar-murid, dan DTO `StudentQuestion` yang tidak memiliki field `kunci`.

## Struktur Direktori

```text
cmd/
  server/      # HTTP API server + auto-submit goroutine + graceful shutdown
  seed/        # Pembuat data uji (default 1000 murid, 40 soal, media .webp 100-200 KB)
  crashcheck/  # Alat uji ketahanan kill -9 / taskkill /F (verifikasi 0 jawaban hilang)
internal/
  auth/        # Autentikasi murid (token constant-time) & admin/guru (bcrypt)
  exam/        # Pengacakan soal berbasis blok group_id, start, answers, heartbeat, submit, auto-submit
  store/       # SQLite WAL, read/write pool, migrasi, single-goroutine batch writer
  httpapi/     # Handler HTTP, middleware gzip & logging, /healthz, /debug/stats
migrations/    # File migrasi SQL (.sql) yang di-embed saat build
loadtest/      # Skrip k6: alur_normal.js, lonjakan_mulai.js, lonjakan_submit.js
RESULTS.md     # Template tabel hasil pengukuran skala 30/100/300/1000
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
go build -trimpath -ldflags="-s -w" -o bin\cat-crashcheck.exe .\cmd\crashcheck
```

### Cross-compile dari Linux / macOS

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/cat-server.exe ./cmd/server
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/cat-seed.exe ./cmd/seed
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/cat-crashcheck.exe ./cmd/crashcheck
```

Salin folder `bin/` ke laptop Windows sasaran. Tidak ada runtime atau service eksternal yang perlu diinstal.

---

## 2. Seed Data Uji (1000 Murid + 40 Soal + Media Dummy)

Di laptop Windows sasaran (PowerShell):

```powershell
.\bin\cat-seed.exe -db cat.db -media media -students 1000 -questions 40 -duration 90
```

Opsi tambahan:
- `-token ABC123` : tentukan token ujian manual (default: 6 karakter acak)
- `-reset=true` : bersihkan tabel sebelum seed ulang (default `true`)

Catat **TOKEN UJIAN** yang dicetak di akhir proses seed (biasanya selesai dalam < 1 detik).
Akun yang dibuat:
- Murid: `NIS0001` s.d. `NIS1000` (login dengan `nis` + `token`)
- Admin/Guru: `admin` / `admin123`, `guru1` / `guru123`

---

## 3. Menjalankan Server

### Dengan Flag CLI (PowerShell)

Mode `synchronous=normal` (default):

```powershell
.\bin\cat-server.exe -addr :8080 -db cat.db -media media -sync normal -batch-size 200 -batch-interval 50ms
```

Mode `synchronous=full`:

```powershell
.\bin\cat-server.exe -addr :8080 -db cat.db -media media -sync full -batch-size 200 -batch-interval 50ms
```

### Dengan Environment Variable atau File Config JSON

Environment variable yang didukung:
`CAT_ADDR`, `CAT_DB`, `CAT_MEDIA`, `CAT_SYNC`, `CAT_BATCH_SIZE`, `CAT_BATCH_INTERVAL`, `CAT_LOG_LEVEL`.

Atau dengan file JSON (`-config config.json`):

```json
{
  "addr": ":8080",
  "db": "cat.db",
  "media": "media",
  "sync": "normal",
  "batch_size": 200,
  "batch_interval": "50ms",
  "log_level": "info"
}
```

### Akses Lewat LAN & Firewall Windows

1. Cek IP LAN laptop server di PowerShell:
   ```powershell
   ipconfig
   ```
   (misal: `192.168.1.10`)
2. Buka port TCP `8080` di Windows Defender Firewall (jalankan PowerShell sebagai Administrator):
   ```powershell
   New-NetFirewallRule -DisplayName "CAT Server 8080" -Direction Inbound -Protocol TCP -LocalPort 8080 -Action Allow
   ```
3. Verifikasi dari mesin lain di LAN:
   ```bash
   curl http://192.168.1.10:8080/healthz
   curl http://192.168.1.10:8080/debug/stats
   ```

Tekan `Ctrl+C` untuk graceful shutdown (server akan menyelesaikan request aktif dan melakukan flush seluruh antrean batch writer sebelum keluar).

---

## 4. Menjalankan Uji Beban k6 dari Mesin Lain Lewat LAN

Pastikan [k6](https://k6.io/) terpasang di mesin penguji (laptop lain dalam satu jaringan WiFi/LAN agar CPU mesin penguji tidak mengganggu pengukuran laptop server).

Ganti `192.168.1.10` dengan IP laptop server dan `TOKEN_UJIAN` dengan token dari `cat-seed`.
> **Catatan:** Sebelum berpindah skenario atau skala (30 -> 100 -> 300 -> 1000), jalankan ulang `cat-seed.exe` (dan restart server) agar kondisi sesi dan tabel `answers` kembali bersih.

### A. Alur Normal (Login -> Start -> Media -> 40 Soal + Heartbeat 25d -> Submit)

```bash
k6 run -e BASE_URL=http://192.168.1.10:8080 -e VUS=30   -e TOKEN=TOKEN_UJIAN loadtest/alur_normal.js
k6 run -e BASE_URL=http://192.168.1.10:8080 -e VUS=100  -e TOKEN=TOKEN_UJIAN loadtest/alur_normal.js
k6 run -e BASE_URL=http://192.168.1.10:8080 -e VUS=300  -e TOKEN=TOKEN_UJIAN loadtest/alur_normal.js
k6 run -e BASE_URL=http://192.168.1.10:8080 -e VUS=1000 -e TOKEN=TOKEN_UJIAN loadtest/alur_normal.js
```

### B. Alur Normal Mode Stres (Laju Simpan 3-5x Lipat)

Tambahkan `-e STRESS=1`:

```bash
k6 run -e BASE_URL=http://192.168.1.10:8080 -e VUS=300 -e TOKEN=TOKEN_UJIAN -e STRESS=1 loadtest/alur_normal.js
```

(Opsional: tambahkan `-e FETCH_MEDIA=0` jika ingin menguji murni jalur DB/API tanpa beban unduh `.webp`).

### C. Lonjakan Mulai (Semua VU Login + Start dalam 5 Detik)

```bash
k6 run -e BASE_URL=http://192.168.1.10:8080 -e VUS=300  -e TOKEN=TOKEN_UJIAN loadtest/lonjakan_mulai.js
k6 run -e BASE_URL=http://192.168.1.10:8080 -e VUS=1000 -e TOKEN=TOKEN_UJIAN loadtest/lonjakan_mulai.js
```

### D. Lonjakan Submit (Semua VU Submit Serentak dalam 5 Detik)

```bash
k6 run -e BASE_URL=http://192.168.1.10:8080 -e VUS=300  -e TOKEN=TOKEN_UJIAN loadtest/lonjakan_submit.js
k6 run -e BASE_URL=http://192.168.1.10:8080 -e VUS=1000 -e TOKEN=TOKEN_UJIAN loadtest/lonjakan_submit.js
```

---

## 5. Menjalankan Uji Ketahanan (`crashcheck`)

Uji ini memverifikasi bahwa **0 jawaban terkonfirmasi (ack) yang hilang** ketika proses server dimatikan paksa (`taskkill /F` / `kill -9`) di tengah beban tulis.

### Mode Otomatis (Disarankan)

Jalankan di laptop server (pastikan tidak ada server lain memakai port `8089` atau DB yang sama):

```powershell
# 1. Uji dengan synchronous=normal
.\bin\cat-seed.exe -db crash.db -media media -students 300
.\bin\cat-crashcheck.exe -mode auto -server-bin .\bin\cat-server.exe -db crash.db -media media -sync normal -clients 200 -kill-after 5s -log ack-normal.jsonl

# 2. Uji dengan synchronous=full
.\bin\cat-seed.exe -db crash.db -media media -students 300
.\bin\cat-crashcheck.exe -mode auto -server-bin .\bin\cat-server.exe -db crash.db -media media -sync full -clients 200 -kill-after 5s -log ack-full.jsonl
```

### Mode Manual (Kill Sendiri dengan `taskkill /F`)

1. Jalankan `cat-server.exe -addr :8080 -db crash.db -sync full`.
2. Di terminal lain: `.\bin\cat-crashcheck.exe -mode load -base-url http://127.0.0.1:8080 -db crash.db -clients 200 -log ack.jsonl`.
3. Di tengah beban, matikan paksa server: `taskkill /F /IM cat-server.exe`.
4. Nyalakan ulang `cat-server.exe` (agar WAL recovery berjalan), lalu hentikan.
5. Verifikasi: `.\bin\cat-crashcheck.exe -mode verify -db crash.db -log ack.jsonl`.

---

## 6. Cara Membaca Hasil & Mengisi `RESULTS.md`

1. **Latensi p95 per endpoint & Error rate** — lihat bagian ringkasan output k6 di akhir run:
   - `http_req_duration{endpoint:login}` -> ambil nilai `p(95)` (target `< 500ms`)
   - `http_req_duration{endpoint:start}` -> ambil nilai `p(95)` (target `< 2000ms`)
   - `http_req_duration{endpoint:save_answer}` -> ambil nilai `p(95)` (target `< 200ms`)
   - `http_req_duration{endpoint:heartbeat}` -> ambil nilai `p(95)`
   - `http_req_duration{endpoint:submit}` -> ambil nilai `p(95)` (target `< 1000ms`)
   - `http_req_failed` -> ambil persentase error (target `< 0.1%`)
   - Jika seluruh threshold terpenuhi, k6 akan memberi tanda centang hijau dan exit code `0`.
2. **Statistik Writer & Memori Proses** — selama beban berjalan (dan tepat setelah selesai), panggil `GET /debug/stats`:
   - `writer.max_queue_len`: puncak antrean writer
   - `writer.avg_batch_size`: rata-rata item per transaksi batch
   - `active_sessions`: jumlah sesi berstatus `berjalan`
   - `memory.sys_mb` / `memory.alloc_mb`: konsumsi memori proses Go
3. **CPU & RAM Laptop Sasaran** — pantau puncak CPU (%) dan Working Set RAM (MB) proses `cat-server.exe` lewat **Task Manager** atau **Resource Monitor** Windows selama puncak beban.
4. Catat seluruh angka ke tabel yang tersedia di [RESULTS.md](RESULTS.md).

---

## 7. Menjalankan Tes Otomatis

```powershell
go vet ./...
go test ./...
```

> **Catatan `-race` di Windows:** `go test -race ./...` memerlukan CGO dan kompiler C (`gcc`/MinGW-w64) di Windows, atau dapat dijalankan di Linux/macOS/WSL (`go test -race ./...`). Build produksi tetap 100% tanpa CGO (`CGO_ENABLED=0`).
