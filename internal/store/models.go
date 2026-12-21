package store

import (
	"database/sql"
	"encoding/json"
	"strings"
)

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

// AntiCheatConfig controls client-side and server-enforced exam supervision per exam.
type AntiCheatConfig struct {
	Enabled           bool `json:"enabled"`
	RequireFullscreen bool `json:"require_fullscreen"`
	SoundAlert        bool `json:"sound_alert"`
	GraceSeconds      int  `json:"grace_seconds"`
	MaxViolations     int  `json:"max_violations"` // 0 = warn & log only; >=1 = lock session until proktor unlocks
}

func DefaultAntiCheatConfig() AntiCheatConfig {
	return AntiCheatConfig{
		Enabled:           true,
		RequireFullscreen: true,
		SoundAlert:        true,
		GraceSeconds:      3,
		MaxViolations:     3,
	}
}

// ParseAntiCheatConfig extracts anti_cheat settings from exams.settings_json with safe defaults.
func ParseAntiCheatConfig(settingsJSON string) AntiCheatConfig {
	cfg := DefaultAntiCheatConfig()
	if strings.TrimSpace(settingsJSON) == "" {
		return cfg
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(settingsJSON), &root); err != nil {
		return cfg
	}
	raw, ok := root["anti_cheat"]
	if !ok || len(raw) == 0 {
		return cfg
	}
	_ = json.Unmarshal(raw, &cfg)
	if cfg.GraceSeconds < 1 {
		cfg.GraceSeconds = 1
	}
	if cfg.GraceSeconds > 30 {
		cfg.GraceSeconds = 30
	}
	if cfg.MaxViolations < 0 {
		cfg.MaxViolations = 0
	}
	if cfg.MaxViolations > 50 {
		cfg.MaxViolations = 50
	}
	return cfg
}

// MergeAntiCheatIntoSettings merges anti_cheat into an exam's settings_json without losing other keys.
func MergeAntiCheatIntoSettings(settingsJSON string, cfg AntiCheatConfig) string {
	root := map[string]any{"acak_soal": true}
	if strings.TrimSpace(settingsJSON) != "" {
		_ = json.Unmarshal([]byte(settingsJSON), &root)
	}
	if cfg.GraceSeconds < 1 {
		cfg.GraceSeconds = 1
	}
	if cfg.MaxViolations < 0 {
		cfg.MaxViolations = 0
	}
	root["anti_cheat"] = cfg
	b, err := json.Marshal(root)
	if err != nil {
		return `{"acak_soal":true}`
	}
	return string(b)
}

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
	ViolationCount int
	LockedReason   string
}

type SessionViolation struct {
	ID          int64  `json:"id"`
	SessionID   int64  `json:"session_id"`
	UserID      int64  `json:"user_id"`
	ExamID      int64  `json:"exam_id"`
	Kind        string `json:"kind"`
	DurationSec int    `json:"duration_sec"`
	Detail      string `json:"detail"`
	CreatedAt   int64  `json:"created_at"`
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
