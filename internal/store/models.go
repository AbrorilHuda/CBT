package store

import "database/sql"

// ValidRoles, ValidSessionStatuses, ValidQuestionTypes, and ValidKoreksiStatuses enforce
// domain values in Go code (replacing brittle SQLite CHECK constraints).
func ValidRole(role string) bool {
	switch role {
	case "murid", "guru", "proktor", "admin":
		return true
	}
	return false
}

func ValidSessionStatus(status string) bool {
	switch status {
	case StatusMenungguSiap, StatusBerjalan, StatusSelesai, StatusMenungguKoreksi:
		return true
	}
	return false
}

func ValidQuestionType(tipe string) bool {
	switch tipe {
	case QuestionTypePG, QuestionTypeEsai, QuestionTypeBenarSalah, QuestionTypePGKompleks, QuestionTypeIsianSingkat, "pg":
		return true
	}
	return false
}

func ValidKoreksiStatus(st string) bool {
	switch st {
	case KoreksiStatusOtomatis, KoreksiStatusMenunggu, KoreksiStatusSelesai:
		return true
	}
	return false
}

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
	Aturan       string `json:"aturan"`
	SettingsJSON string `json:"settings_json"`
}

// Question types. Only pilihan_ganda and esai are active now; the others are reserved so
// future iterations can add them without breaking the client DTO contract.
const (
	QuestionTypePG           = "pilihan_ganda"
	QuestionTypeEsai         = "esai"
	QuestionTypeBenarSalah   = "benar_salah"
	QuestionTypePGKompleks   = "pilihan_ganda_kompleks"
	QuestionTypeIsianSingkat = "isian_singkat"
	KoreksiStatusOtomatis    = "otomatis"
	KoreksiStatusMenunggu    = "menunggu"
	KoreksiStatusSelesai     = "selesai"
)

type Question struct {
	ID           int64          `json:"id"`
	ExamID       int64          `json:"exam_id"`
	Tipe         string         `json:"tipe"`
	Isi          string         `json:"isi"`
	OpsiJSON     string         `json:"opsi_json"`
	Kunci        string         `json:"-"` // Never serialize to JSON
	Poin         float64        `json:"poin"`
	GroupID      sql.NullString `json:"group_id"`
	Media        string         `json:"media"`
	MetadataJSON string         `json:"metadata_json"`
}

// Session statuses. 'menunggu_siap': paket diterima tetapi timer belum jalan (deadline NULL).
const (
	StatusMenungguSiap    = "menunggu_siap"
	StatusBerjalan        = "berjalan"
	StatusSelesai         = "selesai"
	StatusMenungguKoreksi = "menunggu_koreksi"
)

type ExamSession struct {
	ID             int64
	ExamID         int64
	UserID         int64
	CreatedAt      int64
	StartedAt      sql.NullInt64 // NULL until /ready
	DeadlineAt     sql.NullInt64 // NULL until /ready
	UrutanSoalJSON string
	Status         string
	Skor           sql.NullFloat64
}

type Answer struct {
	SessionID      int64           `json:"session_id"`
	QuestionID     int64           `json:"question_id"`
	Jawaban        string          `json:"jawaban"`
	Seq            int64           `json:"seq"`
	UpdatedAt      int64           `json:"updated_at"`
	NilaiManual    sql.NullFloat64 `json:"nilai_manual,omitempty"`
	CatatanKoreksi string          `json:"catatan_koreksi,omitempty"`
	KoreksiStatus  string          `json:"koreksi_status,omitempty"`
}

type AuthSession struct {
	TokenHash     string
	UserID        int64
	ExamID        int64
	DeviceID      string
	Perangkat     string
	CreatedAt     int64
	LastSeen      int64
	RevokedReason string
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
