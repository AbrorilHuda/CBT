# CAT Ainul Huda (CAT-AIDA BETA)

**CAT Ainul Huda** adalah sistem **Ujian Berbasis Komputer (Computer Assisted Test)** yang dirancang untuk **Pondok Pesantren Ainul Huda** dan berjalan **100% offline** di jaringan lokal/WiFi sekolah menggunakan **satu laptop Windows** sebagai server — tanpa internet, tanpa Docker, tanpa Redis, dan tanpa layanan eksternal.

Seluruh aplikasi (server Go, database SQLite tertanam, aplikasi ujian santri, panel admin/guru/proktor, rumus matematika KaTeX, font lokal, logo Ainul Huda, serta Mode Gladi) dikemas ke dalam **satu berkas executable (`cat-server.exe`)**.

---

## Fitur Utama

### 1. Aplikasi Ujian Murid (`/`) — Responsif Desktop & HP
- **Login aman per santri**: menggunakan **NIS + PIN unik 8 karakter** (tanpa huruf/angka ambigu `0/O/1/I/l`) + **Token Ujian** yang dikontrol proktor, dilengkapi rate limit anti-brute-force dan proteksi perangkat (`device_id`) agar santri tidak bisa menendang sesi teman.
- **Timer adil (`/ready`)**: waktu ujian baru mulai berjalan setelah paket soal dan seluruh gambar selesai diunduh ke HP/laptop santri.
- **Nyaman di HP maupun Laptop**: pengatur ukuran teks (`A- / A / A+`), navigasi jempol sticky + bottom drawer daftar soal di HP, sidebar navigator + pintasan keyboard (`A–E`, `←/→`) di desktop, tombol **Ragu-ragu**, dan **zoom lightbox** saat gambar diketuk.
- **Tahan WiFi putus-nyambung**: setiap jawaban langsung tersimpan lokal dengan nomor urut (`seq`) dan otomatis dikirim ulang dengan retry+backoff saat WiFi stabil; bila sesi dilepas proktor, antrean jawaban lokal tetap aman dan tersinkronkan setelah login ulang.
- **Konten soal kaya (100% offline)**: mendukung **Pilihan Ganda** & **Esai**, tabel responsif, subskrip/superskrip, gambar di soal maupun pilihan, dan rumus matematika TeX (`\(...\)`, `\[...\]`) dengan **KaTeX offline** (disanitasi ketat di server).

### 2. Panel Pengelola (`/panel`) — Pemisahan Hak Akses Ketat (RBAC)
Panel ini hanya bisa diakses dari IP/jaringan yang diizinkan (`-admin-cidrs`, default: laptop server) dan memisahkan peran secara ketat:

| Peran | Hak Akses |
| --- | --- |
| **`admin`** | Akses penuh: semua fitur, manajemen akun staf, hapus santri/ujian, serta **Backup, Unduh & Restore Live Database** (`VACUUM INTO`). |
| **`guru`** | **Ujian & Bank Soal** (buat/edit ujian, tambah/edit/hapus soal PG & Esai dengan pratinjau KaTeX + unggah gambar) serta **Koreksi Manual Esai & Unduh Rekap Nilai Excel (`.csv`)**. Tidak melihat token pintu ujian atau ruang proktor. |
| **`proktor`** | **Ruang Proktor Live** (buka/tutup/acak Token, monitor progres & status online, 1-klik Release Sesi), **Santri & Kartu PIN** (tambah/impor CSV/Excel, Reset PIN, **Cetak Kartu Ujian** berlogo Ainul Huda), serta **Mode Gladi**. Tidak bisa melihat kunci jawaban atau mengubah nilai. |

### 3. Mode Gladi (`/gladi` & `/gladi/dashboard`)
- Simulasi uji coba WiFi & server di lokasi sekolah sehari sebelum ujian dengan HP nyata + QR Code (`/qr`) dan indikator lampu lalu lintas (Hijau / Kuning / Merah).

### 4. Keamanan & Ketahanan Data
- **SQLite WAL + `synchronous=FULL`** (default) dengan *adaptive group commit* single-writer agar data tahan mati listrik/crash mendadak namun tetap cepat.
- **Backup & Restore konsisten (`VACUUM INTO`)**: backup terjadwal harian, backup otomatis sebelum migrasi, serta **Backup, Unduh `.db`, dan Restore Live atomik** langsung dari `/panel` (dengan backup pengaman otomatis sebelum restore).

---

## Cara Menjalankan

### A. Mode Produksi (Hari Ujian Nyata — Tanpa Terminal / Tanpa `cat-seed`)

