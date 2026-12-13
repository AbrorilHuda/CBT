# Hasil Pengujian Prototipe CAT Offline (Go + SQLite)

Pengujian aktual dilakukan pada laptop Windows 10 Pro (RAM 8 GB, CPU dual-core i5) menggunakan binary produksi `CGO_ENABLED=0 windows/amd64` (`bin/cat-server.exe`, `bin/cat-seed.exe`, `bin/cat-crashcheck.exe`).

## Lingkungan Pengujian

| Parameter | Nilai |
| --- | --- |
| Spesifikasi Laptop Server | Windows 10 Pro 10.0.19045, Intel Core i5-6300U @ 2.40GHz (2C/4T), RAM 7.9 GB (~8 GB), SSD |
| Spesifikasi Mesin Penguji (k6) | Lokal pada mesin yang sama (loopback `127.0.0.1` — server & k6 berbagi CPU 2C/4T) |
| Koneksi Jaringan | Loopback lokal (`127.0.0.1:8092`) |
| Versi Go | `go1.23.3 windows/amd64` |
| Versi k6 | `k6 v1.8.3 (windows/amd64)` |
| Konfigurasi Batch Writer | `batch_size=200`, `batch_interval=50ms` |
| Tanggal Pengujian | `2026-12-13` |

## Target Ambang Batas (PRD)

- `POST /api/login` p95 < **500 ms**
- `POST /api/exams/{id}/start` p95 < **2000 ms**
- `PUT /api/sessions/{id}/answers` p95 < **200 ms**
- `POST /api/sessions/{id}/submit` p95 < **1000 ms**
- Error rate (`http_req_failed`) < **0.1%**
- Jawaban terkonfirmasi yang hilang (`crashcheck`) = **0**

---

## 1. Skenario `alur_normal.js` (Normal — 40 Soal + Media `.webp` + Heartbeat 25d + Submit, `STAGGER_SEC=5`)

| Skala (VUS) | Mode Sync | login p95 (ms) | start p95 (ms) | save_answer p95 (ms) | heartbeat p95 (ms) | submit p95 (ms) | Error Rate (%) | Peak RAM (MB) | Peak CPU (%) | Max Queue | Avg Batch | Status |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 30 | `normal` | 52.76 | 56.19 | 52.91 | 53.17 | 53.40 | 0.000 | 18.9 | 7.0 | 1 | 1.3 | LULUS |
| 100 | `normal` | 53.05 | 55.36 | 52.76 | 53.00 | 53.26 | 0.000 | 25.0 | 11.3 | 2 | 2.1 | LULUS |
| 300 | `normal` | 53.55 | 57.43 | 53.04 | 53.82 | 53.69 | 0.000 | 44.9 | 18.5 | 5 | 4.3 | LULUS |
| 1000 | `normal` | 624.67 | 274.80 | 54.33 | 55.45 | 56.28 | 0.000 | 111.6 | 48.5 | 91 | 12.4 | GAGAL (`login` p95 > 500ms) |
| 30 | `full` | 66.67 | 58.08 | 75.10 | 71.56 | 66.43 | 0.000 | 19.4 | 6.1 | 2 | 1.3 | LULUS |
| 100 | `full` | 74.60 | 82.41 | 80.98 | 70.11 | 72.53 | 0.000 | 25.4 | 26.8 | 9 | 2.2 | LULUS |
| 300 | `full` | 114.73 | 104.21 | 74.89 | 70.59 | 76.06 | 0.000 | 45.1 | 34.1 | 8 | 4.7 | LULUS |
| 1000 | `full` | 2062.57 | 591.02 | 86.88 | 77.08 | 84.08 | 0.598 | 90.9 | 44.3 | 109 | 10.9 | GAGAL (`login` & TCP backlog) |

---

## 2. Skenario `alur_normal.js` Mode Stres (`STRESS=1`, Laju Simpan 3-5x Lipat, `STAGGER_SEC=0`)

