# TUGAS: Prototipe jalur kritis untuk aplikasi ujian CAT (Computer Assisted Test) sekolah

## Konteks
Saya membangun aplikasi ujian CAT untuk sekolah yang berjalan 100% offline di LAN
tertutup. Servernya SATU laptop Windows (RAM 8 GB, SSD), murid mengakses lewat
WiFi/LAN memakai http://IP-laptop. Skala pemakaian nyata biasanya 30-50 siswa,
tapi sistem harus terbukti kuat sampai ~1000 siswa (bergelombang/serentak).
Saya satu-satunya maintainer, jadi sederhana dan minim dependensi itu prioritas.

Tujuan prototipe ini BUKAN membuat produk jadi, melainkan MEMBUKTIKAN DENGAN
ANGKA bahwa Go + SQLite sanggup menangani jalur kritis ujian pada skala
30/100/300/1000 siswa di laptop sasaran. Hasil uji akan menentukan keputusan
arsitektur berikutnya.

## Batasan teknis (wajib)
- Bahasa: Go (versi stabil terbaru). Satu binary, target build windows/amd64
  (cross-compile dari mesin apa pun harus bisa). Tanpa CGO.
- Database: SQLite via driver pure Go `modernc.org/sqlite`. Tanpa Redis, tanpa
  Docker, tanpa message queue, tanpa service eksternal apa pun.
- HTTP: standard library `net/http` (boleh `chi` untuk routing). Tanpa framework
  berat. Respons JSON. Kompresi gzip untuk respons besar (paket soal).
- Tidak ada akses internet saat runtime. Jangan memakai CDN atau panggilan keluar.
- Konfigurasi lewat flag/env/file config sederhana: alamat listen (default :8080),
  path database, path folder media, mode sinkron SQLite (normal|full),
  ukuran/interval batch writer.
- Graceful shutdown: saat dihentikan, flush antrean penulisan sebelum keluar.
- Logging terstruktur sederhana (`log/slog`). Sediakan endpoint `GET /healthz` dan
  `GET /debug/stats` (ukuran antrean writer, rata-rata ukuran batch, jumlah
  sesi aktif, memori proses).

## Di luar ruang lingkup (JANGAN dibuat)
Frontend/UI, panel admin/guru, parsing Word, soal esai, dashboard proktor,
OCR, instalasi sebagai Windows Service. Hanya API + skrip uji.

## Skema SQLite (boleh disesuaikan seperlunya, jelaskan alasannya)
- users(id, nis UNIQUE, nama, role, password_hash NULL)
- exams(id, judul, durasi_menit, mulai, selesai, token, settings_json)
- questions(id, exam_id, tipe, isi, opsi_json, kunci, poin, group_id NULL, media)
- exam_sessions(id, exam_id, user_id, started_at, deadline_at, urutan_soal_json,
  status[berjalan|selesai], skor NULL, UNIQUE(exam_id, user_id))
- answers(session_id, question_id, jawaban, updated_at,
  PRIMARY KEY(session_id, question_id))
- auth_sessions(token_hash, user_id, perangkat, created_at, last_seen)
Buat index yang diperlukan. Gunakan migrasi SQL sederhana (file .sql yang
dijalankan saat start).

## Pragma & penulisan (inti prototipe)
- journal_mode=WAL, busy_timeout, temp_store=MEMORY, synchronous bisa dipilih
  lewat config (NORMAL atau FULL).
- SATU goroutine penulis (single writer). Semua operasi tulis (simpan jawaban,
  buat sesi, submit, update last_seen) dikirim lewat channel ke penulis itu.
- Penulis mengelompokkan permintaan: flush setiap 50 ms ATAU 200 item (dua nilai
  ini configurable), semuanya dalam SATU transaksi.
- Respons ke klien dikirim SETELAH commit sukses (artinya "tersimpan" = benar-benar
  tersimpan). Jika commit gagal, kembalikan error ke semua permintaan dalam batch.
- Pembacaan memakai pool koneksi terpisah (read-only).

## Endpoint
1. POST /api/login
   - Murid: body {nis, token}. `token` = token ujian (kode pendek yang ada di
     tabel exams). JANGAN memakai bcrypt/argon2 di jalur login murid (login
     serentak 1000 murid akan membebani CPU). Bandingkan token dengan constant-time.
   - Admin/guru (untuk kelengkapan saja): {nis, password} dengan bcrypt.
   - Hasil: cookie sesi opaque (HttpOnly), simpan hash SHA-256 token di
     auth_sessions. Aturan SATU sesi aktif per murid: login baru memutus sesi
     lama (hapus baris auth_sessions lama).
2. POST /api/exams/{id}/start  (butuh login murid)
   - Idempotent: jika exam_sessions untuk (exam,user) sudah ada, kembalikan yang
     sama (urutan soal tidak berubah).
   - Jika belum ada: buat sesi, hitung deadline_at = sekarang + durasi, buat urutan
     soal acak (crypto/rand). Soal dengan group_id yang sama harus tetap
     berurutan sebagai satu blok (blok diacak, isi blok urutan tetap).
   - Respons: id sesi, paket soal sesuai urutan (isi, opsi, media, poin) TANPA
     kunci, sisa detik, jawaban yang sudah tersimpan (untuk resume).
