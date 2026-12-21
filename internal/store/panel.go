package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrConflict     = errors.New("conflict or duplicate resource")
	ErrHasSessions  = errors.New("exam already has student sessions")
	ErrInvalidInput = errors.New("invalid input")
)

type OverviewStats struct {
	Students             int64 `json:"students"`
	Staff                int64 `json:"staff"`
	Exams                int64 `json:"exams"`
	WaitingSessions      int64 `json:"waiting_sessions"`
	RunningSessions      int64 `json:"running_sessions"`
	FinishedSessions     int64 `json:"finished_sessions"`
	NeedsGradingSessions int64 `json:"needs_grading_sessions"`
}

func (s *Store) GetOverviewStats(ctx context.Context) (*OverviewStats, error) {
	var st OverviewStats
	_ = s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'murid'`).Scan(&st.Students)
	_ = s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role != 'murid'`).Scan(&st.Staff)
	_ = s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM exams`).Scan(&st.Exams)
	_ = s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM exam_sessions WHERE status = 'menunggu_siap'`).Scan(&st.WaitingSessions)
	_ = s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM exam_sessions WHERE status = 'berjalan'`).Scan(&st.RunningSessions)
	_ = s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM exam_sessions WHERE status = 'selesai'`).Scan(&st.FinishedSessions)
	_ = s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM exam_sessions WHERE status = 'menunggu_koreksi'`).Scan(&st.NeedsGradingSessions)
	return &st, nil
}

// --- Users (Students & Staff) ---

func (s *Store) ListUsers(ctx context.Context, roleFilter, query string) ([]User, error) {
	var where []string
	var args []any

	switch strings.ToLower(strings.TrimSpace(roleFilter)) {
	case "murid":
		where = append(where, "role = 'murid'")
	case "staff":
		where = append(where, "role IN ('admin', 'guru', 'proktor')")
	case "admin", "guru", "proktor":
		where = append(where, "role = ?")
		args = append(args, strings.ToLower(strings.TrimSpace(roleFilter)))
	}

	if q := strings.TrimSpace(query); q != "" {
		like := "%" + q + "%"
		where = append(where, "(nis LIKE ? OR nama LIKE ? OR kelas LIKE ?)")
		args = append(args, like, like, like)
	}

	sqlStr := `SELECT id, nis, nama, role, kelas, sesi, password_hash, pin_hmac FROM users`
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY CASE WHEN role = 'murid' THEN 1 ELSE 0 END ASC, nis ASC"

	rows, err := s.readDB.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]User, 0)
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.NIS, &u.Nama, &u.Role, &u.Kelas, &u.Sesi, &u.PasswordHash, &u.PinHMAC); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) CreateStudent(ctx context.Context, nis, nama, kelas string, sesi int, pinHMAC string) (*User, error) {
	nis = strings.TrimSpace(nis)
	nama = strings.TrimSpace(nama)
	kelas = strings.TrimSpace(kelas)
	if sesi < 0 {
		sesi = 0
	}
	if nis == "" || nama == "" || pinHMAC == "" {
		return nil, ErrInvalidInput
	}
	var created User
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE nis = ?`, nis).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			return OpError{Err: ErrConflict}
		}
		res, err := tx.Exec(
			`INSERT INTO users (nis, nama, role, kelas, sesi, password_hash, pin_hmac) VALUES (?, ?, 'murid', ?, ?, NULL, ?)`,
			nis, nama, kelas, sesi, pinHMAC,
		)
		if err != nil {
			return err
		}
		id, _ := res.LastInsertId()
		created = User{ID: id, NIS: nis, Nama: nama, Role: "murid", Kelas: kelas, Sesi: sesi}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &created, nil
}

