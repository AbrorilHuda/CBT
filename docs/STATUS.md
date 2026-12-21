# STATUS — Audit Backend CAT Offline (Iterasi 2, 3, dan 3b)

Pembaruan terakhir: 2026-12-13 (selesai Iterasi 3b). Semua klaim di bawah mengacu pada berkas dan eksekusi nyata di laptop lokal Windows (i5-6300U 2C/4T, 8 GB RAM, SSD, loopback).

## Bukti eksekusi terkini

| Pemeriksaan | Hasil |
| --- | --- |
| `go vet ./...` | lulus (exit 0) |
| `go test -count=1 ./...` | lulus (exit 0) di 7 paket uji (`cmd/server`, `internal/auth`, `internal/exam`, `internal/httpapi`, `internal/metrics`, `internal/store`, `internal/web`) |
| `go test -race ./...` | **BELUM dijalankan di mesin lokal.** Tidak ada `gcc`/MinGW di Windows ini, sedangkan `-race` memerlukan CGO. |
| Workflow `.github/workflows/ci.yml` (Linux, `-race`) | **Siap dijalankan** (trigger `push`, `pull_request`, `workflow_dispatch` aktif; panduan pasang ke GitHub ada di `README.md`), namun **belum pernah tereksekusi di GitHub** karena repo lokal belum dihubungkan ke remote GitHub. |
| Burst 1000 klien `stagger=0` pasca-B4 (`sync=full`, afinitas `srv=0xC/High`, tester `0x3/BelowNormal`) | `cat-loadgen`: 0 retry, 0 gagal, puncak RAM **86.5 MB** (turun dari ~916 MB), server `login` p95 319.63 ms, `start` p95 693.07 ms, `ready` p95 561.09 ms. `k6 lonjakan_mulai`: 0 retry, 0 gagal, puncak RAM **74.9 MB**, server `login` p95 128.85 ms, `start` p95 332.80 ms, `ready` p95 101.35 ms — **tetapi threshold sisi klien k6 `login p95 < 500 ms` GAGAL (1.44 s)** akibat perebutan CPU satu laptop 2C/4T (lihat `RESULTS.md`). |
| Uji fisik HP lewat WiFi sekolah/rumah | **BELUM DIBUKTIKAN** dari perangkat fisik; seluruh uji otomatis berjalan di loopback/`httptest`. |

## Status Bug Audit Iterasi 2 (B1–B11)