3. PUT /api/sessions/{id}/answers
   - Body: {answers:[{question_id, jawaban}]}. Upsert ke tabel answers.
   - Tolak jika sesi sudah selesai atau lewat deadline_at + 5 detik toleransi.
   - Respons: {saved:n, remaining_seconds}.
4. POST /api/sessions/{id}/heartbeat
   - Update last_seen, kembalikan remaining_seconds (waktu server adalah acuan).
5. POST /api/sessions/{id}/submit
   - Idempotent. Hitung skor untuk pilihan ganda (bandingkan answers dengan
     questions.kunci, jumlahkan poin), simpan skor, status=selesai.
   - Auto-submit saat waktu habis dijalankan server (goroutine pemindai periodik)
     untuk sesi yang lewat deadline.
6. GET /media/* : sajikan file statis dari folder media dengan header cache.

Aturan keamanan yang HARUS ada tesnya: kolom `kunci` tidak boleh pernah muncul
di respons API untuk murid (buat tes otomatis yang memindai respons start).
Murid tidak boleh mengakses sesi milik murid lain.

## Skrip seed (cmd/seed)
Membuat N murid (default 1000), satu ujian 40 soal pilihan ganda (A-E) dengan
sebagian soal memiliki gambar, dan beberapa soal berbagi group_id. Hasilkan
file media dummy berukuran sekitar 100-200 KB (isi bebas, nama .webp) agar uji
bandwidth realistis. Cetak token ujian di akhir.

## Uji beban (folder loadtest/)
A. Skrip k6 (JavaScript), parameter lewat env (BASE_URL, VUS, TOKEN):
   1. alur_normal: login -> start -> 40 soal dengan jeda berpikir acak (versi
      "stres" dengan jeda dipersingkat untuk laju simpan 3-5x lipat) -> heartbeat
      tiap 25 detik -> submit.
   2. lonjakan_mulai: semua VU login+start dalam jendela 5 detik.
   3. lonjakan_submit: semua VU submit dalam jendela 5 detik.
   Gunakan threshold k6: login p95<500ms, start p95<2s, simpan jawaban p95<200ms,
   submit p95<1s, error rate<0.1%.
B. Alat uji ketahanan (cmd/crashcheck, Go): menjalankan beberapa ratus klien
   virtual yang menyimpan jawaban dan mencatat SETIAP jawaban yang sudah
   dikonfirmasi server (ack) ke file log lokal. Setelah itu proses server dimatikan
   paksa (kill -9 / taskkill /F) di tengah beban, dinyalakan lagi, lalu alat
   membandingkan log ack dengan isi database dan melaporkan jumlah jawaban
   terkonfirmasi yang hilang (target: 0). Jalankan dengan synchronous=normal dan full.

## Tes otomatis (go test)
- Kunci tidak bocor, idempotensi start/submit, satu sesi aktif per murid,
  pengacakan menjaga blok group_id, penolakan jawaban setelah deadline,
  penulis batch benar saat banyak goroutine menulis bersamaan (jalankan dengan -race),
  graceful shutdown tidak kehilangan data di antrean.

## Cara kerja yang saya minta
Kerjakan bertahap, commit tiap tahap, jalankan tes sebelum lanjut, dan beri laporan
singkat di akhir tiap tahap:
  Tahap 1: struktur repo, migrasi, skema, seed, endpoint login/start + tesnya.
  Tahap 2: penulis batch SQLite, endpoint answers/heartbeat/submit, auto-submit, tes.
  Tahap 3: skrip k6 + crashcheck + /debug/stats.
  Tahap 4: README (cara build untuk Windows, menjalankan server, seed, menjalankan
           k6 dari mesin lain lewat LAN, cara membaca hasil) + template RESULTS.md
           berisi tabel kosong untuk skala 30/100/300/1000 (p95 tiap endpoint,
           error rate, RAM, CPU, jawaban hilang, mode synchronous).
Struktur repo: cmd/server, cmd/seed, cmd/crashcheck, internal/{auth,exam,store,httpapi},
migrations/, loadtest/, README.md, RESULTS.md.
Jangan menambah fitur di luar ruang lingkup dan jangan menambah dependensi
yang tidak perlu. Jika ada keputusan desain yang ambigu atau kamu tidak setuju
dengan salah satu instruksi di atas, sebutkan alasannya dan usulkan alternatif
sebelum mengimplementasikannya.

## Kriteria selesai
- `go build` menghasilkan satu binary windows/amd64; `go vet` dan `go test -race ./...` lulus.
- Server berjalan dengan satu perintah, seed membuat 1000 murid dalam hitungan detik.
- Skrip k6 dan crashcheck bisa dijalankan sesuai README.
- Semua angka di RESULTS.md bisa saya isi dengan menjalankan skrip di laptop sasaran.