func (s *Store) CreateStaff(ctx context.Context, nis, nama, role, passwordHash string) (*User, error) {
	nis = strings.TrimSpace(nis)
	nama = strings.TrimSpace(nama)
	role = strings.ToLower(strings.TrimSpace(role))
	if nis == "" || nama == "" || passwordHash == "" || (role != "admin" && role != "guru" && role != "proktor") {
		return nil, ErrInvalidInput
	}
	var created User
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE nis = ?`, nis).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			return OpError{Err: ErrConflict}
		}
		res, err := tx.Exec(
			`INSERT INTO users (nis, nama, role, password_hash, pin_hmac) VALUES (?, ?, ?, ?, NULL)`,
			nis, nama, role, passwordHash,
		)
		if err != nil {
			return err
		}
		id, _ := res.LastInsertId()
		created = User{ID: id, NIS: nis, Nama: nama, Role: role}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &created, nil
}

type StudentImportRow struct {
	NIS     string
	Nama    string
	Kelas   string
	Sesi    int
	PinHMAC string
	RawPIN  string
}

type ImportedStudent struct {
	ID    int64  `json:"id"`
	NIS   string `json:"nis"`
	Nama  string `json:"nama"`
	Kelas string `json:"kelas"`
	Sesi  int    `json:"sesi"`
	PIN   string `json:"pin"`
}

func (s *Store) ImportStudents(ctx context.Context, items []StudentImportRow) (created []ImportedStudent, skipped []string, err error) {
	created = make([]ImportedStudent, 0, len(items))
	skipped = make([]string, 0)
	err = s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		for _, item := range items {
			nis := strings.TrimSpace(item.NIS)
			nama := strings.TrimSpace(item.Nama)
			kelas := strings.TrimSpace(item.Kelas)
			sesi := item.Sesi
			if sesi < 0 {
				sesi = 0
			}
			if nis == "" || nama == "" {
				continue
			}
			var exists int
			if qErr := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE nis = ?`, nis).Scan(&exists); qErr != nil {
				return qErr
			}
			if exists > 0 {
				skipped = append(skipped, nis)
				continue
			}
			res, execErr := tx.Exec(
				`INSERT INTO users (nis, nama, role, kelas, sesi, password_hash, pin_hmac) VALUES (?, ?, 'murid', ?, ?, NULL, ?)`,
				nis, nama, kelas, sesi, item.PinHMAC,
			)
			if execErr != nil {
				return execErr
			}
			id, _ := res.LastInsertId()
			created = append(created, ImportedStudent{
				ID:    id,
				NIS:   nis,
				Nama:  nama,
				Kelas: kelas,
				Sesi:  sesi,
				PIN:   item.RawPIN,
			})
		}
		return nil
	})
	return created, skipped, err
}