| ID | Tingkat | Ringkasan Temuan Awal | Status Terkini (Iterasi 3b) | Bukti |
| --- | --- | --- | --- | --- |
| B1 | **Tinggi** | `migrations/001_init.sql` sempat diedit di tempat (menambah `'proktor'` ke `CHECK`). | **SELESAI** | `migrations/001_init.sql` dikembalikan ke bentuk asli iterasi 1; `migrations/006_drop_evolving_checks.sql` membangun ulang tabel tanpa `CHECK` yang mudah usang + validasi di Go (`internal/store/models.go`); dibuktikan dengan fixture DB iterasi 1 `internal/store/testdata/iter1_snapshot.db` di `TestMigrateFromIter1SnapshotFixture`. |
| B2 | Sedang | Toggle gladi hanya di memori; `PUT /api/gladi/answer` menulis 1 baris `app_settings`. | **DICATAT (BELUM DIUBAH)** | Tetap dicatat sebagai batasan mode gladi saat ini (tidak termasuk daftar ubah Iterasi 3b). |
| B3 | Sedang | `cat-seed -hmac-secret` tidak menyimpan override ke DB sehingga PIN bisa patah setelah restart. | **SELESAI** | Flag `-hmac-secret` dihapus dari `cmd/seed/main.go`; secret selalu dibuat sekali dan disimpan di DB (`app_settings`) lalu ikut backup `VACUUM INTO`. Dibuktikan di `TestPINSecretValidAfterRestartAndBackupRestore`. |
| B4 | Sedang | Gzip middleware mengalokasi ~800 KB/permintaan serentak (puncak ~916 MB pada 1000 klien) dan paket soal di-encode berulang. | **SELESAI** | `internal/httpapi/gzip.go` memakai `sync.Pool` + `gzip.BestSpeed`, lewati respons `< 1 KB` dan tipe terkompresi; `internal/exam/cache.go` men-cache paket soal & gladi per ujian dengan `InvalidateExamCache`. Puncak RAM burst 1000 klien turun dari ~916 MB menjadi **74.9–86.5 MB**. |
| B5 | Sedang | Perbandingan Iterasi 1 (klien k6) vs Iterasi 2 (server) di `RESULTS.md` tidak setara. | **SELESAI (DIKOREKSI)** | Catatan koreksi ditambahkan di `RESULTS.md` tanpa mengubah angka historis. |
| B6 | Sedang | Burst 1000 klien `stagger=0` sebelumnya gagal target `login p95 < 500 ms` (974 ms) dan jalur retry belum terpicu. | **SEBAGIAN** | Pasca-B4, p95 **sisi server** untuk `login` turun di bawah 500 ms (`loadgen` 319.63 ms, `k6` 128.85 ms), namun p95 **sisi klien** pada 1 laptop masih gagal (`loadgen` 989.98 ms, `k6` 1.44 s) dan jalur retry masih 0 kali terpicu sehingga perilaku saat koneksi penuh/5xx belum terbukti pada uji nyata. |
| B7 | Rendah | Histogram error menghitung semua status `>= 400`. | **SELESAI** | `internal/metrics/metrics.go`: `errors` hanya menghitung `5xx`; `status_4xx` dilaporkan terpisah per kode status. Diuji di `TestRegistryStatusSplitAndPerEndpointWriterMetrics`. |
| B8 | Rendah | `last_seen` hanya diperbarui heartbeat dengan 1 transaksi per heartbeat. | **SELESAI** | Diperbaiki di Iterasi 3 Tahap 3 (`internal/store/heartbeat.go`): disimpan di memori + flush berkala tiap 15 dtk dalam 1 transaksi + flush saat shutdown. |
| B9 | Rendah | Cookie `SameSite=Lax`, belum ada CSRF/pembatasan CIDR panel. | **SELESAI** | Diperbaiki di Iterasi 3 Tahap 6 (`SameSite=Strict`, header wajib `X-CAT-Client`, allowlist `-admin-cidrs`). |
| B10 | Rendah | Belum ada tes unit khusus untuk `cmd/seed`, `cmd/loadgen`, `cmd/crashcheck`. | **SEBAGIAN** | `cmd/seed`, `cmd/loadgen`, `cmd/crashcheck` diuji lewat smoke run end-to-end; belum ada file `*_test.go` di ketiga paket `cmd/*` tersebut. |
| B11 | Info | Kegagalan login k6 pada DB bekas `loadgen` akibat `409 needs_release`. | **SELESAI (TERDOKUMENTASI)** | Didokumentasikan bahwa uji dengan alat berbeda wajib memakai DB baru atau release sesi. |

## Pemetaan Butir Iterasi 3

| Tahap | Butir | Status | Bukti |
| --- | --- | --- | --- |
| 0 | Audit Iterasi 2 di `docs/STATUS.md` | SELESAI | `docs/STATUS.md` |
| 1 | Timer mulai setelah `/ready` (`menunggu_siap` -> `berjalan`), idempotent, timeout `menunggu_siap`, `remaining_seconds` | SELESAI | `migrations/003_ready_flow.sql`, `internal/exam/service.go`, `TestStartReadyFlowAndWindowEnforcement` |
| 2 | Tipe soal `pilihan_ganda` + `esai`, skor sementara `menunggu_koreksi`, kolom nilai manual, kunci tidak bocor | SELESAI | `migrations/004_question_types.sql`, `internal/store/store.go`, `TestMixedPGAndEssayGradingAndNoKeyLeak` |
| 3 | Heartbeat ringan di memori + flush berkala + shutdown flush; takeover baca memori | SELESAI (`-race` belum di Windows) | `internal/store/heartbeat.go`, `TestHeartbeatMemoryBufferAndPeriodicFlush` |
| 4 | Kontrak API `docs/openapi.yaml` (OpenAPI 3.1) + format error seragam + tes kontrak | SELESAI | `docs/openapi.yaml`, `internal/httpapi/openapi_test.go` |
| 5 | Hosting frontend `internal/web` (`go:embed`), cache header, `.gz`, `build.ps1`, `-dev-proxy` | SELESAI | `internal/web/web.go`, `build.ps1`, `internal/web/web_test.go` |
| 6 | Backup konsisten `VACUUM INTO` (pre-migrasi, terjadwal, admin endpoint, retensi) + restore test + CIDR & CSRF | SELESAI | `internal/store/backup.go`, `internal/httpapi/security.go`, `TestBackupVacuumIntoAndRestore`, `TestCSRFAndAdminCIDRProtection` |
| 7 | Windows service (`install|uninstall|start|stop|run`), rotasi log, firewall `netsh`, wizard `/setup` | SELESAI (install service/firewall belum dijalankan dengan hak Administrator di mesin uji) | `cmd/server/service_windows.go`, `cmd/server/logrotate.go`, `internal/httpapi/setup.go`, `TestSetupWizardFlow` |