#### Pilihan 1: Klik Ganda Langsung (Paling Mudah)
1. Siapkan satu folder kerja bersih (misal `D:\CAT-AinulHuda\`), salin `bin\cat-server.exe` ke sana.
2. **Klik ganda `cat-server.exe`**.
3. Browser otomatis terbuka ke **`http://localhost:8080/setup`** untuk membuat akun **Admin** pertama (halaman `/setup` otomatis terkunci setelah admin dibuat).
4. Login di **`http://localhost:8080/panel`**:
   - Masuk ke **Santri & Kartu PIN** → impor daftar santri dari Excel/CSV → klik **Cetak Kartu Ujian**.
   - Masuk ke **Ujian & Bank Soal** → buat ujian dan isi soal (atau buat akun `guru` di tab **Akun Staf**).
   - Masuk ke **Ruang Proktor** → buka pintu **Token Ujian** saat ujian dimulai.
   - Masuk ke **Sistem & Backup** → tampilkan alamat `http://<IP-LAPTOP>:8080/` atau **QR Code** ke layar agar santri membuka ujian dari HP/laptop mereka.

#### Pilihan 2: Pasang sebagai Windows Service (Disarankan untuk Server Tetap)
Jalankan Command Prompt / PowerShell sebagai **Administrator**:
```cmd
bin\cat-server.exe install -addr :8080 -db data\cat.db -media data\media -log-file data\logs\cat-server.log
bin\cat-server.exe start
```
Server berjalan otomatis di background, auto-restart bila crash, otomatis membuka aturan Windows Firewall port `8080`, dan menyimpan log berotasi ke `data\logs\`. Untuk menghentikan atau mencopot:
```cmd
bin\cat-server.exe stop
bin\cat-server.exe uninstall
```

> **Akses `/panel` dari laptop guru/proktor lain di LAN:** secara default `/panel` hanya boleh diakses dari laptop server. Tambahkan IP/subnet ruang guru lewat flag `-admin-cidrs`, contoh:
> ```cmd
> bin\cat-server.exe -addr :8080 -db data\cat.db -media data\media -admin-cidrs 127.0.0.1/32,192.168.1.0/24
> ```

---

### B. Mode Uji Coba / Development (Data Dummy Cepat)

Gunakan `cat-seed.exe` hanya untuk pengujian lokal (jangan pakai flag `-dev` di produksi):
```powershell
# 1. Buat database uji (20 murid, 12 soal PG+Esai, kartu_ujian.csv, akun dev admin/admin123 & guru1/guru123)
.\bin\cat-seed.exe -db cat.db -media media -csv kartu_ujian.csv -students 20 -questions 12 -essays 2 -dev -reset

# 2. Jalankan server
.\bin\cat-server.exe -addr :8080 -db cat.db -media media
```
- Aplikasi Murid: `http://localhost:8080/` (login pakai `NIS0001`, PIN dari `kartu_ujian.csv`, dan Token yang tercetak saat `cat-seed`).
- Panel Pengelola: `http://localhost:8080/panel` (login pakai `admin` / `admin123`).

Untuk pengembangan frontend dengan live-reload (Vite):
```powershell
# Terminal 1 (frontend Vite di port 5173)
cd web
npm install
npm run dev

# Terminal 2 (backend Go meneruskan non-API ke Vite)
.\bin\cat-server.exe -addr :8080 -db cat.db -media media -dev-proxy http://localhost:5173
```

---

### C. Build dari Source Code (Windows `amd64`, Tanpa CGO)

Prasyarat: **Go 1.23+** dan **Node.js 20+**.

```powershell
# Build lengkap: React+Vite (web/) -> embed ke internal/web/dist -> 4 binary Windows di bin/
.\build.ps1

# Build Go saja (memakai hasil build frontend yang sudah tertanam di internal/web/dist)
.\build.ps1 -SkipWeb
```

Menjalankan tes otomatis:
```powershell
go vet ./internal/... ./cmd/...
go test -count=1 ./internal/... ./cmd/...
```

---

## Struktur Proyek

```text
cmd/
  server/      # Binary utama server CAT (HTTP API, embedded frontend, Windows Service, backup)
  seed/        # Pembuat data uji & kartu_ujian.csv untuk testing
  loadgen/     # Penguji beban ringan (Go)
  crashcheck/  # Penguji ketahanan kill paksa proses (verifikasi 0 jawaban hilang)
internal/
  auth/        # PIN HMAC-SHA256, bcrypt staf, rate limit, proteksi takeover, RBAC
  exam/        # Pengacakan blok wacana, cache paket, sanitasi HTML bluemonday, media_manifest
  httpapi/     # Handler API murid, panel, proktor, gladi, backup/restore, CSRF & CIDR
  metrics/     # Histogram latensi sisi server (/debug/stats)
  store/       # SQLite WAL, adaptive group commit writer, heartbeat memori, backup/restore
  web/         # Embedded SPA (internal/web/dist) + negosiasi .gz & cache immutable
migrations/    # Skema SQLite append-only yang tertanam di binary
web/           # Source code frontend React + Vite + TypeScript (/ murid & /panel pengelola)
loadtest/      # Skrip k6 untuk uji beban
docs/          # Kontrak API OpenAPI 3.1 & audit status
```

---

## Kapasitas & Dokumentasi Teknis Lanjutan

- **Kapasitas teruji**: sisi server (`Go + SQLite`, `sync=FULL`) terbukti stabil hingga sekitar **300 siswa serentak** pada satu laptop Windows (8 GB RAM, SSD, 2C/4T) pada uji loopback. Kapasitas WiFi/router sekolah dan skala lebih besar **wajib diverifikasi di lokasi** menggunakan **Mode Gladi (`/gladi`)** sehari sebelum ujian.
- [PROTOTYPE.md](PROTOTYPE.md) — Catatan teknis arsitektur prototipe, panduan afinitas core uji beban satu laptop, detail `crashcheck`, serta cara memasang CI `-race` di GitHub.
- [RESULTS.md](RESULTS.md) — Riwayat hasil uji beban (k6, `loadgen`, `crashcheck`) dari Iterasi 1 hingga Iterasi 3b.
- [docs/openapi.yaml](docs/openapi.yaml) — Spesifikasi kontrak API OpenAPI 3.1.0.
- [docs/STATUS.md](docs/STATUS.md) — Status audit fitur, perbaikan bug, dan keterbatasan uji yang jujur.