func (s *Store) UpdateStudentPinHMAC(ctx context.Context, userID int64, pinHMAC string) (*User, error) {
	var updated User
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRow(`SELECT id, nis, nama, role, kelas, sesi FROM users WHERE id = ? AND role = 'murid'`, userID).
			Scan(&updated.ID, &updated.NIS, &updated.Nama, &updated.Role, &updated.Kelas, &updated.Sesi)
		if errors.Is(err, sql.ErrNoRows) {
			return OpError{Err: ErrNotFound}
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE users SET pin_hmac = ? WHERE id = ?`, pinHMAC, userID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// UpdateStudentMeta updates a student's nama (if non-empty), kelas, and sesi.
func (s *Store) UpdateStudentMeta(ctx context.Context, userID int64, nama, kelas string, sesi int) (*User, error) {
	if sesi < 0 {
		sesi = 0
	}
	nama = strings.TrimSpace(nama)
	kelas = strings.TrimSpace(kelas)
	var updated User
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRow(`SELECT id, nis, nama, role, kelas, sesi FROM users WHERE id = ? AND role = 'murid'`, userID).
			Scan(&updated.ID, &updated.NIS, &updated.Nama, &updated.Role, &updated.Kelas, &updated.Sesi)
		if errors.Is(err, sql.ErrNoRows) {
			return OpError{Err: ErrNotFound}
		}
		if err != nil {
			return err
		}
		if nama != "" {
			updated.Nama = nama
		}
		updated.Kelas = kelas
		updated.Sesi = sesi
		_, err = tx.Exec(`UPDATE users SET nama = ?, kelas = ?, sesi = ? WHERE id = ?`, updated.Nama, updated.Kelas, updated.Sesi, userID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// BulkAssignStudentShifts either auto-splits students evenly across numShifts (1..numShifts)
// when numShifts > 0, or assigns explicitSesi (0 = bebas, >=1 = Sesi N) to the given userIDs (or all students if empty).
func (s *Store) BulkAssignStudentShifts(ctx context.Context, userIDs []int64, numShifts int, explicitSesi int) (int, error) {
	if numShifts < 0 || numShifts > 20 || explicitSesi < 0 || explicitSesi > 20 {
		return 0, ErrInvalidInput
	}
	updatedCount := 0
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var ids []int64
		if len(userIDs) > 0 {
			ids = userIDs
		} else {
			rows, qErr := tx.Query(`SELECT id FROM users WHERE role = 'murid' ORDER BY nis ASC, id ASC`)
			if qErr != nil {
				return qErr
			}
			for rows.Next() {
				var id int64
				if sErr := rows.Scan(&id); sErr != nil {
					rows.Close()
					return sErr
				}
				ids = append(ids, id)
			}
			rows.Close()
			if rErr := rows.Err(); rErr != nil {
				return rErr
			}
		}
		if len(ids) == 0 {
			return nil
		}
		if numShifts > 0 {
			// Contiguous even chunks: e.g. 100 students / 2 -> 1..50 = Sesi 1, 51..100 = Sesi 2
			total := len(ids)
			for idx, id := range ids {
				sesi := (idx*numShifts)/total + 1
				if sesi > numShifts {
					sesi = numShifts
				}
				res, eErr := tx.Exec(`UPDATE users SET sesi = ? WHERE id = ? AND role = 'murid'`, sesi, id)
				if eErr != nil {
					return eErr
				}
				n, _ := res.RowsAffected()
				updatedCount += int(n)
			}
			return nil
		}
		for _, id := range ids {
			res, eErr := tx.Exec(`UPDATE users SET sesi = ? WHERE id = ? AND role = 'murid'`, explicitSesi, id)
			if eErr != nil {
				return eErr
			}
			n, _ := res.RowsAffected()
			updatedCount += int(n)
		}
		return nil
	})
	return updatedCount, err
}

func (s *Store) DeleteUser(ctx context.Context, userID int64) error {
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`DELETE FROM users WHERE id = ?`, userID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return OpError{Err: ErrNotFound}
		}
		return nil
	})
	if err == nil && s.lastSeen != nil {
		s.lastSeen.DeleteUser(userID)
	}
	return err
}

// DeleteAllStudents removes all student ('murid') accounts and cascades their sessions/answers/violations.
// Staff accounts (admin, guru, proktor) are strictly preserved.
func (s *Store) DeleteAllStudents(ctx context.Context) (int64, error) {
	var deleted int64
	var deletedIDs []int64
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		rows, qErr := tx.Query(`SELECT id FROM users WHERE role = 'murid'`)
		if qErr != nil {
			return qErr
		}
		for rows.Next() {
			var id int64
			if sErr := rows.Scan(&id); sErr != nil {
				rows.Close()
				return sErr
			}
			deletedIDs = append(deletedIDs, id)
		}
		rows.Close()
		if rErr := rows.Err(); rErr != nil {
			return rErr
		}
		res, delErr := tx.Exec(`DELETE FROM users WHERE role = 'murid'`)
		if delErr != nil {
			return delErr
		}
		deleted, _ = res.RowsAffected()
		return nil
	})
	if err == nil && s.lastSeen != nil {
		for _, id := range deletedIDs {
			s.lastSeen.DeleteUser(id)
		}
	}
	return deleted, err
}

// --- Exams (Panel CRUD) ---

type PanelExamSummary struct {
	ID                   int64           `json:"id"`
	Judul                string          `json:"judul"`
	DurasiMenit          int             `json:"durasi_menit"`
	Mulai                int64           `json:"mulai"`
	Selesai              int64           `json:"selesai"`
	Token                string          `json:"token"`
	TokenActive          bool            `json:"token_active"`
	TokenExpiresAt       int64           `json:"token_expires_at"`
	Aturan               string          `json:"aturan"`
	AntiCheat            AntiCheatConfig `json:"anti_cheat"`
	Shifts               []ExamShift     `json:"shifts"`
	QuestionCount        int64           `json:"question_count"`
	EssayCount           int64           `json:"essay_count"`
	WaitingSessions      int64           `json:"waiting_sessions"`
	RunningSessions      int64           `json:"running_sessions"`
	FinishedSessions     int64           `json:"finished_sessions"`
	NeedsGradingSessions int64           `json:"needs_grading_sessions"`
}

func (s *Store) ListPanelExams(ctx context.Context) ([]PanelExamSummary, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT e.id, e.judul, e.durasi_menit, e.mulai, e.selesai, e.token, e.token_active, e.aturan, e.settings_json,
		       (SELECT COUNT(*) FROM questions q WHERE q.exam_id = e.id) AS q_cnt,
		       (SELECT COUNT(*) FROM questions q WHERE q.exam_id = e.id AND q.tipe = 'esai') AS e_cnt,
		       (SELECT COUNT(*) FROM exam_sessions s WHERE s.exam_id = e.id AND s.status = 'menunggu_siap') AS w_cnt,
		       (SELECT COUNT(*) FROM exam_sessions s WHERE s.exam_id = e.id AND s.status = 'berjalan') AS r_cnt,
		       (SELECT COUNT(*) FROM exam_sessions s WHERE s.exam_id = e.id AND s.status = 'selesai') AS f_cnt,
		       (SELECT COUNT(*) FROM exam_sessions s WHERE s.exam_id = e.id AND s.status = 'menunggu_koreksi') AS g_cnt
		FROM exams e
		ORDER BY e.id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PanelExamSummary, 0)
	for rows.Next() {
		var item PanelExamSummary
		var tokActive int
		var settingsJSON string
		if err := rows.Scan(
			&item.ID, &item.Judul, &item.DurasiMenit, &item.Mulai, &item.Selesai,
			&item.Token, &tokActive, &item.Aturan, &settingsJSON,
			&item.QuestionCount, &item.EssayCount,
			&item.WaitingSessions, &item.RunningSessions, &item.FinishedSessions, &item.NeedsGradingSessions,
		); err != nil {
			return nil, err
		}
		item.TokenActive = tokActive != 0
		item.TokenExpiresAt = ParseTokenExpiresAt(settingsJSON)
		item.AntiCheat = ParseAntiCheatConfig(settingsJSON)
		item.Shifts = ParseExamShifts(settingsJSON)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) CreateExam(ctx context.Context, ex Exam) (*Exam, error) {
	ex.Judul = strings.TrimSpace(ex.Judul)
	ex.Token = strings.ToUpper(strings.TrimSpace(ex.Token))
	if ex.Judul == "" || ex.DurasiMenit <= 0 || ex.Token == "" || ex.Selesai <= ex.Mulai {
		return nil, ErrInvalidInput
	}
	if strings.TrimSpace(ex.SettingsJSON) == "" {
		ex.SettingsJSON = `{"acak_soal":true}`
	}
	tokInt := 0
	if ex.TokenActive {
		tokInt = 1
	}
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(
			`INSERT INTO exams (judul, durasi_menit, mulai, selesai, token, token_active, aturan, settings_json)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			ex.Judul, ex.DurasiMenit, ex.Mulai, ex.Selesai, ex.Token, tokInt, ex.Aturan, ex.SettingsJSON,
		)
		if err != nil {
			return err
		}
		ex.ID, _ = res.LastInsertId()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &ex, nil
}