## Pemetaan Butir Iterasi 3b

| Bagian | Butir | Status | Bukti |
| --- | --- | --- | --- |
| Tahap A | B1: restore `001_init.sql`, migrasi `006_drop_evolving_checks.sql`, tes fixture DB iterasi 1 + role `proktor` | SELESAI | `migrations/006_drop_evolving_checks.sql`, `internal/store/testdata/iter1_snapshot.db`, `TestMigrateFromIter1SnapshotFixture` |
| Tahap A | B3: hapus override `-hmac-secret` di `cmd/seed`, tes PIN valid setelah restart & restore backup | SELESAI | `cmd/seed/main.go`, `TestPINSecretValidAfterRestartAndBackupRestore` |
| Tahap A | B4: gzip `sync.Pool` (`BestSpeed`, skip `<1KB` & tipe terkompresi) + cache paket soal per ujian + invalidasi | SELESAI | `internal/httpapi/gzip.go`, `internal/exam/cache.go`, `TestGzipMiddlewareBehavior` |
| Tahap A | B7: statistik error hanya `5xx`; `4xx` terpisah per kode status | SELESAI | `internal/metrics/metrics.go`, `TestRegistryStatusSplitAndPerEndpointWriterMetrics` |
| Tahap A | Instrumentasi `writer_queue_wait` dan `writer_commit` **per endpoint** (di samping global) | SELESAI | `internal/metrics/metrics.go`, `internal/store/writer.go`, `internal/httpapi/server.go` (`/debug/stats`) |
| Tahap A | Uji ulang burst 1000 klien `stagger=0` (`loadgen` & `k6`) + laporan jujur di `RESULTS.md` | SELESAI (jujur: klien k6 gagal threshold `login p95 < 500 ms` di 1 laptop) | `RESULTS.md` bagian Iterasi 3b |
| Tahap A | Workflow CI Linux `-race` siap pakai + petunjuk pasang ke GitHub | SELESAI (belum dieksekusi di GitHub karena belum ada remote) | `.github/workflows/ci.yml`, `README.md` |
| Tahap B.1 | `SavedAnswer.seq` (`>=1`, monoton per soal), kolom `answers.seq`, respons `{question_id, applied, seq}`, tes urutan tertukar | SELESAI | `migrations/007_seq_and_session_reason.sql`, `internal/store/store.go`, `TestSeqOutOfOrderAtomicSubmitAndRevokedSessionCodes` |
| Tahap B.2 | Sanitasi HTML allowlist (`bluemonday`, pure Go), TeX `\(...\)`/`\[...\]`, `media_manifest: [{name, bytes}]`, tes XSS | SELESAI | `internal/exam/sanitize.go`, `internal/exam/sanitize_test.go`, `internal/exam/cache.go`, `TestMeLogoutExamInfoAndMediaManifest` |
| Tahap B.3 | Kode error `401 session_replaced` dan `401 session_released` + dokumentasi perilaku klien (antrean lokal tidak dibuang) | SELESAI | `internal/auth/auth.go`, `internal/httpapi/server.go`, `docs/openapi.yaml`, `TestSeqOutOfOrderAtomicSubmitAndRevokedSessionCodes` |
| Tahap B.4 | `GET /api/me`, `POST /api/logout`, dan `ExamInfo` (`judul, durasi_detik, aturan, mulai, selesai`) di `/api/login` & `/api/me` | SELESAI | `internal/httpapi/server.go`, `internal/exam/service.go`, `TestMeLogoutExamInfoAndMediaManifest` |
| Tahap B.5 | `POST /api/sessions/{id}/submit` body opsional `{answers:[...]}` atomik (aturan `seq` sama) | SELESAI | `internal/store/store.go`, `internal/httpapi/server.go`, `TestSeqOutOfOrderAtomicSubmitAndRevokedSessionCodes` |
| Tahap B.6 | Klarifikasi `questions` sudah urut murid (`urutan_soal` hanya referensi) | SELESAI | `docs/openapi.yaml`, `internal/exam/service.go` |
| Tahap B.7 | Dokumentasi fallback aman untuk soal bertipe tak dikenal | SELESAI | `docs/openapi.yaml` |
| Tahap B.8 | Pembaruan `cmd/seed` (tabel, `sub`/`sup`, TeX, gambar inline & di opsi), k6/loadgen/crashcheck/gladi, dan `docs/openapi.yaml` v0.4.0 | SELESAI | `cmd/seed/main.go`, `loadtest/*.js`, `cmd/loadgen/main.go`, `cmd/crashcheck/main.go`, `internal/httpapi/gladi.html`, `docs/openapi.yaml` |

