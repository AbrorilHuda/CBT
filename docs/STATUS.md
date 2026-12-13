# STATUS — Audit Iterasi 2 (dibuat di awal Iterasi 3, Tahap 0)

Tanggal audit: 2026-12-13. Audit ini **tidak mengubah kode**; semua bukti di bawah dijalankan ulang pada hari audit.

## Bukti eksekusi

| Pemeriksaan | Hasil |
| --- | --- |
| `go vet ./...` | lulus (exit 0) |
| `go test -count=1 ./...` | lulus (exit 0): `auth`, `exam`, `httpapi` (11 tes), `metrics`, `store` (5 tes) |
| `go test -race ./...` | **BELUM dijalankan.** Tidak ada `gcc` di mesin Windows ini (`where gcc` kosong), sedangkan `-race` butuh CGO. |
| Workflow `.github/workflows/ci.yml` (Linux, `-race`) | **Ada tetapi belum pernah dieksekusi**: repo tidak punya remote, jadi tidak ada bukti ia lulus. |
| `cat-crashcheck` ulang (200 → 100 klien, kill 3 dtk) | `sync=full`: 652 ack, 0 hilang. `sync=normal`: 599 ack, 0 hilang. (Pertama kali dijalankan setelah login PIN diperkenalkan; sebelumnya hanya dikompilasi.) |
| k6 `lonjakan_mulai.js`, DB bersih, 100 VU, `STAGGER_SEC=0` | lulus: 0% gagal, 0 `giveup`, login p95 82.6 ms, start p95 208.7 ms |

## Pemetaan butir Iterasi 2