func (s *Store) UpdateExam(ctx context.Context, ex Exam) (*Exam, error) {
	ex.Judul = strings.TrimSpace(ex.Judul)
	ex.Token = strings.ToUpper(strings.TrimSpace(ex.Token))
	if ex.ID <= 0 || ex.Judul == "" || ex.DurasiMenit <= 0 || ex.Selesai <= ex.Mulai {
		return nil, ErrInvalidInput
	}
	tokInt := 0
	if ex.TokenActive {
		tokInt = 1
	}
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var curToken, curSettings string
		qErr := tx.QueryRow(`SELECT token, settings_json FROM exams WHERE id = ?`, ex.ID).Scan(&curToken, &curSettings)
		if errors.Is(qErr, sql.ErrNoRows) {
			return OpError{Err: ErrNotFound}
		}
		if qErr != nil {
			return qErr
		}
		if ex.Token == "" {
			ex.Token = curToken
		}
		if strings.TrimSpace(ex.SettingsJSON) == "" {
			ex.SettingsJSON = curSettings
		}
		_, err := tx.Exec(
			`UPDATE exams SET judul = ?, durasi_menit = ?, mulai = ?, selesai = ?, token = ?, token_active = ?, aturan = ?, settings_json = ? WHERE id = ?`,
			ex.Judul, ex.DurasiMenit, ex.Mulai, ex.Selesai, ex.Token, tokInt, ex.Aturan, ex.SettingsJSON, ex.ID,
		)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &ex, nil
}

func (s *Store) DeleteExam(ctx context.Context, examID int64, force bool) error {
	return s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM exams WHERE id = ?`, examID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return OpError{Err: ErrNotFound}
		}
		if !force {
			var sessCount int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM exam_sessions WHERE exam_id = ?`, examID).Scan(&sessCount); err != nil {
				return err
			}
			if sessCount > 0 {
				return OpError{Err: ErrHasSessions}
			}
		}
		_, err := tx.Exec(`DELETE FROM exams WHERE id = ?`, examID)
		return err
	})
}

// --- Questions (Panel CRUD) ---

func (s *Store) CreateQuestion(ctx context.Context, q Question) (*Question, error) {
	if q.ExamID <= 0 || !ValidQuestionType(q.Tipe) || strings.TrimSpace(q.Isi) == "" || q.Poin < 0 {
		return nil, ErrInvalidInput
	}
	if q.Tipe == "pg" {
		q.Tipe = QuestionTypePG
	}
	if strings.TrimSpace(q.OpsiJSON) == "" {
		q.OpsiJSON = "[]"
	}
	if strings.TrimSpace(q.MetadataJSON) == "" {
		q.MetadataJSON = "{}"
	}
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var exCnt int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM exams WHERE id = ?`, q.ExamID).Scan(&exCnt); err != nil {
			return err
		}
		if exCnt == 0 {
			return OpError{Err: ErrNotFound}
		}
		res, err := tx.Exec(
			`INSERT INTO questions (exam_id, tipe, isi, opsi_json, kunci, poin, group_id, media, metadata_json)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			q.ExamID, q.Tipe, q.Isi, q.OpsiJSON, q.Kunci, q.Poin, q.GroupID, q.Media, q.MetadataJSON,
		)
		if err != nil {
			return err
		}
		q.ID, _ = res.LastInsertId()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &q, nil
}