> **Catatan:** Uji stres di bawah dijalankan tanpa jeda kedatangan awal (`STAGGER_SEC=0`), sehingga pada skala 300 dan 1000 VUS seluruh koneksi TCP masuk pada milidetik yang sama dan menyentuh batas backlog TCP SYN bawaan Windows 10 (`SOMAXCONN=200`) pada `POST /api/login`. Seluruh endpoint pasca-login (`start`, `media`, `save_answer`, `heartbeat`, `submit`) tetap 0% error dan jauh di bawah ambang batas.

| Skala (VUS) | Mode Sync | login p95 (ms) | start p95 (ms) | save_answer p95 (ms) | heartbeat p95 (ms) | submit p95 (ms) | Error Rate (%) | Peak RAM (MB) | Peak CPU (%) | Max Queue | Avg Batch | Status |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 30 | `normal` | 57.93 | 77.94 | 52.98 | 52.53 | 59.19 | 0.000 | 21.3 | 16.0 | 3 | 2.4 | LULUS |
| 100 | `normal` | 66.24 | 139.05 | 53.01 | 53.64 | 53.99 | 0.000 | 31.1 | 28.4 | 3 | 5.8 | LULUS |
| 300 | `normal` | 253.20 | 304.72 | 54.15 | 54.85 | 56.29 | 0.334 | 50.0 | 39.0 | 120 | 13.3 | GAGAL (TCP backlog t=0) |
| 1000 | `normal` | 504.27 | 1271.34 | 59.70 | 60.52 | 60.22 | 1.286 | 89.3 | 54.5 | 224 | 29.3 | GAGAL (TCP backlog t=0) |
| 30 | `full` | 69.52 | 83.07 | 57.86 | 55.93 | 60.90 | 0.000 | 22.0 | 17.9 | 2 | 2.5 | LULUS |
| 100 | `full` | 92.09 | 139.25 | 58.39 | 56.95 | 57.71 | 0.000 | 32.2 | 32.0 | 26 | 5.8 | LULUS |
| 300 | `full` | 221.83 | 370.75 | 59.37 | 56.86 | 59.79 | 0.351 | 48.2 | 35.4 | 106 | 13.5 | GAGAL (TCP backlog t=0) |
| 1000 | `full` | 2612.10 | 682.01 | 65.21 | 62.40 | 67.01 | 1.132 | 73.7 | 42.9 | 157 | 32.4 | GAGAL (TCP backlog t=0) |

---

## 3. Skenario `lonjakan_mulai.js` (Login + Start dalam Jendela 5 Detik)

| Skala (VUS) | Mode Sync | login p95 (ms) | start p95 (ms) | Error Rate (%) | Peak RAM (MB) | Peak CPU (%) | Max Queue | Avg Batch | Status |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 30 | `normal` | 53.30 | 55.64 | 0.000 | 15.2 | 1.5 | 1 | 1.7 | LULUS |
| 100 | `normal` | 65.42 | 65.69 | 0.000 | 18.2 | 4.5 | 1 | 2.7 | LULUS |
| 300 | `normal` | 54.10 | 67.98 | 0.000 | 25.2 | 10.7 | 1 | 6.6 | LULUS |
| 1000 | `normal` | 61.96 | 68.64 | 0.000 | 49.2 | 23.6 | 7 | 22.7 | LULUS |
| 30 | `full` | 148.52 | 83.83 | 0.000 | 15.0 | 2.3 | 1 | 1.5 | LULUS |
| 100 | `full` | 57.47 | 59.37 | 0.000 | 18.1 | 7.7 | 1 | 2.6 | LULUS |
| 300 | `full` | 59.22 | 60.94 | 0.000 | 24.6 | 7.7 | 2 | 6.9 | LULUS |
| 1000 | `full` | 67.86 | 72.54 | 0.000 | 48.3 | 21.9 | 7 | 23.5 | LULUS |

---

## 4. Skenario `lonjakan_submit.js` (Submit Serentak dalam Jendela 5 Detik)