## Frontend Ujian Murid (`web/` + `internal/web/dist`)

| Butir | Status | Bukti |
| --- | --- | --- |
| SPA React + Vite + TypeScript responsif Desktop & Mobile (login PIN, layar instruksi, pra-unduh `media_manifest` + `/ready`, ruang ujian, navigator nomor + bottom drawer mobile, review submit atomik, layar selesai) | SELESAI | `web/src/`, `internal/web/dist/`, `build.ps1`, `internal/web/handler_test.go` |
| Render HTML tersanitasi + rumus TeX `\(...\)`/`\[...\]` offline (KaTeX) + lightbox gambar + pengatur ukuran teks `A-/A/A+` + fallback aman tipe soal tak dikenal | SELESAI | `web/src/lib/mathHtml.ts`, `web/src/components/MathContent.tsx`, `web/src/components/ExamWorkspace.tsx` |
| Antrean jawaban lokal ber-`seq` di `localStorage`, retry+backoff, heartbeat 25 dtk, dan dialog login ulang tanpa membuang antrean saat `401 session_replaced`/`session_released` | SELESAI | `web/src/lib/answerQueue.ts`, `web/src/lib/api.ts`, `web/src/components/ExamWorkspace.tsx` |
| Pra-kompres `.gz` aset build & embed ke satu binary `cat-server.exe` tanpa CGO | SELESAI | `web/vite.config.ts`, `internal/web/handler_test.go`, `bin/cat-server.exe` |

## Panel Admin, Guru & Proktor (`/panel` + `/api/panel/*`)

| Butir | Status | Bukti |
| --- | --- | --- |
| Backend API Panel (`internal/store/panel.go`, `internal/httpapi/panel.go`): overview, CRUD user/staf, impor massal santri + reset PIN, CRUD ujian & bank soal (sanitasi HTML + isolasi `kunci`), upload media, monitoring proktor live, koreksi manual esai + hitung ulang skor otomatis, ekspor CSV Excel UTF-8 BOM | SELESAI | `internal/store/panel.go`, `internal/httpapi/panel.go`, `TestPanelEndToEnd_UsersExamsQuestionsMediaGradingAndExport` |
| SPA Panel responsif Desktop & Mobile (`web/panel/index.html`, `web/src/panel/*`): Ruang Proktor, Ujian & Bank Soal (pratinjau KaTeX + upload gambar), Santri & Cetak Kartu Ujian (`@media print`), Koreksi Esai & Rekap Nilai, Sistem/LAN/QR/Gladi/Backup | SELESAI | `web/src/panel/`, `web/vite.config.ts`, `internal/web/dist/panel/index.html` |
| Identitas & logo offline Pondok Pesantren Ainul Huda (tertanam di binary, tanpa internet) | SELESAI | `web/public/logo.png`, `web/public/favicon.png`, `internal/httpapi/setup.go`, `internal/httpapi/gladi.html` |