func (s *Store) UpdateQuestion(ctx context.Context, q Question) (*Question, error) {
	if q.ID <= 0 || !ValidQuestionType(q.Tipe) || strings.TrimSpace(q.Isi) == "" || q.Poin < 0 {
		return nil, ErrInvalidInput
	}
	if q.Tipe == "pg" {
		q.Tipe = QuestionTypePG
	}
	if strings.TrimSpace(q.OpsiJSON) == "" {
		q.OpsiJSON = "[]"
	}
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRow(`SELECT exam_id FROM questions WHERE id = ?`, q.ID).Scan(&q.ExamID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return OpError{Err: ErrNotFound}
			}
			return err
		}
		_, err := tx.Exec(
			`UPDATE questions SET tipe = ?, isi = ?, opsi_json = ?, kunci = ?, poin = ?, group_id = ?, media = ? WHERE id = ?`,
			q.Tipe, q.Isi, q.OpsiJSON, q.Kunci, q.Poin, q.GroupID, q.Media, q.ID,
		)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &q, nil
}

func (s *Store) DeleteQuestion(ctx context.Context, questionID int64) (examID int64, err error) {
	err = s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		if qErr := tx.QueryRow(`SELECT exam_id FROM questions WHERE id = ?`, questionID).Scan(&examID); qErr != nil {
			if errors.Is(qErr, sql.ErrNoRows) {
				return OpError{Err: ErrNotFound}
			}
			return qErr
		}
		_, delErr := tx.Exec(`DELETE FROM questions WHERE id = ?`, questionID)
		return delErr
	})
	return examID, err
}

// --- Live Proctor Monitor ---

type MonitorRow struct {
	UserID           int64    `json:"user_id"`
	NIS              string   `json:"nis"`
	Nama             string   `json:"nama"`
	Kelas            string   `json:"kelas"`
	Sesi             int      `json:"sesi"`
	SessionID        *int64   `json:"session_id,omitempty"`
	Status           string   `json:"status"` // belum_mulai | menunggu_siap | berjalan | selesai | menunggu_koreksi
	AnsweredCount    int      `json:"answered_count"`
	TotalQuestions   int      `json:"total_questions"`
	RemainingSeconds int64    `json:"remaining_seconds"`
	Skor             *float64 `json:"skor,omitempty"`
	HasActiveLogin   bool     `json:"has_active_login"`
	Online           bool     `json:"online"`
	DeviceID         string   `json:"device_id,omitempty"`
	LastSeen         int64    `json:"last_seen,omitempty"`
	ViolationCount   int      `json:"violation_count"`
	ActiveStrikes    int      `json:"active_strikes"`
	Locked           bool     `json:"locked"`
	LockedReason     string   `json:"locked_reason,omitempty"`
	LastViolationAt  int64    `json:"last_violation_at,omitempty"`
}