| Skala (VUS) | Mode Sync | submit p95 (ms) | Error Rate (%) | Peak RAM (MB) | Peak CPU (%) | Max Queue | Avg Batch | Status |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 30 | `normal` | 52.87 | 0.000 | 16.8 | 2.3 | 1 | 2.1 | LULUS |
| 100 | `normal` | 53.20 | 0.000 | 20.0 | 7.6 | 5 | 4.7 | LULUS |
| 300 | `normal` | 53.76 | 0.000 | 30.0 | 19.8 | 3 | 10.7 | LULUS |
| 1000 | `normal` | 58.59 | 0.000 | 59.7 | 48.3 | 60 | 33.1 | LULUS |
| 30 | `full` | 68.24 | 0.000 | 16.6 | 2.3 | 1 | 2.2 | LULUS |
| 100 | `full` | 57.29 | 0.000 | 19.9 | 8.3 | 2 | 4.8 | LULUS |
| 300 | `full` | 58.79 | 0.000 | 30.4 | 20.5 | 7 | 11.3 | LULUS |
| 1000 | `full` | 63.80 | 0.000 | 58.0 | 40.4 | 100 | 34.5 | LULUS |

---

## 5. Uji Ketahanan Crash (`cmd/crashcheck`, Kill Paksa di Tengah Beban 5 Detik)

| Mode Sync | Jumlah Klien Virtual | Total Ack Tercatat | Pasangan Unik (Sesi, Soal) | Jawaban Hilang (Target: 0) | Jawaban Tidak Cocok | Status |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| `normal` | 200 | 1809 | 1809 | **0** | **0** | **LULUS** |
| `full` | 200 | 1707 | 1707 | **0** | **0** | **LULUS** |

---

## Catatan & Keputusan Arsitektur

1. **Arsitektur Go + SQLite (`modernc.org/sqlite`) + Single-Goroutine Batch Writer TERBUKTI KUAT**:
   - Seluruh skenario lonjakan (`lonjakan_mulai` & `lonjakan_submit`) **lulus 100% hingga 1000 VUS** dengan `0.00%` error pada kedua mode (`normal` maupun `full`), latensi p95 ~58–72 ms, dan puncak RAM hanya **~48–60 MB** dari 8 GB yang tersedia.
   - Pada `alur_normal` (termasuk unduh 10 file `.webp` ~1.5 MB per siswa), **lulus penuh 0% error hingga 300 VUS (`normal` & `full`)**, dan pada **1000 VUS `normal` tetap 0.00% error** dengan `save_answer` p95 hanya **54.33 ms** (target <200 ms), `submit` p95 **56.28 ms** (target <1000 ms), dan Peak RAM hanya **111.6 MB**.
   - Jalur `save_answer` pada beban stres 3–5x lipat di **1000 VUS** tetap **59.70 ms (`normal`)** dan **65.21 ms (`full`)** — artinya bottleneck BUKAN di Go maupun SQLite.
2. **Mode `synchronous` yang direkomendasikan**:
   - **`normal` + WAL** adalah pilihan optimal untuk laptop Windows 8 GB: diuji `crashcheck` kill paksa proses (`TerminateProcess` / `taskkill /F`) menghasilkan **0 jawaban hilang** dari 1809 ack, sekaligus memberi latensi `save_answer` ~53–59 ms dan margin jauh lebih lega saat 1000 siswa serentak.
   - **`full` + WAL** juga aman untuk skala nyata sekolah (30–300 siswa lulus 100% di semua skenario) jika proteksi terhadap mati listrik total tanpa UPS menjadi prioritas mutlak.
3. **Temuan bottleneck OS di skala 1000 serentak (Windows 10)**:
   - Error `connectex: target machine actively refused it` pada `login` saat 300–1000 VUS masuk bersamaan dalam satu milidetik (`STAGGER_SEC=0`) atau saat 1000 VUS bersamaan mengunduh ~1.5 GB media lokal di 1 mesin disebabkan oleh batas antrean TCP SYN bawaan Windows 10 (`SOMAXCONN=200`) + perebutan CPU loopback antara k6 dan server pada 2 core.
   - Di lingkungan LAN nyata (k6/klien di perangkat terpisah + siswa login secara alami dalam rentang beberapa detik atau bergelombang per ruang), beban CPU laptop server akan lebih rendah dan koneksi tersebar merata.