| # | Butir | Status | Bukti / catatan |
| --- | --- | --- | --- |
| 1 | Group commit adaptif (blok item pertama, drain non-blocking sampai `batch-size`) | SELESAI | `internal/store/writer.go` (`loop`, `flush`); tes `TestBatchWriterIdleLowLatency`, `TestBatchWriterConcurrentWrites` |
| 1 | Opsi `batch-linger` (default 0) | SELESAI | `cmd/server/main.go` (`-batch-linger`); tes shutdown memakai linger 5 dtk |
| 1 | Respons setelah COMMIT; commit gagal → error ke semua; shutdown flush | SELESAI | `TestBatchWriterCommitFailureReturnsErrorToAll`, `TestBatchWriterGracefulShutdownFlushesQueue` |
| 1 | Tes dengan `-race` | **SEBAGIAN** | Tesnya ada, tetapi tidak pernah dijalankan dengan `-race` (lihat atas) |
| 2 | Default `synchronous=full` | SELESAI | `internal/store/store.go` (default `FULL`), `TestStoreOpenPragmasAndMigrations` memeriksa `synchronous=2` |
| 2 | README/RESULTS: crashcheck tidak membedakan normal vs full | SELESAI | `README.md` bagian 5; `RESULTS.md` catatan Iterasi 2; dikonfirmasi ulang hari ini |
| 3 | Histogram sisi server per endpoint (p50/p95/p99, jumlah, error) | SELESAI | `internal/metrics/metrics.go`, `/debug/stats`, `TestDebugStatsEndpoint` |
| 3 | Per endpoint: waktu tunggu antrean writer dan durasi commit | **SEBAGIAN** | `queue_wait` dan `commit_duration` hanya **global untuk writer**, bukan per endpoint seperti spesifikasi |
| 3 | `POST /debug/stats/reset` (loopback / header rahasia) | SELESAI | `allowDebugReset`; diuji di `TestDebugStatsEndpoint` |
| 3 | Koneksi aktif + goroutine | SELESAI | `ConnState` di `cmd/server/main.go`; `goroutines` di `/debug/stats` |
| 4 | k6: retry backoff + jitter, `RETRY=1`, metrik `retry_count`/`giveup_count`, `STAGGER_SEC` | SELESAI (kode) / **SEBAGIAN (bukti)** | `loadtest/lib.js`. Jalur retry **belum pernah terpicu** dalam uji nyata (0 retry di semua run), jadi perilaku saat 5xx/refused belum terbukti |
| 4 | k6 skenario `STAGGER_SEC=0` pada 1000 VU | **BELUM** | Hanya `loadgen` yang dijalankan pada 1000 klien; k6 baru dicoba 100 VU |
| 4 | `cmd/loadgen` (Go) dengan opsi sama + ringkasan p50/p95/p99 + retry/error | SELESAI | `cmd/loadgen/main.go`; tanpa tes unit otomatis |
| 4 | README: panduan afinitas/prioritas satu laptop | SELESAI | `README.md` bagian 4 |
| 5 | PIN 8 karakter tanpa 0/O/1/I/l, HMAC-SHA256, constant-time, bukan bcrypt | SELESAI | `auth.GenerateUnambiguousCode`, `ComputePinHMAC`; `TestGenerateUnambiguousCode`, `TestStudentPINRequiredAndDeviceTakeoverPolicy` |
| 5 | Secret dibuat saat inisialisasi, disimpan di DB/config | SELESAI, ada bug (B3) | `Store.EnsureHMACSecret` |
| 5 | Login `{nis, pin, token_ujian, device_id}` + pintu token aktif/nonaktif lewat endpoint | SELESAI | `POST /api/proktor/exams/{id}/token`; `TestProktorExamTokenToggleAndLoginRateLimit` |
| 5 | Rate limit per NIS dan per IP (5 gagal → 60 dtk) | SELESAI | `internal/auth/ratelimit.go`; `TestLoginRateLimiter`, uji HTTP 429 + `Retry-After` |
| 5 | Takeover: device sama menggantikan; device lain ditolak 409 `needs_release` selama aktif ≤ 90 dtk; boleh setelah senyap | SELESAI | `Store.ReplaceAuthSessionWithPolicy`; `TestStudentPINRequiredAndDeviceTakeoverPolicy` |
| 5 | `POST /api/proktor/users/{id}/release` | SELESAI | diuji di tes yang sama |
| 5 | Login admin/guru/proktor bcrypt "di jalur terpisah" | **SEBAGIAN** | bcrypt dipakai, tetapi lewat endpoint `/api/login` yang sama (cabang `password`), bukan endpoint terpisah |
| 5 | `cat-seed` menghasilkan `kartu_ujian.csv` | SELESAI | `cmd/seed/main.go`; dicoba manual (header + PIN 8 karakter) |
| 5 | Tes: murid A tidak bisa login sebagai B, kunci tidak bocor | SELESAI | `TestStudentPINRequiredAndDeviceTakeoverPolicy`, `TestStartExamIdempotentAndNoKunciLeak` |
| 6 | `-reset` default false; tolak jika DB berisi data | SELESAI | dicoba manual (exit 1 + pesan); belum ada tes otomatis untuk `cmd/seed` |
| 6 | Tanpa kredensial bawaan; admin acak/`-admin-password`; `-dev` | SELESAI | `cmd/seed/main.go` |
| 7 | Mode gladi aktif hanya dengan `-gladi` atau toggle admin | SELESAI, ada penyimpangan (B2) | `registerGladiRoutes`, `handleGladiConfig` |
| 7 | `/gladi` satu file HTML+JS vanilla ter-embed; paket tanpa kunci; simpan+heartbeat dengan retry; laporan | SELESAI | `internal/httpapi/gladi.html`, `TestGladiModeSecurityDashboardAndQR` |
| 7 | `POST /api/gladi/report` + tabel `gladi_reports` | SELESAI | `migrations/002_iter2.sql` |
| 7 | `/gladi/dashboard` terproteksi, ringkasan, lampu lalu lintas configurable, hapus data | SELESAI | `gladi.go`, `gladi_dashboard.html` |
| 7 | Cetak IP LAN saat start; QR PNG di `/qr` | SELESAI | `DetectLANIPs`; `go-qrcode` (pure Go) |
| 7 | Dibuka dari HP lewat WiFi rumah dan laporan muncul di dashboard | **BELUM DIBUKTIKAN** | Hanya diuji dengan `httptest`; belum pernah dibuka dari perangkat fisik |
| 8 | README: Keterbatasan uji + Klaim kapasitas yang sah | SELESAI | `README.md` bagian 7 |
| 8 | RESULTS: riwayat iterasi 1 dipertahankan + bagian iterasi 2 | SELESAI, ada masalah (B5) | `RESULTS.md` |

## Bug dan penyimpangan yang ditemukan

