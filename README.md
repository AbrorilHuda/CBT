# CAT Ainul Huda (CAT-AIDA) `v0.5.0-beta`

> **Status: BETA TEST** — Versi ini siap dipasang untuk uji coba lapangan / gladi sebelum dipakai ujian resmi. Baca daftar fitur, batasan beta, dan checklist pengujian di **[RELEASE_NOTES.md](https://github.com/AbrorilHuda/CBT/releases/tag/cat.beta-test.v.1.0)**.

**CAT Ainul Huda** adalah sistem **Ujian Berbasis Komputer (Computer Assisted Test)** untuk **Pondok Pesantren Ainul Huda** yang berjalan **100% offline** di jaringan lokal/WiFi sekolah menggunakan **satu laptop Windows** sebagai server — tanpa internet, tanpa XAMPP, tanpa Docker, tanpa Redis, dan tanpa layanan eksternal.

Seluruh aplikasi (server Go, database SQLite tertanam, aplikasi ujian santri, panel admin/guru/proktor, editor soal visual, sistem anti-curang, rumus matematika KaTeX, font lokal, logo Ainul Huda, serta Mode Gladi) dikemas ke dalam **satu file executable siap pakai: `cat-server.exe` (~14 MB)**.

---

## Pratinjau Aplikasi

| 1. Setup Awal Admin (`/setup`) | 2. Login Panel Pengelola (`/panel`) |
| :---: | :---: |
| ![Wizard Setup Awal CAT](image-docs/setup.png) | ![Login Panel Admin dan Proktor](image-docs/login.png) |
| *Membuat akun Administrator pertama saat instalasi baru (otomatis terkunci setelah selesai).* | *Pintu masuk khusus Admin, Guru, dan Proktor di jaringan pengelola.* |

| 3. Ruang Proktor & Monitoring Live (`/panel`) | 4. Halaman Login Santri (`/`) |
| :---: | :---: |
| ![Ruang Proktor dan Monitoring Live](image-docs/dashboard.png) | ![Halaman Masuk Peserta Ujian Santri](image-docs/siswa.png) |
| *Kontrol token 3 menit, filter sesi, bunyi lonceng pengawas, antrean anti-curang, dan buka kunci sesi.* | *Santri masuk lewat HP/laptop memakai NIS & PIN 8 karakter ke Mode Standby, lalu masukkan Token Ujian.* |

**5. Contoh Hasil Cetak Kartu Peserta (Putih Polos Hemat Tinta)**

![Contoh Cetak Kartu Peserta CAT Ainul Huda](image-docs/example-kartu-peserta.png)
*Layout 2 kolom siap cetak berlogo Ainul Huda lengkap dengan NIS, Kelas/Ruang, Sesi & jadwal jam fleksibel, serta PIN login 8 karakter.*

---

## Pembaruan Terbaru

- **Alur Login Santri + Mode Standby (Ruang Tunggu):** Santri kini login cukup memakai **NIS** (tidak sensitif huruf besar/kecil) + **PIN 8 Karakter** tanpa perlu Token di layar login. Setelah masuk, santri berada di **Mode Standby** dan tinggal memasukkan **Token Ujian** saat pengawas membuka ujian — selesai mapel 1 bisa langsung kembali ke Ruang Standby untuk memasukkan token mapel berikutnya tanpa login ulang.
- **Token Ujian Berlaku 3 Menit & Rotasi Acak Wajib:** Setiap kali proktor membuka/mengacak token, token otomatis berlaku **3 menit** (opsi 3/5/10 menit atau tanpa batas) dengan **hitung mundur per detik live** di Ruang Proktor. Token yang sudah kedaluwarsa **tidak bisa diaktifkan kembali** dan selalu diputar ke kode acak baru (santri yang sudah masuk sebelum kedaluwarsa tetap aman mengerjakan).
- **Pembagian Sesi Gelombang & Jadwal Fleksibel (Format 24 Jam Penuh):**
  - Input/impor santri mendukung **Kelas/Ruang** & **Sesi** (`NIS, Nama, Kelas, Sesi`), dilengkapi tombol **Bagi Sesi Otomatis** (2–5 sesi) dan ubah sesi manual 1 klik.
  - Jadwal ujian & jadwal tiap sesi (Sesi 1, Sesi 2, dst.) memakai **input 24 jam penuh (`00:00 – 23:59`, tanpa AM/PM)** dan bisa diubah kapan saja. Server otomatis menolak santri Sesi 2 yang mencoba masuk di jam Sesi 1.
  - Filter **Sesi 1 / Sesi 2** langsung tersedia di **Ruang Proktor** dan kolom **Kelas & Sesi** ikut masuk ke ekspor **Rekap Nilai Excel (`.csv`)**.
- **Cetak Kartu Peserta Putih Polos (Hemat Tinta):** Latar belakang kertas otomatis **putih polos murni** saat dicetak, menampilkan **`Kelas/Ruang`**, lencana **Sesi & Jam fleksibel** (bisa diisi dari jadwal ujian, ketik bebas, atau dikosongkan), judul kartu kustom, serta filter cetak per sesi.
- **UI & UX Baru Berbasis Tailwind CSS v4:** Seluruh tampilan **Wizard Setup Awal (`/setup`)**, **Login Staf (`/panel`)** (dengan deteksi otomatis database kosong ke `/setup`), **Sidebar Panel Admin berikon**, *onboarding empty state* interaktif, **Login Santri**, **Ruang Standby**, hingga **Ruang Ujian** telah diperbarui ke **Tailwind CSS v4** (tetap 100% offline dan ringan).
- **Perbaikan Pengelolaan Santri & Staf:** Tab **Akun Staf** kini terpisah penuh (hanya menampilkan akun Guru & Proktor, tidak pernah mencampur murid), dan Admin kini memiliki tombol **Hapus Semua Santri...** dengan **proteksi 3 lapis** (peringatan, centang konfirmasi, dan ketik persis `HAPUS SEMUA`).

---

## Instalasi Langsung (Siap Pakai — Tanpa Coding)

Anda **tidak perlu** menginstal Go, Node.js, database, atau aplikasi pendukung lain. Cukup gunakan 1 file **`cat-server.exe`** (Windows 10/11 64-bit).

### Langkah 1 — Siapkan Folder & Jalankan Aplikasi
1. Buat satu folder khusus di laptop server, misalnya `D:\CAT-Ainul-Huda\`.
2. Salin file **`cat-server.exe`** ke dalam folder tersebut.
3. **Klik ganda (`double-click`) `cat-server.exe`**.
   - Aplikasi akan otomatis membuat file database `cat.db`, folder `media/`, dan folder `data/backup/`.
   - Jendela konsol akan menampilkan **alamat IP WiFi laptop** dan **QR Code** untuk peserta.
   - Jika muncul pop-up **Windows Defender Firewall**, centang **Private networks** lalu klik **Allow access** agar HP/laptop santri di WiFi yang sama bisa mengakses port `8080`.

### Langkah 2 — Buat Akun Admin Pertama (`/setup`)
Saat pertama kali dijalankan (database masih kosong), browser akan otomatis terbuka ke **`http://localhost:8080/setup`**:

![Wizard Setup Awal CAT](image-docs/setup.png)

1. Isi **Username Admin** (misal `admin`), **Nama Lengkap**, dan **Password** (minimal 8 karakter).
2. Klik **Buat Akun Admin & Masuk Panel**.
3. Setelah admin dibuat, halaman `/setup` **otomatis terkunci** demi keamanan.

> **Catatan keamanan:** Sistem tidak lagi menyediakan akun bawaan `admin/admin123`. Jika ingin mereset database ke kondisi kosong dari awal, tutup `cat-server.exe`, hapus file `cat.db` (beserta `cat.db-wal` dan `cat.db-shm` jika ada), lalu jalankan ulang `cat-server.exe` dan buka `http://localhost:8080/setup`.

### Langkah 3 — Masuk Panel Pengelola & Persiapan Ujian (`/panel`)
Login di **`http://localhost:8080/panel`** memakai akun Admin yang baru dibuat:

![Login Panel Admin dan Proktor](image-docs/login.png)

Setelah masuk ke dashboard, ikuti urutan persiapan berikut:

![Ruang Proktor dan Monitoring Live](image-docs/dashboard.png)

1. **Santri & Kartu PIN** → Tambah atau impor daftar santri dari Excel/CSV (`NIS, Nama, Kelas, Sesi`) → klik **Bagi Otomatis** bila dibagi 2/3 sesi → klik **Cetak Kartu Ujian** (kertas putih polos hemat tinta memuat NIS, Nama, **Kelas/Ruang**, Sesi/Jam fleksibel, dan PIN 8 karakter berlogo Ainul Huda):

   ![Contoh Cetak Kartu Peserta CAT Ainul Huda](image-docs/example-kartu-peserta.png)

2. **Ujian & Bank Soal** → Buat jadwal ujian (format **24 jam**), atur durasi, jadwal **Sesi Gelombang** (opsional) & **Pengawasan Anti-Curang**, lalu tambah soal Pilihan Ganda / Esai memakai **Editor Visual** (seperti Microsoft Word, tanpa perlu mengetik kode HTML; tersedia tombol tabel, rumus matematika, dan unggah gambar). Akun khusus **`guru`** atau **`proktor`** dapat dibuat di tab **Santri & Kartu PIN → Akun Staf**.
3. **Ruang Proktor** → Pilih ujian yang akan berlangsung lalu klik **Buka & Acak Token (3 Mnt)** saat ujian dimulai (token otomatis berlaku 3 menit dengan hitung mundur live dan wajib acak baru jika sudah kedaluwarsa). Pastikan tombol **🔔 Bunyi Pengawas: NYALA** aktif agar laptop pengawas berbunyi bila ada santri keluar dari tab/aplikasi.
4. **Sistem & Backup** → Catat alamat LAN (`http://<IP-LAPTOP>:8080/`) atau tampilkan **QR Code (`/qr`)** ke proyektor/papan agar santri bisa langsung membuka halaman ujian dari HP/laptop mereka.

### Langkah 4 — Peserta Masuk dari HP / Laptop (`/`)
Santri membuka alamat `http://<IP-LAPTOP>:8080/` di browser (Chrome/Safari/Edge), login lebih awal memakai **NIS** dan **PIN 8 Karakter** (sesuai kartu ujian) ke **Mode Standby**, lalu memasukkan **Token Ujian** saat pengawas membuka pintu token:

![Halaman Masuk Peserta Ujian Santri](image-docs/siswa.png)

---

### Opsi Tambahan untuk Server Produksi

#### A. Pasang sebagai Windows Service (Otomatis Jalan di Background + Auto-Firewall)
Jika laptop dipakai sebagai server tetap agar tidak tidak sengaja menutup jendela terminal, buka **Command Prompt / PowerShell sebagai Administrator** di folder `cat-server.exe`, lalu jalankan:
```cmd
cat-server.exe install -addr :8080 -db data\cat.db -media data\media -log-file data\logs\cat-server.log
cat-server.exe start
```
Keunggulan mode Service: otomatis berjalan di background, **auto-restart** bila crash, otomatis membuka aturan **Windows Firewall** port `8080`, dan menyimpan log berotasi di `data\logs\`.

Untuk menghentikan atau mencopot service:
```cmd
cat-server.exe stop
cat-server.exe uninstall
```

#### B. Mengizinkan Akses `/panel` dari Laptop Guru / Proktor Lain di WiFi
Secara default, `/panel` hanya bisa dibuka dari laptop server sendiri (`localhost` + IP laptop server). Jika guru/proktor ingin membuka `/panel` dari laptop lain di WiFi yang sama, tambahkan flag `-admin-cidrs` sesuai subnet jaringan Anda:
```cmd
cat-server.exe -addr :8080 -db cat.db -media media -admin-cidrs 127.0.0.1/32,192.168.1.0/24
```

#### C. Pindah Laptop / Backup & Restore Data
- **Cara paling aman:** buka tab **Sistem & Backup** di `/panel` → klik **Backup Sekarang** → klik **Unduh** untuk menyimpan file `.db` konsisten (`VACUUM INTO`). Di laptop baru, jalankan `cat-server.exe`, lalu unggah file backup lewat tombol **Restore** (plus salin folder `media/` jika soal memakai gambar).
- **Jangan** menyalin file `cat.db` secara manual saat `cat-server.exe` masih menyala (mode SQLite WAL). Tutup server terlebih dahulu bila ingin menyalin langsung.

---

## Fitur Utama

### 1. Aplikasi Ujian Murid (`/`) — Responsif Desktop & HP (Tailwind CSS v4)
- **Login santri + Mode Standby**: login aman memakai **NIS** (case-insensitive) + **PIN unik 8 karakter** (tanpa huruf/angka ambigu `0/O/1/I/l`) ke ruang tunggu **Mode Standby**, dilengkapi rate limit anti-brute-force dan proteksi perangkat (`device_id`). Saat ujian dimulai, santri memasukkan **Token Ujian** (berlaku 3 menit) di ruang standby; selesai ujian bisa langsung kembali ke ruang standby untuk ujian mapel berikutnya.
- **Timer adil (`/ready`)**: waktu ujian baru mulai berjalan setelah paket soal dan seluruh gambar selesai diunduh ke HP/laptop santri.
- **Nyaman di HP maupun Laptop**: pengatur ukuran teks (`A- / A / A+`), navigasi jempol sticky + bottom drawer daftar soal di HP, sidebar navigator + pintasan keyboard (`A–E`, `←/→`) di desktop, tombol **Ragu-ragu**, dan **zoom lightbox** saat gambar diketuk.
- **Tahan WiFi putus-nyambung**: setiap jawaban langsung tersimpan lokal dengan nomor urut (`seq`) dan otomatis dikirim ulang dengan retry+backoff saat WiFi stabil; bila sesi dilepas proktor, login ulang darurat cukup memakai PIN saja dan antrean jawaban lokal tetap aman.
- **Pengawasan Anti-Curang (dapat diatur per ujian)**:
  - Deteksi keluar tab/aplikasi & keluar layar penuh (*Fullscreen*) dengan toleransi (*grace period*, default 3 detik) + blokir klik kanan & salin teks soal (kotak jawaban esai tetap normal).
  - **Alarm suara 100% offline** (Web Audio API) di perangkat santri + dialog peringatan.
  - **Auto-lock sesi di server** bila melewati batas pelanggaran (default 3x; tetap terkunci walau halaman di-refresh) dan otomatis terbuka kembali begitu proktor menekan **Buka Kunci**.
- **Konten soal kaya (100% offline)**: mendukung **Pilihan Ganda** & **Esai**, tabel responsif, subskrip/superskrip, gambar di soal maupun pilihan, dan rumus matematika TeX (`\(...\)`, `\[...\]`) dengan **KaTeX offline** (disanitasi ketat di server).

### 2. Panel Pengelola (`/panel`) — Pemisahan Hak Akses Ketat (RBAC)
Panel ini diproteksi pembatasan IP (`-admin-cidrs`), cookie `HttpOnly` + `SameSite=Strict`, proteksi CSRF, deteksi otomatis `/setup` saat database kosong, dan memisahkan 3 peran secara ketat:

| Peran | Hak Akses |
| --- | --- |
| **`admin`** | Akses penuh: semua fitur, manajemen akun staf (Guru & Proktor), hapus santri satuan maupun **Hapus Semua Santri (proteksi 3 lapis)**, hapus ujian, serta **Backup, Unduh & Restore Live Database** (`VACUUM INTO`). |
| **`guru`** | **Ujian & Bank Soal** (editor visual ramah awam tanpa HTML, pembuat tabel & rumus KaTeX, unggah gambar, jadwal sesi fleksibel 24 jam, pengaturan anti-curang) serta **Koreksi Manual Esai & Unduh Rekap Nilai Excel (`.csv` lengkap dengan Kelas & Sesi)**. Tidak melihat token pintu ujian atau ruang proktor. |
| **`proktor`** | **Ruang Proktor Live** (rilis/tutup/acak Token berlaku 3 menit + hitung mundur live, filter Sesi 1/2, **lonceng pengawas**, antrean notifikasi anti-curang per santri, **Log Pelanggaran**, 1-klik **Buka Kunci** & **Release Sesi**), **Santri & Kartu PIN** (impor CSV/Excel, bagi sesi otomatis, Reset PIN, **Cetak Kartu Ujian putih polos hemat tinta**), serta **Mode Gladi**. Tidak bisa melihat kunci jawaban atau mengubah nilai. |

### 3. Mode Gladi (`/gladi` & `/gladi/dashboard`)
- Simulasi uji coba WiFi & server di lokasi sekolah sehari sebelum ujian memakai HP nyata + QR Code (`/qr`) dan indikator lampu lalu lintas (Hijau / Kuning / Merah).

### 4. Keamanan & Ketahanan Data
- **SQLite WAL + `synchronous=FULL`** (default) dengan *adaptive group commit* single-writer agar data tahan mati listrik/crash mendadak namun tetap cepat.
- **Backup & Restore konsisten (`VACUUM INTO`)**: backup terjadwal harian, backup otomatis sebelum migrasi, serta **Backup, Unduh `.db`, dan Restore Live atomik** langsung dari `/panel` (dengan backup pengaman otomatis sebelum restore).

---

## Panduan Developer (Mode Uji Coba & Build dari Source)

### A. Mode Uji Coba / Development (Data Dummy Cepat)

Gunakan `cat-seed.exe` hanya untuk pengujian lokal (**jangan** pakai flag `-dev` di produksi):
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

### B. Build dari Source Code (Windows `amd64`, Tanpa CGO)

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
  httpapi/     # Handler API murid, panel, proktor, gladi, anti-curang, backup/restore, CSRF & CIDR
  metrics/     # Histogram latensi sisi server (/debug/stats)
  store/       # SQLite WAL, adaptive group commit writer, heartbeat memori, pelanggaran, backup/restore
  web/         # Embedded SPA (internal/web/dist) + negosiasi .gz & cache immutable
migrations/    # Skema SQLite append-only yang tertanam di binary
web/           # Source code frontend React + Vite + TypeScript (/ murid & /panel pengelola)
image-docs/    # Gambar tangkapan layar pratinjau aplikasi untuk dokumentasi
loadtest/      # Skrip k6 untuk uji beban
docs/          # Kontrak API OpenAPI 3.1 & audit status
```

---

## Kapasitas & Dokumentasi Teknis Lanjutan

- **Kapasitas teruji**: sisi server (`Go + SQLite`, `sync=FULL`) terbukti stabil hingga sekitar **300 siswa serentak** pada satu laptop Windows (8 GB RAM, SSD, 2C/4T) pada uji loopback. Kapasitas WiFi/router sekolah dan skala lebih besar **wajib diverifikasi di lokasi** menggunakan **Mode Gladi (`/gladi`)** sehari sebelum ujian.
- [RELEASE_NOTES.md](RELEASE_NOTES.md) — Catatan rilis **`v0.5.0-beta`**, daftar fitur beta, batasan yang perlu diketahui, dan checklist uji coba lapangan.
- [PROTOTYPE.md](PROTOTYPE.md) — Catatan teknis arsitektur prototipe, panduan afinitas core uji beban satu laptop, detail `crashcheck`, serta cara memasang CI `-race` di GitHub.
- [RESULTS.md](RESULTS.md) — Riwayat hasil uji beban (k6, `loadgen`, `crashcheck`) dari Iterasi 1 hingga Iterasi 3b.
- [docs/openapi.yaml](docs/openapi.yaml) — Spesifikasi kontrak API OpenAPI 3.1.0.
- [docs/STATUS.md](docs/STATUS.md) — Status audit fitur, perbaikan bug, dan keterbatasan uji yang jujur.
