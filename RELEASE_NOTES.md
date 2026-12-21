# Catatan Rilis — CAT Ainul Huda `v0.5.0-beta`

> **Status: BETA TEST (Uji Coba Lapangan / Gladi)**  
> Rilis ini ditujukan untuk uji coba langsung oleh panitia, guru, proktor, dan simulasi bersama santri sebelum digunakan pada ujian resmi berskala penuh. Mohon lakukan uji coba terlebih dahulu menggunakan **Mode Gladi (`/gladi`)** dan biasakan membuat **Backup Database** secara berkala.

---

## Berkas Rilis

- **`cat-server.exe`** (Windows `amd64` / 64-bit, ~14 MB, tanpa CGO)
  - Sudah mencakup seluruh sistem: Server Go, database SQLite tertanam, Aplikasi Ujian Santri (`/`), Panel Pengelola (`/panel`), Wizard Setup Awal (`/setup`), Mode Gladi (`/gladi`), logo Pondok Pesantren Ainul Huda, font lokal, dan rumus matematika KaTeX **100% offline**.
  - **Cara pakai:** letakkan di folder khusus (mis. `D:\CAT-Ainul-Huda\`), klik 2x `cat-server.exe`, izinkan Windows Firewall (*Private networks*), lalu buat akun Admin di `http://localhost:8080/setup`. Panduan lengkap tersedia di [README.md](README.md).

---

## Yang Tersedia di Versi `v0.5.0-beta`

### 1. Aplikasi Ujian Santri (`/`)
- Login aman berbasis **NIS + PIN unik 8 karakter** (tanpa karakter ambigu `0/O/1/I/l`) + **Token Ujian** yang dibuka/tutup oleh proktor.
- Proteksi satu sesi aktif per perangkat (`device_id`) dengan proteksi rate-limit agar santri tidak bisa menendang sesi temannya.
- **Timer adil (`/ready`)**: waktu ujian baru mulai berjalan setelah seluruh soal & gambar selesai diunduh ke HP/laptop santri.
- Antarmuka responsif HP & Laptop: pengatur ukuran teks (`A- / A / A+`), navigasi jempol sticky & drawer daftar soal di HP, pintasan keyboard (`A–E`, `←/→`) di desktop, tanda **Ragu-ragu**, dan **zoom lightbox** untuk gambar.
- **Tahan WiFi putus-nyambung**: jawaban tersimpan lokal dengan nomor urut (`seq`) dan otomatis dikirim ulang dengan retry+backoff saat koneksi kembali.
- Mendukung soal **Pilihan Ganda** & **Esai**, tabel, subskrip/superskrip, gambar di soal maupun pilihan, serta rumus matematika **KaTeX 100% offline**.

### 2. Pengawasan Anti-Curang & Ruang Proktor Live (`/panel`)
- Pengaturan anti-curang **per ujian**: aktif/nonaktif deteksi pindah tab/aplikasi, wajib Layar Penuh (*Fullscreen*), alarm suara di perangkat santri (Web Audio API offline), toleransi (*grace period*, default 3 detik), dan batas **kunci otomatis** (default 3x; bisa diatur `0` untuk mode peringatan saja).
- Pemblokiran klik kanan & salin teks pada area soal (kotak jawaban esai tetap berfungsi normal).
- **Ruang Proktor Live**:
  - Default menampilkan langsung **Peserta Ujian Ini** (bisa beralih ke semua santri terdaftar).
  - Kontrol **Buka / Tutup / Acak Token Ujian**.
  - Tombol **🔔 Bunyi Pengawas (NYALA / MATI)** — membunyikan lonceng lembut di laptop pengawas saat ada santri keluar dari ujian.
  - **Antrean Kartu Peringatan Live per Santri**: tetap rapi dan bisa di-scroll meski banyak santri keluar bersamaan, memprioritaskan santri yang terkunci di paling atas, dengan tombol langsung **Log** dan **Buka Kunci**.
  - **Modal Log Pelanggaran** (waktu, jenis pelanggaran, durasi keluar) dan 1-klik **Buka Kunci** maupun **Release Sesi** ganti perangkat.

### 3. Panel Pengelola dengan Pemisahan Hak Akses Ketat (RBAC)
- **`admin`**: kontrol penuh termasuk manajemen akun staf, hapus data, serta **Backup, Unduh `.db`, dan Restore Live Database** (`VACUUM INTO`, lengkap dengan backup pengaman otomatis sebelum restore).
- **`guru`**: **Editor Soal Visual** ramah awam (tanpa ketik HTML; tersedia toolbar format teks, pembuat tabel visual, 16 preset rumus Matematika, unggah gambar langsung, klik lingkaran kunci A–E) + **Koreksi Manual Esai** & ekspor rekap nilai **Excel (`.csv`)**.
- **`proktor`**: Ruang Proktor Live, manajemen **Santri & Kartu PIN** (impor CSV/Excel, Reset PIN, **Cetak Kartu Ujian** berlogo Ainul Huda), serta **Mode Gladi**.

### 4. Mode Gladi & Ketahanan Data
- **Mode Gladi (`/gladi` & `/gladi/dashboard` + `/qr`)**: uji kapasitas WiFi/router sekolah dengan HP nyata sehari sebelum ujian dengan indikator lampu lalu lintas (Hijau / Kuning / Merah).
- **SQLite WAL + `synchronous=FULL`** dengan *adaptive group commit* agar aman terhadap mati listrik/crash mendadak.
- Dukungan **Windows Service** (`cat-server.exe install` / `start` / `stop` / `uninstall`) dengan auto-restart, rotasi log, dan pembukaan Windows Firewall otomatis.

---

## Batasan & Catatan Penting Versi Beta

Mohon perhatikan beberapa hal berikut selama masa **Beta Test**:

1. **Verifikasi Kapasitas WiFi di Lokasi Wajib Dilakukan**
   - Sisi server (`cat-server.exe`) terbukti stabil hingga sekitar **300 siswa serentak** pada pengujian loopback di satu laptop Windows (8 GB RAM, SSD, 2C/4T).
   - Kapasitas router WiFi sekolah dan pemakaian nyata banyak HP bersamaan **belum teruji di lingkungan Anda** — wajib jalankan **Mode Gladi (`/gladi`)** sebelum hari ujian.
2. **Perilaku Browser HP pada Fitur Anti-Curang**
   - **iOS Safari (iPhone/iPad)** tidak mendukung API *Fullscreen* di browser web; sistem otomatis melewati paksaan layar penuh di iOS, namun deteksi keluar tab/aplikasi, log server, lonceng pengawas, dan kunci otomatis tetap berjalan.
   - Jika HP santri dalam keadaan **mute / senyap**, alarm suara di HP santri tidak akan terdengar. Andalkan **🔔 Bunyi Pengawas** di laptop proktor, log pelanggaran, dan **kunci otomatis**.
3. **Fitur yang Belum Ada di Beta Ini**
   - Impor bank soal massal dari file Word (`.docx`) / Excel belum tersedia (input soal saat ini dilakukan lewat Editor Visual satu per satu; sedangkan impor data santri sudah mendukung CSV/Excel).
   - Tipe soal tambahan (*Benar/Salah*, *Pilihan Ganda Kompleks*, *Isian Singkat*) baru disiapkan di struktur database/API; tampilan saat ini berfokus pada **Pilihan Ganda** & **Esai**.
4. **Pengujian `-race` di Windows**
   - Seluruh unit test & integrasi Go (`go vet` dan `go test`) telah lulus di Windows; pengecekan Go race detector (`-race`) belum dijalankan secara lokal karena keterbatasan kompiler C di lingkungan build Windows (workflow CI Linux tersedia di `.github/workflows/ci.yml`).
5. **Tidak Ada Password Bawaan**
   - Demi keamanan, tidak ada akun `admin/admin123` pada database baru. Akun admin pertama selalu dibuat lewat **`http://localhost:8080/setup`**.

---

## Daftar Cek Uji Coba (Beta Test Checklist)

Saat menguji versi beta ini di sekolah/pesantren, disarankan mengecek alur berikut:
- [ ] Instalasi bersih (`cat-server.exe` → `/setup` → buat akun Admin → `/panel`).
- [ ] Buat akun `guru` dan `proktor`, pastikan masing-masing hanya melihat menu sesuai perannya.
- [ ] Impor daftar santri dari CSV/Excel dan coba **Cetak Kartu Ujian**.
- [ ] Buat 1 ujian contoh berisi soal PG, soal bergambar, soal berumus matematika, dan soal Esai.
- [ ] Uji coba dari **2–5 HP berbeda** (Android Chrome & iPhone Safari) via WiFi lokal: login, unduh paket, jawab soal, keluar tab/aplikasi untuk menguji alarm + notifikasi antrean di laptop proktor + **Buka Kunci**, lalu submit.
- [ ] Uji **Koreksi Esai**, unduh **Rekap Nilai `.csv`**, dan uji **Backup → Unduh → Restore**.
- [ ] Jalankan **Mode Gladi (`/gladi`)** bersama beberapa santri di ruangan ujian untuk mengukur kestabilan WiFi.

---

## Pelaporan Bug / Masukan Beta

Jika menemukan kendala atau saran perbaikan selama masa beta, catat dan lampirkan:
1. Perangkat & browser yang dipakai (mis. *Android Chrome / iPhone Safari / Windows Edge*).
2. Peran yang sedang dipakai (*Santri / Proktor / Guru / Admin*) dan langkah singkat sebelum kendala muncul.
3. Tangkapan layar (*screenshot*) atau pesan error yang tampil.
4. Jika server dijalankan dengan `-log-file`, sertakan potongan log terakhir di `data/logs/cat-server.log`.