func (s *Store) ListExamMonitor(ctx context.Context, examID, activeWindowSec, nowUnix int64) ([]MonitorRow, error) {
	var totalQ int
	if err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM questions WHERE exam_id = ?`, examID).Scan(&totalQ); err != nil {
		return nil, err
	}

	rows, err := s.readDB.QueryContext(ctx, `
		SELECT u.id, u.nis, u.nama, u.kelas, u.sesi,
		       es.id, es.status, es.deadline_at, es.skor,
		       COALESCE(es.violation_count, 0), COALESCE(es.locked_reason, ''),
		       COALESCE((SELECT COUNT(*) FROM answers a WHERE a.session_id = es.id AND TRIM(a.jawaban) != ''), 0) AS ans_cnt,
		       COALESCE((SELECT COUNT(*) FROM session_violations v WHERE v.session_id = es.id), 0) AS vio_cnt,
		       COALESCE((SELECT MAX(v.created_at) FROM session_violations v WHERE v.session_id = es.id), 0) AS last_vio_at,
		       au.token_hash, au.device_id, au.last_seen
		FROM users u
		LEFT JOIN exam_sessions es ON es.user_id = u.id AND es.exam_id = ?
		LEFT JOIN auth_sessions au ON au.token_hash = (
			SELECT a2.token_hash FROM auth_sessions a2
			WHERE a2.user_id = u.id AND a2.exam_id = ? AND a2.revoked_reason = ''
			ORDER BY a2.last_seen DESC LIMIT 1
		)
		WHERE u.role = 'murid'
		ORDER BY CASE WHEN COALESCE(es.locked_reason, '') != '' THEN 0 WHEN es.id IS NOT NULL OR au.token_hash IS NOT NULL THEN 1 ELSE 2 END ASC, u.sesi ASC, u.nis ASC
	`, examID, examID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]MonitorRow, 0)
	for rows.Next() {
		var (
			r          MonitorRow
			sessID     sql.NullInt64
			status     sql.NullString
			deadline   sql.NullInt64
			skor       sql.NullFloat64
			tokenHash  sql.NullString
			deviceID   sql.NullString
			dbLastSeen sql.NullInt64
		)
		if err := rows.Scan(
			&r.UserID, &r.NIS, &r.Nama, &r.Kelas, &r.Sesi,
			&sessID, &status, &deadline, &skor,
			&r.ActiveStrikes, &r.LockedReason,
			&r.AnsweredCount, &r.ViolationCount, &r.LastViolationAt,
			&tokenHash, &deviceID, &dbLastSeen,
		); err != nil {
			return nil, err
		}
		r.Locked = r.LockedReason != ""
		r.TotalQuestions = totalQ
		if sessID.Valid {
			v := sessID.Int64
			r.SessionID = &v
			r.Status = status.String
			if r.Status == StatusBerjalan && deadline.Valid {
				if rem := deadline.Int64 - nowUnix; rem > 0 {
					r.RemainingSeconds = rem
				}
			}
		} else {
			r.Status = "belum_mulai"
		}
		if skor.Valid {
			v := skor.Float64
			r.Skor = &v
		}
		if tokenHash.Valid && tokenHash.String != "" {
			r.HasActiveLogin = true
			r.DeviceID = deviceID.String
			eff := dbLastSeen.Int64
			if s.lastSeen != nil {
				eff = s.lastSeen.EffectiveLastSeen(r.UserID, tokenHash.String, dbLastSeen.Int64)
			}
			r.LastSeen = eff
			if activeWindowSec <= 0 {
				activeWindowSec = 90
			}
			r.Online = eff > 0 && (nowUnix-eff) <= activeWindowSec
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Anti-Cheat Violations & Session Unlock ---

type ViolationRecordResult struct {
	ViolationCount  int    `json:"violation_count"`  // active strikes since last unlock
	TotalViolations int    `json:"total_violations"` // total audit records for this session
	MaxViolations   int    `json:"max_violations"`
	Locked          bool   `json:"locked"`
	LockedReason    string `json:"locked_reason,omitempty"`
}

func (s *Store) RecordViolation(ctx context.Context, sessionID, userID int64, kind string, durationSec int, detail string, nowUnix int64) (*ViolationRecordResult, error) {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		kind = "tab_hidden"
	}
	if len(kind) > 40 {
		kind = kind[:40]
	}
	if durationSec < 0 {
		durationSec = 0
	}
	if len(detail) > 200 {
		detail = detail[:200]
	}

	var out ViolationRecordResult
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var ownerID, examID int64
		var status, lockedReason, settingsJSON string
		var strikes int
		qErr := tx.QueryRow(`
			SELECT es.user_id, es.exam_id, es.status, es.violation_count, es.locked_reason, e.settings_json
			FROM exam_sessions es
			JOIN exams e ON e.id = es.exam_id
			WHERE es.id = ?
		`, sessionID).Scan(&ownerID, &examID, &status, &strikes, &lockedReason, &settingsJSON)
		if errors.Is(qErr, sql.ErrNoRows) {
			return OpError{Err: ErrNotFound}
		}
		if qErr != nil {
			return qErr
		}
		if ownerID != userID {
			return OpError{Err: ErrForbidden}
		}
		if status != StatusBerjalan {
			out = ViolationRecordResult{
				ViolationCount: strikes,
				Locked:         lockedReason != "",
				LockedReason:   lockedReason,
			}
			return nil
		}

		cfg := ParseAntiCheatConfig(settingsJSON)
		out.MaxViolations = cfg.MaxViolations
		if !cfg.Enabled {
			out.ViolationCount = strikes
			out.Locked = lockedReason != ""
			out.LockedReason = lockedReason
			return nil
		}

		if _, execErr := tx.Exec(
			`INSERT INTO session_violations (session_id, user_id, exam_id, kind, duration_sec, detail, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			sessionID, userID, examID, kind, durationSec, detail, nowUnix,
		); execErr != nil {
			return execErr
		}

		strikes++
		if cfg.MaxViolations > 0 && strikes >= cfg.MaxViolations && lockedReason == "" {
			lockedReason = fmt.Sprintf("Terkunci otomatis setelah %d pelanggaran keluar layar", strikes)
		}

		if _, updErr := tx.Exec(
			`UPDATE exam_sessions SET violation_count = ?, locked_reason = ? WHERE id = ?`,
			strikes, lockedReason, sessionID,
		); updErr != nil {
			return updErr
		}

		var total int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM session_violations WHERE session_id = ?`, sessionID).Scan(&total)
		out.ViolationCount = strikes
		out.TotalViolations = total
		out.Locked = lockedReason != ""
		out.LockedReason = lockedReason
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UnlockSession clears the anti-cheat lock and resets active strikes to 0 while keeping permanent audit rows.
func (s *Store) UnlockSession(ctx context.Context, sessionID int64) error {
	return s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE exam_sessions SET locked_reason = '', violation_count = 0 WHERE id = ?`, sessionID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return OpError{Err: ErrNotFound}
		}
		return nil
	})
}