| ID | Tingkat | Temuan | Rencana |
| --- | --- | --- | --- |
| B1 | **Tinggi** | `migrations/001_init.sql` **diedit di tempat** (menambah `'proktor'` ke `CHECK(role ...)`) setelah dipakai. Migrasi dilacak per nama berkas, jadi DB yang dibuat pada iterasi 1 tidak mendapat perubahan itu dan akan menolak membuat user ber-role `proktor` (SQLite tidak bisa `ALTER` CHECK). Mengubah migrasi yang sudah terbit juga melanggar prinsip migrasi append-only. | Kembalikan 001 ke bentuk asal dan tambahkan migrasi baru yang membangun ulang tabel `users` (Tahap 1) |
| B2 | Sedang | Toggle mode gladi (`/api/proktor/gladi/config`) hanya di memori; hilang saat restart. `PUT /api/gladi/answer` hanya menulis satu kunci `app_settings`, bukan tabel `answers`, sehingga biaya tulis gladi tidak identik dengan ujian sungguhan. | Catat di dokumentasi; pertimbangkan tabel khusus pada iterasi lain |
| B3 | Sedang | `cat-seed -hmac-secret X` memakai X tetapi **tidak menyimpannya**. Server yang dijalankan tanpa flag yang sama akan membuat secret baru dan **semua PIN di kartu ujian gagal**. | Simpan secret override ke DB saat seed atau tolak override di seed |
| B4 | Sedang | Gzip middleware memakai `gzip.Writer` per permintaan serentak (~800 KB tiap writer). Pada uji `spike-start` 1000 klien `stagger=0` (klien Go otomatis mengirim `Accept-Encoding: gzip`) server mencapai `sys≈916 MB`, `alloc≈769 MB`, 1208 goroutine. Masih muat di 8 GB tetapi mengancam target 1000. | Ukur ulang; batasi konkurensi gzip atau pakai level lebih rendah |
| B5 | Sedang | Tabel "Sebelum vs Sesudah" di `RESULTS.md` membandingkan p95 **sisi klien k6** (iterasi 1) dengan p50/p95 **sisi server** (iterasi 2): bukan perbandingan setara, dan histogram menginterpolasi dalam bucket (angka perkiraan). Klaim "turun ~3x" tidak bisa dipertahankan sebagai angka pasti. | Tambahkan catatan koreksi di RESULTS tanpa mengubah angka lama; ukur ulang dengan metode sama bila perlu |
| B6 | Sedang | Skenario burst 1000 klien `stagger=0` **gagal** target `login p95 < 500 ms` (server: 974 ms), dan retry tidak pernah terpicu. Klaim bahwa "retry+jitter cukup mengatasi lonjakan" **belum terbukti**. | Tetap dilaporkan sebagai belum terbukti |
| B7 | Rendah | Histogram menghitung semua status ≥ 400 sebagai "error" (termasuk 401/409/429 yang sah). | Dokumentasikan |
| B8 | Rendah | `last_seen` hanya diperbarui oleh `heartbeat` (bukan simpan jawaban), dan tiap heartbeat memicu satu tulisan DB. | Diubah di Tahap 3 (di memori + flush berkala) |
| B9 | Rendah | Cookie sesi `SameSite=Lax`; belum ada perlindungan CSRF; endpoint proktor/admin dan `/gladi/dashboard` terbuka dari alamat mana pun di LAN (hanya login). | Tahap 6 |
| B10 | Rendah | Tidak ada tes otomatis untuk `cmd/seed`, `cmd/loadgen`, `cmd/crashcheck`, dan skrip k6. | Tambah tes seperlunya pada tahap terkait |
| B11 | Info | Run k6 Tahap 3 iterasi 2 sempat gagal 100% pada login. Penyebab terkuat: `loadgen` baru saja login pada DB yang sama dengan `device_id` berbeda sehingga k6 mendapat `409 needs_release` (perilaku benar). Pada DB bersih k6 lulus (lihat bukti). Commit saat itu dibuat tanpa menjelaskan hal ini. | Dicatat di sini |

## Kesimpulan

Fungsionalitas iterasi 2 hampir seluruhnya ada dan teruji lewat tes otomatis, namun: `-race` belum pernah dijalankan, CI belum pernah dieksekusi, jalur retry dan kapasitas 1000 klien belum terbukti, dan ada satu cacat migrasi (B1) yang harus diperbaiki sebelum DB iterasi 1/2 dipakai ulang.
