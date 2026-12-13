package store

import "database/sql"

type User struct {
	ID           int64          `json:"id"`
	NIS          string         `json:"nis"`
	Nama         string         `json:"nama"`
	Role         string         `json:"role"`
	PasswordHash sql.NullString `json:"-"`
	PinHMAC      sql.NullString `json:"-"`
}

type Exam struct {
	ID           int64  `json:"id"`
	Judul        string `json:"judul"`
	DurasiMenit  int    `json:"durasi_menit"`
	Mulai        int64  `json:"mulai"`
	Selesai      int64  `json:"selesai"`
	Token        string `json:"-"`
	TokenActive  bool   `json:"token_active"`
	SettingsJSON string `json:"settings_json"`
}

type Question struct {
	ID       int64          `json:"id"`
	ExamID   int64          `json:"exam_id"`
	Tipe     string         `json:"tipe"`
	Isi      string         `json:"isi"`
	OpsiJSON string         `json:"opsi_json"`
	Kunci    string         `json:"-"` // Never serialize to JSON
	Poin     float64        `json:"poin"`
	GroupID  sql.NullString `json:"group_id"`
	Media    string         `json:"media"`
}

type ExamSession struct {
	ID             int64           `json:"id"`
	ExamID         int64           `json:"exam_id"`
	UserID         int64           `json:"user_id"`
	StartedAt      int64           `json:"started_at"`
	DeadlineAt     int64           `json:"deadline_at"`
	UrutanSoalJSON string          `json:"urutan_soal_json"`
	Status         string          `json:"status"`
	Skor           sql.NullFloat64 `json:"skor"`
}

type Answer struct {
	SessionID  int64  `json:"session_id"`
	QuestionID int64  `json:"question_id"`
	Jawaban    string `json:"jawaban"`
	UpdatedAt  int64  `json:"updated_at"`
}

type AuthSession struct {
	TokenHash string
	UserID    int64
	DeviceID  string
	Perangkat string
	CreatedAt int64
	LastSeen  int64
}

type GladiReport struct {
	ID            int64   `json:"id"`
	DeviceID      string  `json:"device_id"`
	UserAgent     string  `json:"user_agent"`
	DownloadMs    float64 `json:"download_ms"`
	DownloadBytes int64   `json:"download_bytes"`
	SaveP50Ms     float64 `json:"save_p50_ms"`
	SaveP95Ms     float64 `json:"save_p95_ms"`
	Retries       int     `json:"retries"`
	Failures      int     `json:"failures"`
	CreatedAt     int64   `json:"created_at"`
}