func (s *Store) ListSessionViolations(ctx context.Context, sessionID int64) ([]SessionViolation, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, session_id, user_id, exam_id, kind, duration_sec, detail, created_at
		FROM session_violations
		WHERE session_id = ?
		ORDER BY created_at DESC, id DESC
		LIMIT 100
	`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SessionViolation, 0)
	for rows.Next() {
		var v SessionViolation
		if err := rows.Scan(&v.ID, &v.SessionID, &v.UserID, &v.ExamID, &v.Kind, &v.DurationSec, &v.Detail, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// --- Manual Essay Grading & Results Export ---

type EssayGradeRow struct {
	SessionID      int64    `json:"session_id"`
	UserID         int64    `json:"user_id"`
	NIS            string   `json:"nis"`
	Nama           string   `json:"nama"`
	SessionStatus  string   `json:"session_status"`
	SessionSkor    float64  `json:"session_skor"`
	QuestionID     int64    `json:"question_id"`
	QuestionIsi    string   `json:"question_isi"`
	PoinMaks       float64  `json:"poin_maks"`
	RubrikKunci    string   `json:"rubrik_kunci"`
	Jawaban        string   `json:"jawaban"`
	NilaiManual    *float64 `json:"nilai_manual"`
	CatatanKoreksi string   `json:"catatan_koreksi"`
	KoreksiStatus  string   `json:"koreksi_status"`
}

func (s *Store) ListExamEssays(ctx context.Context, examID int64) ([]EssayGradeRow, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT es.id, u.id, u.nis, u.nama, es.status, COALESCE(es.skor, 0),
		       q.id, q.isi, q.poin, q.kunci,
		       COALESCE(a.jawaban, ''), a.nilai_manual, COALESCE(a.catatan_koreksi, ''),
		       COALESCE(NULLIF(a.koreksi_status, ''), 'menunggu')
		FROM exam_sessions es
		JOIN users u ON u.id = es.user_id
		JOIN questions q ON q.exam_id = es.exam_id AND q.tipe = 'esai'
		LEFT JOIN answers a ON a.session_id = es.id AND a.question_id = q.id
		WHERE es.exam_id = ? AND es.status IN ('menunggu_koreksi', 'selesai')
		ORDER BY CASE WHEN COALESCE(a.koreksi_status, 'menunggu') = 'selesai' THEN 1 ELSE 0 END ASC, u.nis ASC, q.id ASC
	`, examID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]EssayGradeRow, 0)
	for rows.Next() {
		var r EssayGradeRow
		var nilai sql.NullFloat64
		if err := rows.Scan(
			&r.SessionID, &r.UserID, &r.NIS, &r.Nama, &r.SessionStatus, &r.SessionSkor,
			&r.QuestionID, &r.QuestionIsi, &r.PoinMaks, &r.RubrikKunci,
			&r.Jawaban, &nilai, &r.CatatanKoreksi, &r.KoreksiStatus,
		); err != nil {
			return nil, err
		}
		if nilai.Valid {
			v := nilai.Float64
			r.NilaiManual = &v
		}
		if r.KoreksiStatus == KoreksiStatusOtomatis {
			r.KoreksiStatus = KoreksiStatusMenunggu
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GradeEssayAnswer saves a teacher's manual grade for an essay answer, recalculates the session's
// total score (auto-graded PG + manual essay points), and transitions status from
// 'menunggu_koreksi' to 'selesai' once all essay questions in the exam have been graded.
func (s *Store) GradeEssayAnswer(ctx context.Context, sessionID, questionID int64, nilai float64, catatan string, nowUnix int64) (totalSkor float64, nextStatus string, err error) {
	if nilai < 0 {
		return 0, "", ErrInvalidInput
	}
	catatan = strings.TrimSpace(catatan)
	err = s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var examID int64
		var curStatus string
		if qErr := tx.QueryRow(`SELECT exam_id, status FROM exam_sessions WHERE id = ?`, sessionID).
			Scan(&examID, &curStatus); qErr != nil {
			if errors.Is(qErr, sql.ErrNoRows) {
				return OpError{Err: ErrNotFound}
			}
			return qErr
		}
		if curStatus != StatusMenungguKoreksi && curStatus != StatusSelesai {
			return OpError{Err: ErrInvalidInput}
		}

		var tipe string
		var maxPoin float64
		if qErr := tx.QueryRow(`SELECT tipe, poin FROM questions WHERE id = ? AND exam_id = ?`, questionID, examID).
			Scan(&tipe, &maxPoin); qErr != nil {
			if errors.Is(qErr, sql.ErrNoRows) {
				return OpError{Err: ErrNotFound}
			}
			return qErr
		}
		if tipe != QuestionTypeEsai || nilai > maxPoin+0.0001 {
			return OpError{Err: fmt.Errorf("%w: nilai harus antara 0 dan %.2f", ErrInvalidInput, maxPoin)}
		}

		// Upsert answer row with manual grade (supports grading blank essays too)
		if _, execErr := tx.Exec(`
			INSERT INTO answers (session_id, question_id, jawaban, seq, updated_at, nilai_manual, catatan_koreksi, koreksi_status)
			VALUES (?, ?, '', 1, ?, ?, ?, 'selesai')
			ON CONFLICT(session_id, question_id) DO UPDATE SET
				nilai_manual = excluded.nilai_manual,
				catatan_koreksi = excluded.catatan_koreksi,
				koreksi_status = 'selesai'
		`, sessionID, questionID, nowUnix, nilai, catatan); execErr != nil {
			return execErr
		}

		// Recompute auto-graded PG score + manual essay scores
		var pgTotal, manualTotal float64
		if qErr := tx.QueryRow(`
			SELECT COALESCE(SUM(q.poin), 0)
			FROM answers a
			JOIN questions q ON q.id = a.question_id
			WHERE a.session_id = ? AND q.exam_id = ?
			  AND q.tipe IN ('pilihan_ganda', 'pg')
			  AND UPPER(TRIM(a.jawaban)) = UPPER(TRIM(q.kunci))
		`, sessionID, examID).Scan(&pgTotal); qErr != nil {
			return qErr
		}
		if qErr := tx.QueryRow(`
			SELECT COALESCE(SUM(COALESCE(a.nilai_manual, 0)), 0)
			FROM answers a
			JOIN questions q ON q.id = a.question_id
			WHERE a.session_id = ? AND q.exam_id = ? AND q.tipe = 'esai'
		`, sessionID, examID).Scan(&manualTotal); qErr != nil {
			return qErr
		}
		totalSkor = pgTotal + manualTotal

		// Check if any essay question in this exam is still ungraded for this session
		var ungraded int
		if qErr := tx.QueryRow(`
			SELECT COUNT(*)
			FROM questions q
			LEFT JOIN answers a ON a.session_id = ? AND a.question_id = q.id
			WHERE q.exam_id = ? AND q.tipe = 'esai'
			  AND COALESCE(a.koreksi_status, '') != 'selesai'
		`, sessionID, examID).Scan(&ungraded); qErr != nil {
			return qErr
		}

		nextStatus = StatusSelesai
		if ungraded > 0 {
			nextStatus = StatusMenungguKoreksi
		}

		_, updErr := tx.Exec(
			`UPDATE exam_sessions SET skor = ?, status = ? WHERE id = ?`,
			totalSkor, nextStatus, sessionID,
		)
		return updErr
	})
	return totalSkor, nextStatus, err
}

