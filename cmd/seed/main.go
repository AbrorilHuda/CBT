package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cat-aida/internal/auth"
	"cat-aida/internal/store"
)

type optionItem struct {
	Kode string `json:"kode"`
	Teks string `json:"teks"`
}

func main() {
	dbPath := flag.String("db", "cat.db", "SQLite database path")
	mediaDir := flag.String("media", "media", "output directory for dummy .webp media files")
	numStudents := flag.Int("students", 1000, "number of students to seed")
	numQuestions := flag.Int("questions", 40, "number of multiple-choice questions")
	durasi := flag.Int("duration", 90, "exam duration in minutes")
	tokenFlag := flag.String("token", "", "optional exam token (default: random 6-char)")
	reset := flag.Bool("reset", true, "clear existing data before seeding")
	flag.Parse()

	start := time.Now()

	st, err := store.Open(store.Config{
		DBPath:   *dbPath,
		SyncMode: "normal",
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "open db: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	if err := os.MkdirAll(*mediaDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "create media dir: %v\n", err)
		os.Exit(1)
	}

	examToken := strings.ToUpper(strings.TrimSpace(*tokenFlag))
	if examToken == "" {
		examToken, err = randomToken(6)
		if err != nil {
			fmt.Fprintf(os.Stderr, "generate token: %v\n", err)
			os.Exit(1)
		}
	}

	adminHash, err := auth.HashPassword("admin123")
	if err != nil {
		fmt.Fprintf(os.Stderr, "hash admin password: %v\n", err)
		os.Exit(1)
	}
	guruHash, err := auth.HashPassword("guru123")
	if err != nil {
		fmt.Fprintf(os.Stderr, "hash guru password: %v\n", err)
		os.Exit(1)
	}

	db := st.WriteDB()
	tx, err := db.Begin()
	if err != nil {
		fmt.Fprintf(os.Stderr, "begin tx: %v\n", err)
		os.Exit(1)
	}

	if *reset {
		tables := []string{"answers", "exam_sessions", "auth_sessions", "questions", "exams", "users"}
		for _, t := range tables {
			if _, err := tx.Exec("DELETE FROM " + t); err != nil {
				_ = tx.Rollback()
				fmt.Fprintf(os.Stderr, "clear %s: %v\n", t, err)
				os.Exit(1)
			}
		}
		_, _ = tx.Exec("DELETE FROM sqlite_sequence")
	}

	// Seed admin and guru
	if _, err := tx.Exec(
		`INSERT INTO users (nis, nama, role, password_hash) VALUES (?, ?, 'admin', ?)`,
		"admin", "Administrator", adminHash,
	); err != nil {
		_ = tx.Rollback()
		fmt.Fprintf(os.Stderr, "insert admin: %v\n", err)
		os.Exit(1)
	}
	if _, err := tx.Exec(
		`INSERT INTO users (nis, nama, role, password_hash) VALUES (?, ?, 'guru', ?)`,
		"guru1", "Guru Pengawas", guruHash,
	); err != nil {
		_ = tx.Rollback()
		fmt.Fprintf(os.Stderr, "insert guru: %v\n", err)
		os.Exit(1)
	}

	// Seed N students in a single prepared statement
	userStmt, err := tx.Prepare(`INSERT INTO users (nis, nama, role, password_hash) VALUES (?, ?, 'murid', NULL)`)
	if err != nil {
		_ = tx.Rollback()
		fmt.Fprintf(os.Stderr, "prepare user insert: %v\n", err)
		os.Exit(1)
	}
	for i := 1; i <= *numStudents; i++ {
		nis := fmt.Sprintf("NIS%04d", i)
		nama := fmt.Sprintf("Siswa Uji %04d", i)
		if _, err := userStmt.Exec(nis, nama); err != nil {
			_ = userStmt.Close()
			_ = tx.Rollback()
			fmt.Fprintf(os.Stderr, "insert student %s: %v\n", nis, err)
			os.Exit(1)
		}
	}
	_ = userStmt.Close()

	// Seed 1 exam active for 24 hours
	now := time.Now().Unix()
	res, err := tx.Exec(
		`INSERT INTO exams (judul, durasi_menit, mulai, selesai, token, settings_json) VALUES (?, ?, ?, ?, ?, ?)`,
		"Ujian Simulasi CAT Sekolah",
		*durasi,
		now-3600,
		now+86400,
		examToken,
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

	// Seed questions (40 PG A-E), some with group_id and some with dummy .webp media (100-200 KB)
	qStmt, err := tx.Prepare(
		`INSERT INTO questions (exam_id, tipe, isi, opsi_json, kunci, poin, group_id, media) VALUES (?, 'pg', ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		_ = tx.Rollback()
		fmt.Fprintf(os.Stderr, "prepare question insert: %v\n", err)
		os.Exit(1)
	}

	keys := []string{"A", "B", "C", "D", "E"}
	poinPerSoal := 100.0 / float64(*numQuestions)
	mediaCount := 0

	for i := 1; i <= *numQuestions; i++ {
		var groupID sql.NullString
		switch {
		case i >= 5 && i <= 8:
			groupID = sql.NullString{String: "wacana-1", Valid: true}
		case i >= 15 && i <= 17:
			groupID = sql.NullString{String: "wacana-2", Valid: true}
		case i >= 28 && i <= 31:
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

		isi := fmt.Sprintf("Pertanyaan nomor %d: Perhatikan informasi berikut dan pilihlah jawaban yang paling tepat.", i)
		if groupID.Valid {
			isi = fmt.Sprintf("[Kelompok %s] %s", groupID.String, isi)
		}

		opsi := make([]optionItem, 5)
		for idx, k := range keys {
			opsi[idx] = optionItem{
				Kode: k,
				Teks: fmt.Sprintf("Pilihan %s untuk soal %d", k, i),
			}
		}
		opsiBytes, _ := json.Marshal(opsi)
		kunci := keys[(i-1)%len(keys)]

		if _, err := qStmt.Exec(examID, isi, string(opsiBytes), kunci, poinPerSoal, groupID, mediaName); err != nil {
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
	fmt.Printf("Murid        : %d (NIS0001 .. NIS%04d)\n", *numStudents, *numStudents)
	fmt.Printf("Admin/Guru   : admin/admin123, guru1/guru123\n")
	fmt.Printf("Exam ID      : %d (%d soal, durasi %d menit)\n", examID, *numQuestions, *durasi)
	fmt.Printf("TOKEN UJIAN  : %s\n", examToken)
}

func randomToken(length int) (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	var sb strings.Builder
	sb.Grow(length)
	max := big.NewInt(int64(len(alphabet)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		sb.WriteByte(alphabet[n.Int64()])
	}
	return sb.String(), nil
}

func writeDummyWebP(path string, sizeBytes int) error {
	buf := make([]byte, sizeBytes)
	// Minimal RIFF/WEBP header followed by random payload for realistic bandwidth testing.
	copy(buf[0:4], "RIFF")
	copy(buf[8:12], "WEBP")
	if _, err := rand.Read(buf[12:]); err != nil {
		return err
	}
	return os.WriteFile(path, buf, 0o644)
}
