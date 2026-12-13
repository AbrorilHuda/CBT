# Hasil Pengujian Prototipe CAT Offline (Go + SQLite)

Isi dokumen ini dengan hasil pengujian aktual pada laptop Windows sasaran (RAM 8 GB, SSD) melalui jaringan LAN/WiFi tertutup.

## Lingkungan Pengujian

| Parameter | Nilai |
| --- | --- |
| Spesifikasi Laptop Server | *(mis. Windows 11, Intel Core i5, RAM 8 GB, SSD NVMe)* |
| Spesifikasi Mesin Penguji (k6) | *(isi spesifikasi mesin penguji di LAN)* |
| Koneksi Jaringan | *(mis. WiFi 5 GHz / LAN 100 Mbps / 1 Gbps)* |
| Versi Go | *(output `go version`)* |
| Versi k6 | *(output `k6 version`)* |
| Konfigurasi Batch Writer | `batch_size=200`, `batch_interval=50ms` |
| Tanggal Pengujian | *(YYYY-MM-DD)* |

## Target Ambang Batas (PRD)

- `POST /api/login` p95 < **500 ms**
- `POST /api/exams/{id}/start` p95 < **2000 ms**
- `PUT /api/sessions/{id}/answers` p95 < **200 ms**
- `POST /api/sessions/{id}/submit` p95 < **1000 ms**
- Error rate (`http_req_failed`) < **0.1%**
- Jawaban terkonfirmasi yang hilang (`crashcheck`) = **0**

---

## 1. Skenario `alur_normal.js` (Normal)

| Skala (VUS) | Mode Sync | login p95 (ms) | start p95 (ms) | save_answer p95 (ms) | heartbeat p95 (ms) | submit p95 (ms) | Error Rate (%) | Peak RAM (MB) | Peak CPU (%) | Max Queue | Avg Batch | Status |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 30 | `normal` | | | | | | | | | | | |
| 100 | `normal` | | | | | | | | | | | |
| 300 | `normal` | | | | | | | | | | | |
| 1000 | `normal` | | | | | | | | | | | |
| 30 | `full` | | | | | | | | | | | |
| 100 | `full` | | | | | | | | | | | |
| 300 | `full` | | | | | | | | | | | |
| 1000 | `full` | | | | | | | | | | | |

---

## 2. Skenario `alur_normal.js` Mode Stres (`STRESS=1`, Laju Simpan 3-5x Lipat)

| Skala (VUS) | Mode Sync | login p95 (ms) | start p95 (ms) | save_answer p95 (ms) | heartbeat p95 (ms) | submit p95 (ms) | Error Rate (%) | Peak RAM (MB) | Peak CPU (%) | Max Queue | Avg Batch | Status |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 30 | `normal` | | | | | | | | | | | |
| 100 | `normal` | | | | | | | | | | | |
| 300 | `normal` | | | | | | | | | | | |
| 1000 | `normal` | | | | | | | | | | | |
| 30 | `full` | | | | | | | | | | | |
| 100 | `full` | | | | | | | | | | | |
| 300 | `full` | | | | | | | | | | | |
| 1000 | `full` | | | | | | | | | | | |

---

## 3. Skenario `lonjakan_mulai.js` (Login + Start dalam Jendela 5 Detik)

| Skala (VUS) | Mode Sync | login p95 (ms) | start p95 (ms) | Error Rate (%) | Peak RAM (MB) | Peak CPU (%) | Max Queue | Avg Batch | Status |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 30 | `normal` | | | | | | | | |
| 100 | `normal` | | | | | | | | |
| 300 | `normal` | | | | | | | | |
| 1000 | `normal` | | | | | | | | |
| 30 | `full` | | | | | | | | |
| 100 | `full` | | | | | | | | |
| 300 | `full` | | | | | | | | |
| 1000 | `full` | | | | | | | | |

---

## 4. Skenario `lonjakan_submit.js` (Submit Serentak dalam Jendela 5 Detik)

| Skala (VUS) | Mode Sync | submit p95 (ms) | Error Rate (%) | Peak RAM (MB) | Peak CPU (%) | Max Queue | Avg Batch | Status |
| ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 30 | `normal` | | | | | | | |
| 100 | `normal` | | | | | | | |
| 300 | `normal` | | | | | | | |
| 1000 | `normal` | | | | | | | |
| 30 | `full` | | | | | | | |
| 100 | `full` | | | | | | | |
| 300 | `full` | | | | | | | |
| 1000 | `full` | | | | | | | |

---

## 5. Uji Ketahanan Crash (`cmd/crashcheck`, Kill Paksa di Tengah Beban)

| Mode Sync | Jumlah Klien Virtual | Total Ack Tercatat | Pasangan Unik (Sesi, Soal) | Jawaban Hilang (Target: 0) | Jawaban Tidak Cocok | Status |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| `normal` | 200 | | | | | |
| `full` | 200 | | | | | |

---

## Catatan & Keputusan Arsitektur

- **Mode `synchronous` yang dipilih**: *(normal / full, beserta alasannya)*
- **Batas skala aman pada laptop sasaran**: *(mis. lolos penuh hingga 1000 VUS, atau catatan bottleneck jaringan/WiFi)*
- **Temuan / penyesuaian lanjutan**: *(isi jika ada tuning `batch-size`, `batch-interval`, atau konfigurasi WiFi router)*