type ExamResultRow struct {
	SessionID      int64    `json:"session_id"`
	UserID         int64    `json:"user_id"`
	NIS            string   `json:"nis"`
	Nama           string   `json:"nama"`
	Kelas          string   `json:"kelas"`
	Sesi           int      `json:"sesi"`
	Status         string   `json:"status"`
	AnsweredCount  int      `json:"answered_count"`
	TotalQuestions int      `json:"total_questions"`
	Skor           *float64 `json:"skor"`
	StartedAt      *int64   `json:"started_at"`
	DeadlineAt     *int64   `json:"deadline_at"`
}

func (s *Store) ListExamResults(ctx context.Context, examID int64) ([]ExamResultRow, error) {
	var totalQ int
	if err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM questions WHERE exam_id = ?`, examID).Scan(&totalQ); err != nil {
		return nil, err
	}
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT es.id, u.id, u.nis, u.nama, u.kelas, u.sesi, es.status,
		       COALESCE((SELECT COUNT(*) FROM answers a WHERE a.session_id = es.id AND TRIM(a.jawaban) != ''), 0) AS ans_cnt,
		       es.skor, es.started_at, es.deadline_at
		FROM exam_sessions es
		JOIN users u ON u.id = es.user_id
		WHERE es.exam_id = ?
		ORDER BY u.sesi ASC, u.nis ASC
	`, examID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ExamResultRow, 0)
	for rows.Next() {
		var r ExamResultRow
		var skor sql.NullFloat64
		var started, deadline sql.NullInt64
		if err := rows.Scan(&r.SessionID, &r.UserID, &r.NIS, &r.Nama, &r.Kelas, &r.Sesi, &r.Status, &r.AnsweredCount, &skor, &started, &deadline); err != nil {
			return nil, err
		}
		r.TotalQuestions = totalQ
		if skor.Valid {
			v := skor.Float64
			r.Skor = &v
		}
		if started.Valid {
			v := started.Int64
			r.StartedAt = &v
		}
		if deadline.Valid {
			v := deadline.Int64
			r.DeadlineAt = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