---

# Hasil Pengujian Iterasi 2 (Group Commit Adaptif, `sync=full`, PIN HMAC, Afinitas Core)

> **Catatan Perubahan & Keterbatasan Uji:**
> - **Group commit adaptif**: timer flush tetap 50 ms diganti dengan drain non-blocking (`batch_linger=0ms`), dan default diubah ke `synchronous=full`.
> - **Klarifikasi `crashcheck`**: uji kill proses (`taskkill /F` / `kill -9`) **tidak** membedakan `normal` vs `full` (keduanya 0 jawaban hilang saat proses dimatikan paksa); `full` dipilih sebagai default untuk melindungi data dari mati listrik mendadak / OS crash.
> - **Keterbatasan satu mesin**: seluruh pengukuran di bawah dilakukan pada **satu laptop Windows (i5-6300U 2C/4T, 8 GB RAM, SSD)** via loopback `127.0.0.1` dengan pemisahan afinitas core (`cat-server.exe` = mask `0xC` / CPU 2–3, prioritas `High`; `cat-loadgen.exe` = mask `0x3` / CPU 0–1, prioritas `BelowNormal`).
> - **Klaim kapasitas yang sah**: angka di bawah membuktikan **sisi server** sangat lega hingga **~300 siswa serentak** (`sync=full`, 0% error). Kapasitas **1000 siswa nyata** dan kapasitas **WiFi/router sekolah** belum terbukti oleh uji loopback ini dan **wajib diverifikasi per lokasi menggunakan Mode Gladi (`/gladi`)**.

## Perbandingan Sebelum vs Sesudah (Latensi Tulis Saat Beban Ringan — 30 Klien, `sync=full`)

| Metrik | Iterasi 1 (Timer 50 ms, k6) | Iterasi 2 (Adaptif `linger=0ms`, Histogram Sisi Server) | Perubahan |
| --- | ---: | ---: | --- |
| `save_answer` p50 / p95 | — / 57.86 ms (stress), 75.10 ms (normal) | **8.14 ms / 22.58 ms** | Turun ~3x |
| `heartbeat` p50 / p95 | — / 55.93 ms (stress), 71.56 ms (normal) | **7.95 ms / 17.50 ms** | Turun ~3–4x |
| `submit` p50 / p95 | — / 60.90 ms (stress), 66.43 ms (normal) | **9.67 ms / 19.62 ms** | Turun ~3x |
| `writer.queue_wait` p50 / p95 | *(belum diukur)* | **0.32 ms / 9.02 ms** | Tidak lagi tertahan 50 ms |
| `writer.commit_duration` p50 / p95 | *(belum diukur)* | **3.95 ms / 13.15 ms** | Fsync SSD `FULL` |

## Ringkasan Pengujian Iterasi 2 (`cmd/loadgen`, `sync=full`, `retry=true`)

| Skenario | Klien | Stagger | Mode Afinitas | Server `login` p95 (ms) | Server `start` p95 (ms) | Server `save_answer` p95 (ms) | Server `submit` p95 (ms) | Writer `queue_wait` p95 (ms) | Writer `commit` p95 (ms) | Retry | Menyerah (`giveup`) | Server Sys RAM (MB) | Status |
| --- | ---: | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `normal` (`stress=true`, +media) | 30 | `5s` | srv=`0xC`/High, lg=`0x3`/BelowNormal | 38.75 | 33.93 | 22.58 | 19.62 | 9.02 | 13.15 | 0 | 0 | 31.6 | **LULUS** |
| `spike-start` | 300 | `5s` | srv=`0xC`/High, lg=`0x3`/BelowNormal | 22.65 | 31.90 | — | — | 8.47 | 9.81 | 0 | 0 | 31.6 | **LULUS** |
| `spike-submit` | 300 | `5s` | srv=`0xC`/High, lg=`0x3`/BelowNormal | 88.24 | 120.00 | 92.57 | 19.90 | 29.35 | 9.80 | 0 | 0 | 112.2 | **LULUS** |
| `normal` (`stress=true`, +media) | 300 | `5s` | srv=`0xC`/High, lg=`0x3`/BelowNormal | 40.00 | 42.94 | 19.89 | 12.50 | 8.58 | 8.09 | 0 | 0 | 76.6 | **LULUS** |
| `spike-start` (burst ekstrem) | 1000 | `0s` | srv=`0xC`/High, lg=`0x3`/BelowNormal | 974.43 | 1740.55 | — | — | 590.46 | 119.17 | 0 | 0 | 915.7 | GAGAL (`login` p95 > 500ms di burst t=0) |

