package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cat-aida/internal/auth"
	"cat-aida/internal/exam"
	"cat-aida/internal/store"
)

type optionItem struct {
	Kode string `json:"kode"`
	Teks string `json:"teks"`
}

func main() {
	dbPath := flag.String("db", "cat.db", "SQLite database path")
	mediaDir := flag.String("media", "media", "output directory for dummy .webp media files")
	csvPath := flag.String("csv", "kartu_ujian.csv", "output CSV file for student login cards (nis,nama,pin)")
	numStudents := flag.Int("students", 1000, "number of students to seed")
	numQuestions := flag.Int("questions", 40, "total number of questions (mixed pilihan_ganda + esai)")
	numEssays := flag.Int("essays", 4, "number of essay questions included in total questions (default 4)")
	durasi := flag.Int("duration", 90, "exam duration in minutes")
	tokenFlag := flag.String("token", "", "optional exam token (default: random 6-char)")
	adminPassFlag := flag.String("admin-password", "", "admin password (if empty and not -dev, a random 12-char password is generated and printed once)")
	devMode := flag.Bool("dev", false, "DEV ONLY: create default admin/admin123 and guru1/guru123 accounts")
	reset := flag.Bool("reset", false, "explicitly wipe existing data before seeding (default false for safety)")
	flag.Parse()

	start := time.Now()

	st, err := store.Open(store.Config{
		DBPath:   *dbPath,
		SyncMode: "full",
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "open db: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	ctx := context.Background()
	hasData, err := st.HasAnyData(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "check existing data: %v\n", err)
		os.Exit(1)
	}
	if hasData && !*reset {
		fmt.Fprintf(os.Stderr, "ABORT: database %q sudah berisi data. Jalankan dengan flag -reset secara eksplisit jika benar-benar ingin menghapus dan mengisi ulang.\n", *dbPath)
		os.Exit(1)
	}

	if err := os.MkdirAll(*mediaDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "create media dir: %v\n", err)
		os.Exit(1)
	}

	// Secret is always generated once and stored in the DB (app_settings) so server and backups stay in sync.
	hmacSecret, err := st.EnsureHMACSecret(ctx, "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "ensure hmac secret: %v\n", err)
		os.Exit(1)
	}

	examToken := strings.ToUpper(strings.TrimSpace(*tokenFlag))
	if examToken == "" {
		examToken, err = auth.GenerateUnambiguousCode(6)
		if err != nil {
			fmt.Fprintf(os.Stderr, "generate token: %v\n", err)
			os.Exit(1)
		}
	}

	adminPassword := *adminPassFlag
	adminPassGenerated := false
	if adminPassword == "" {
		if *devMode {
			adminPassword = "admin123"
		} else {
			adminPassword, err = auth.GenerateUnambiguousCode(12)
			if err != nil {
				fmt.Fprintf(os.Stderr, "generate admin password: %v\n", err)
				os.Exit(1)
			}
			adminPassGenerated = true
		}
	}

	adminHash, err := auth.HashPassword(adminPassword)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hash admin password: %v\n", err)
		os.Exit(1)
	}

	var guruHash string
	if *devMode {
		guruHash, err = auth.HashPassword("guru123")
		if err != nil {
			fmt.Fprintf(os.Stderr, "hash guru password: %v\n", err)
			os.Exit(1)
		}
	}

	db := st.WriteDB()
	tx, err := db.Begin()
	if err != nil {
		fmt.Fprintf(os.Stderr, "begin tx: %v\n", err)
		os.Exit(1)
	}

	if *reset {
		tables := []string{"answers", "exam_sessions", "auth_sessions", "gladi_reports", "questions", "exams", "users"}
		for _, t := range tables {
			if _, err := tx.Exec("DELETE FROM " + t); err != nil {
				_ = tx.Rollback()
				fmt.Fprintf(os.Stderr, "clear %s: %v\n", t, err)
				os.Exit(1)
			}
		}
		_, _ = tx.Exec("DELETE FROM sqlite_sequence")
	}

	// Seed admin account
	if _, err := tx.Exec(
		`INSERT INTO users (nis, nama, role, password_hash, pin_hmac) VALUES (?, ?, 'admin', ?, NULL)`,
		"admin", "Administrator", adminHash,
	); err != nil {
		_ = tx.Rollback()
		fmt.Fprintf(os.Stderr, "insert admin: %v\n", err)
		os.Exit(1)
	}
	if *devMode {
		if _, err := tx.Exec(
			`INSERT INTO users (nis, nama, role, password_hash, pin_hmac) VALUES (?, ?, 'guru', ?, NULL)`,
			"guru1", "Guru Pengawas (DEV)", guruHash,
		); err != nil {
			_ = tx.Rollback()
			fmt.Fprintf(os.Stderr, "insert guru: %v\n", err)
			os.Exit(1)
		}
	}

	// Prepare kartu_ujian.csv
	if dir := filepath.Dir(*csvPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			_ = tx.Rollback()
			fmt.Fprintf(os.Stderr, "create csv dir: %v\n", err)
			os.Exit(1)
		}
	}
	csvFile, err := os.Create(*csvPath)
	if err != nil {
		_ = tx.Rollback()
		fmt.Fprintf(os.Stderr, "create csv %s: %v\n", *csvPath, err)
		os.Exit(1)
	}
	csvWriter := csv.NewWriter(csvFile)
	_ = csvWriter.Write([]string{"nis", "nama", "pin"})

	// Seed N students with random 8-char unambiguous PINs (stored only as HMAC-SHA256)
	userStmt, err := tx.Prepare(`INSERT INTO users (nis, nama, role, password_hash, pin_hmac) VALUES (?, ?, 'murid', NULL, ?)`)
	if err != nil {
		_ = csvFile.Close()
		_ = tx.Rollback()
		fmt.Fprintf(os.Stderr, "prepare user insert: %v\n", err)
		os.Exit(1)
	}
	for i := 1; i <= *numStudents; i++ {
		nis := fmt.Sprintf("NIS%04d", i)
		nama := fmt.Sprintf("Siswa Uji %04d", i)
		pin, err := auth.GenerateUnambiguousCode(8)
		if err != nil {
			_ = userStmt.Close()
			_ = csvFile.Close()
			_ = tx.Rollback()
			fmt.Fprintf(os.Stderr, "generate pin for %s: %v\n", nis, err)
			os.Exit(1)
		}
		pinHMAC := auth.ComputePinHMAC(pin, hmacSecret)
		if _, err := userStmt.Exec(nis, nama, pinHMAC); err != nil {
			_ = userStmt.Close()
			_ = csvFile.Close()
			_ = tx.Rollback()
			fmt.Fprintf(os.Stderr, "insert student %s: %v\n", nis, err)
			os.Exit(1)
		}
		if err := csvWriter.Write([]string{nis, nama, pin}); err != nil {
			_ = userStmt.Close()
			_ = csvFile.Close()
			_ = tx.Rollback()
			fmt.Fprintf(os.Stderr, "write csv %s: %v\n", nis, err)
			os.Exit(1)
		}
	}
	_ = userStmt.Close()
	csvWriter.Flush()
	if err := csvWriter.Error(); err != nil {
		_ = csvFile.Close()
		_ = tx.Rollback()
		fmt.Fprintf(os.Stderr, "flush csv: %v\n", err)
		os.Exit(1)
	}
	_ = csvFile.Close()

	// Seed 1 exam active for 24 hours with sanitized HTML instructions
	now := time.Now().Unix()
	aturanHTML := exam.SanitizeQuestionHTML(
		`<p><strong>Petunjuk Pengerjaan Ujian:</strong></p>` +
			`<ol>` +
			`<li>Pastikan paket soal dan gambar selesai diunduh sebelum menekan <em>Mulai Ujian</em>.</li>` +
			`<li>Jawaban tersimpan otomatis ke server; jangan berpindah perangkat tanpa izin proktor.</li>` +
			`<li>Sisa waktu dihitung oleh server dan ujian akan terkumpul otomatis saat waktu habis.</li>` +
			`</ol>`,
	)
	res, err := tx.Exec(
		`INSERT INTO exams (judul, durasi_menit, mulai, selesai, token, token_active, aturan, settings_json) VALUES (?, ?, ?, ?, ?, 1, ?, ?)`,
		"Ujian Simulasi CAT Sekolah",
		*durasi,
		now-3600,
		now+86400,
		examToken,
		aturanHTML,
		`{"acak_soal":true}`,
	)
	if err != nil {
		_ = tx.Rollback()
		fmt.Fprintf(os.Stderr, "insert exam: %v\n", err)
		os.Exit(1)
	}
	examID, err := res.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		fmt.Fprintf(os.Stderr, "exam last insert id: %v\n", err)
		os.Exit(1)
	}

	// Seed mixed questions: pilihan_ganda (A-E) + esai, some with group_id and dummy .webp media (100-200 KB)
	qStmt, err := tx.Prepare(
		`INSERT INTO questions (exam_id, tipe, isi, opsi_json, kunci, poin, group_id, media, metadata_json) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		_ = tx.Rollback()
		fmt.Fprintf(os.Stderr, "prepare question insert: %v\n", err)
		os.Exit(1)
	}

	keys := []string{"A", "B", "C", "D", "E"}
	essays := *numEssays
	if essays < 0 {
		essays = 0
	}
	if essays > *numQuestions {
		essays = *numQuestions
	}
	pgCount := *numQuestions - essays
	poinPerSoal := 100.0 / float64(*numQuestions)
	mediaCount := 0

	for i := 1; i <= *numQuestions; i++ {
		var groupID sql.NullString
		switch {
		case i >= 5 && i <= 8 && i <= pgCount:
			groupID = sql.NullString{String: "wacana-1", Valid: true}
		case i >= 15 && i <= 17 && i <= pgCount:
			groupID = sql.NullString{String: "wacana-2", Valid: true}
		case i >= 28 && i <= 31 && i <= pgCount:
			groupID = sql.NullString{String: "wacana-3", Valid: true}
		}

		mediaName := ""
		if i%4 == 0 {
			mediaName = fmt.Sprintf("soal-%02d.webp", i)
			sizeKB := 100 + (i*13)%101 // 100..200 KB
			if err := writeDummyWebP(filepath.Join(*mediaDir, mediaName), sizeKB*1024); err != nil {
				_ = qStmt.Close()
				_ = tx.Rollback()
				fmt.Fprintf(os.Stderr, "write media %s: %v\n", mediaName, err)
				os.Exit(1)
			}
			mediaCount++
		}

		if i > pgCount {
			// Soal esai
			isi := exam.SanitizeQuestionHTML(fmt.Sprintf(
				`<p><strong>Soal esai nomor %d:</strong> Jelaskan secara ringkas dan jelas konsep utama dari materi pada bab terkait, sertakan rumus \(F = m \cdot a\) bila relevan.</p>`, i,
			))
			kunciRubrik := fmt.Sprintf("RUBRIK_RAHASIA_ESAI_%d: harus memuat definisi dan contoh.", i)
			if _, err := qStmt.Exec(examID, store.QuestionTypeEsai, isi, "[]", kunciRubrik, poinPerSoal, groupID, mediaName, `{}`); err != nil {
				_ = qStmt.Close()
				_ = tx.Rollback()
				fmt.Fprintf(os.Stderr, "insert essay question %d: %v\n", i, err)
				os.Exit(1)
			}
			continue
		}

		var rawIsi string
		opsi := make([]optionItem, 5)
		for idx, k := range keys {
			opsi[idx] = optionItem{
				Kode: k,
				Teks: fmt.Sprintf("<p>Pilihan <strong>%s</strong> untuk soal %d</p>", k, i),
			}
		}

		switch i {
		case 1:
			// Rich HTML table + subscript/superscript
			rawIsi = `<p>Perhatikan tabel hasil pengukuran reaksi <strong>H<sub>2</sub>O</strong> dan <strong>CO<sub>2</sub></strong> berikut:</p>` +
				`<table><thead><tr><th>Sampel</th><th>Suhu (&deg;C)</th><th>Laju (x<sup>2</sup>)</th></tr></thead>` +
				`<tbody><tr><td>A</td><td>25</td><td>4</td></tr><tr><td>B</td><td>35</td><td>9</td></tr></tbody></table>` +
				`<p>Berdasarkan tabel di atas, manakah kesimpulan yang paling tepat?</p>`
		case 2:
			// TeX inline and display formulas
			rawIsi = `<p>Diketahui energi relativistik \(E = mc^2\) dan fungsi kurva berikut:</p>` +
				`<p>\[\int_0^1 x^2\,dx = \frac{1}{3}\]</p>` +
				`<p>Jika \(x = 3\), hitunglah nilai dari \(2x^2 + 1\).</p>`
			opsi[0].Teks = `<p>Nilai \(19\) (paling tepat)</p>`
			opsi[1].Teks = `<p>Nilai \(17\)</p>`
		case 3:
			// Inline image in body + images inside options
			inlineImg := "inline-03.webp"
			opsiImgA := "opsi-03a.webp"
			opsiImgB := "opsi-03b.webp"
			for _, img := range []struct {
				name string
				kb   int
			}{{inlineImg, 64}, {opsiImgA, 48}, {opsiImgB, 48}} {
				if err := writeDummyWebP(filepath.Join(*mediaDir, img.name), img.kb*1024); err != nil {
					_ = qStmt.Close()
					_ = tx.Rollback()
					fmt.Fprintf(os.Stderr, "write media %s: %v\n", img.name, err)
					os.Exit(1)
				}
				mediaCount++
			}
			rawIsi = `<p>Perhatikan gambar diagram berikut sebelum memilih grafik yang sesuai:</p>` +
				`<p><img src="/media/inline-03.webp" alt="Diagram soal 3" width="320" height="180"></p>`
			opsi[0].Teks = `<p>Grafik A <br><img src="/media/opsi-03a.webp" alt="Grafik pilihan A" width="180" height="120"></p>`
			opsi[1].Teks = `<p>Grafik B <br><img src="/media/opsi-03b.webp" alt="Grafik pilihan B" width="180" height="120"></p>`
		default:
			rawIsi = fmt.Sprintf("<p>Pertanyaan nomor %d: Perhatikan informasi berikut dan pilihlah jawaban yang paling tepat.</p>", i)
			if groupID.Valid {
				rawIsi = fmt.Sprintf("<p><strong>[Kelompok %s]</strong> Pertanyaan nomor %d: Perhatikan wacana dan pilihlah jawaban yang paling tepat.</p>", groupID.String, i)
			}
		}

		isi := exam.SanitizeQuestionHTML(rawIsi)
		opsiBytes, _ := json.Marshal(opsi)
		cleanOpsi, err := exam.SanitizeOptionsJSON(string(opsiBytes))
		if err != nil {
			_ = qStmt.Close()
			_ = tx.Rollback()
			fmt.Fprintf(os.Stderr, "sanitize options %d: %v\n", i, err)
			os.Exit(1)
		}
		kunci := keys[(i-1)%len(keys)]

		if _, err := qStmt.Exec(examID, store.QuestionTypePG, isi, cleanOpsi, kunci, poinPerSoal, groupID, mediaName, `{}`); err != nil {
			_ = qStmt.Close()
			_ = tx.Rollback()
			fmt.Fprintf(os.Stderr, "insert question %d: %v\n", i, err)
			os.Exit(1)
		}
	}
	_ = qStmt.Close()

	if err := tx.Commit(); err != nil {
		fmt.Fprintf(os.Stderr, "commit tx: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Seed selesai dalam %s\n", time.Since(start).Round(time.Millisecond))
	fmt.Printf("Database     : %s\n", *dbPath)
	fmt.Printf("Media folder : %s (%d file .webp, 100-200 KB)\n", *mediaDir, mediaCount)
	fmt.Printf("Kartu ujian  : %s (%d murid: NIS0001 .. NIS%04d)\n", *csvPath, *numStudents, *numStudents)
	fmt.Printf("Exam ID      : %d (%d PG + %d esai = %d soal, durasi %d menit)\n", examID, pgCount, essays, *numQuestions, *durasi)
	fmt.Printf("TOKEN UJIAN  : %s\n", examToken)
	if *devMode {
		fmt.Printf("PERINGATAN (-dev): Akun dev dibuat -> admin/admin123, guru1/guru123 (JANGAN pakai di produksi!)\n")
	} else if adminPassGenerated {
		fmt.Printf("ADMIN LOGIN  : nis=admin password=%s (CATAT SEKARANG, hanya dicetak sekali!)\n", adminPassword)
	} else {
		fmt.Printf("ADMIN LOGIN  : nis=admin (menggunakan password dari flag -admin-password)\n")
	}
}

func writeDummyWebP(path string, sizeBytes int) error {
	buf := make([]byte, sizeBytes)
	copy(buf[0:4], "RIFF")
	copy(buf[8:12], "WEBP")
	if _, err := rand.Read(buf[12:]); err != nil {
		return err
	}
	return os.WriteFile(path, buf, 0o644)
}