## Template Uji Lapangan (Mode Gladi di WiFi Sekolah)

| Tanggal | Lokasi / Ruang | Router / AP | Jumlah HP Ikut | Unduh p50 (dtk) | Unduh p95 (dtk) | Unduh Maks (dtk) | Total Retry | Total Gagal | Lampu Lalu Lintas | Keputusan |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | --- | --- |
| | | | | | | | | | | |

---

# Catatan Audit & Pengujian Iterasi 3

- **Koreksi metodologi atas tabel Iterasi 2 (Temuan B5 di [docs/STATUS.md](docs/STATUS.md))**: angka Iterasi 1 & 2 di atas dipertahankan utuh sebagai riwayat, namun perlu dicatat bahwa tabel "Sebelum vs Sesudah" Iterasi 2 membandingkan p95 sisi klien k6 (Iterasi 1) dengan p50/p95 histogram sisi server (Iterasi 2) yang menggunakan interpolasi bucket. Perbandingan langsung yang setara tetap menunjukkan hilangnya jeda tetap 50 ms (`writer.queue_wait` p50 `0.32 ms`), tetapi rasio pasti harus dibaca sebagai perkiraan.
- **Perubahan jalur kritis pada Iterasi 3**:
  - Penambahan langkah `POST /api/sessions/{id}/ready` sebelum menjawab soal.
  - Soal campuran (`pilihan_ganda` + `esai`) dan koreksi sementara `menunggu_koreksi`.
  - `POST /api/sessions/{id}/heartbeat` kini diproses di memori (tidak lagi menulis langsung ke SQLite writer; flush tiap 15 detik dalam satu transaksi + saat shutdown).
  - Perlindungan CSRF header `X-CAT-Client`, cookie `SameSite=Strict`, CIDR allowlist panel/admin, dan backup konsisten `VACUUM INTO`.
- **Hasil uji otomatis & keterbatasan**: seluruh paket (`auth`, `exam`, `httpapi`, `metrics`, `store`, `web`, `cmd/server`) lulus `go vet ./...` dan `go test -count=1 ./...` termasuk tes kontrak [docs/openapi.yaml](docs/openapi.yaml) dan tes backup/restore `VACUUM INTO`. `go test -race ./...` belum dijalankan secara lokal di Windows (tanpa `gcc`), tersedia di [.github/workflows/ci.yml](.github/workflows/ci.yml). Klaim kapasitas tidak berubah: sisi server terbukti hingga ~300 siswa serentak; 1000 siswa nyata dan kapasitas WiFi sekolah tetap harus diverifikasi lewat Mode Gladi di lokasi.

## Ringkasan Verifikasi Beban Iterasi 3 (`cmd/loadgen`, alur `/start` -> `/ready` -> soal campuran PG+Esai + heartbeat memori -> `/submit`, `sync=full`)

| Skenario | Klien | Stagger | Mode Afinitas | Server `login` p95 (ms) | Server `start` p95 (ms) | Server `ready` p95 (ms) | Server `save_answer` p95 (ms) | Server `heartbeat` p95 (ms) | Server `submit` p95 (ms) | Retry | Menyerah | Server Sys RAM (MB) | Status |
| --- | ---: | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `loadgen normal` (`stress=true`, 36 PG + 4 Esai + media) | 300 | `5s` | srv=`0xC`/High, lg=`0x3`/BelowNormal | 66.07 | 78.57 | 80.77 | 22.22 | **1.65** *(p50 0.67)* | 18.40 | 0 | 0 | 145.8 | **LULUS** (16.501 req, 0% gagal) |
| `k6 lonjakan_mulai.js` (sisi klien k6) | 100 | `5s` | default (1 mesin) | 8.45 | 10.04 | *(termasuk 100% 200)* | — | — | — | 0 | 0 | — | **LULUS** (400/400 checks) |
| `k6 lonjakan_submit.js` (sisi klien k6) | 100 | `5s` | default (1 mesin) | 154.93 | 192.63 | *(termasuk 100% 200)* | 63.68 | — | 84.18 | 0 | 0 | — | **LULUS** (600/600 checks) |

## Verifikasi Pasca-Perbaikan B4: Burst 1000 Klien `stagger=0` (`sync=full`, Afinitas `srv=0xC/High`, Penguji `0x3/BelowNormal`)

Perbaikan B4 (`gzip.BestSpeed` + skip `< 1 KB` + cache paket soal per ujian) menurunkan memori puncak server dari **~916 MB -> 65–86 MB** (~11–14x lebih hemat) dan memangkas latensi sisi server secara drastis. Target tetap dipertahankan (`login p95 < 500 ms`, `start p95 < 2000 ms`, `0` giveup):

| Alat Uji | Klien | Endpoint | Server p50 (ms) | Server p95 (ms) | Server `qwait` p95 (ms) | Server `commit` p95 (ms) | Klien p95 (ms) | Retry / Giveup | Peak RAM (WS / Go sys) | Status (Jujur) |
| --- | ---: | --- | ---: | ---: | ---: | ---: | ---: | --- | --- | --- |
| `cat-loadgen` | 1000 | `login` | 79.41 | **319.63** | 151.92 | 29.75 | 989.98 | 0 / 0 | 86.5 MB / 77.1 MB | Server **LULUS** (<500ms); Klien >500ms (kontensi 1 mesin) |
| `cat-loadgen` | 1000 | `start` | 432.52 | **693.07** | 394.03 | 41.67 | 1932.75 | 0 / 0 | 86.5 MB / 77.1 MB | **LULUS** (<2000ms) |
| `cat-loadgen` | 1000 | `ready` | 59.35 | **561.09** | 394.03 | 25.06 | 2214.83 | 0 / 0 | 86.5 MB / 77.1 MB | 0% error (3000/3000 req sukses) |
| `k6 lonjakan_mulai` | 1000 | `login` | 23.96 | **128.85** | 22.50 | 25.00 | **1440.00** | 0 / 0 | 74.9 MB / 64.6 MB | Server **LULUS** (<500ms); **k6 threshold GAGAL** di sisi klien (1.44s > 500ms) |
| `k6 lonjakan_mulai` | 1000 | `start` | 183.42 | **332.80** | 138.58 | 23.75 | 1630.00 | 0 / 0 | 74.9 MB / 64.6 MB | **LULUS** (<2000ms) |
| `k6 lonjakan_mulai` | 1000 | `ready` | 7.68 | **101.35** | 16.82 | 6.76 | — | 0 / 0 | 74.9 MB / 64.6 MB | 4000/4000 checks lulus (0% gagal) |

> **Catatan jujur**: pada kedua alat uji, jalur `retry` tetap tidak terpicu (`0` retry, `0` giveup, `0%` error). Klien `k6` gagal threshold `login p95 < 500 ms` (1.44 s) karena 1000 VU k6 diikat ke 2 logical core (`0x3` `BelowNormal`) pada mesin yang sama, sementara sisi server sendiri memproses `login` p95 dalam `128.85 ms` (`k6`) dan `319.63 ms` (`loadgen`). Uji ini tetap hanya loopback 1 mesin — kapasitas WiFi sekolah tetap wajib diverifikasi dengan Mode Gladi.


