package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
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
	Kelas        string         `json:"kelas"`
	Sesi         int            `json:"sesi"`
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

// ExamShift defines a flexible time window for a specific student shift (Sesi 1, Sesi 2, ...).
// Shifts are stored inside exams.settings_json under "shifts" so schedules can be adjusted per exam anytime.
type ExamShift struct {
	Sesi    int    `json:"sesi"`
	Label   string `json:"label,omitempty"`
	Mulai   int64  `json:"mulai"`
	Selesai int64  `json:"selesai"`
}

// ParseExamShifts extracts sorted valid shift definitions from exams.settings_json.
func ParseExamShifts(settingsJSON string) []ExamShift {
	if strings.TrimSpace(settingsJSON) == "" {
		return []ExamShift{}
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(settingsJSON), &root); err != nil {
		return []ExamShift{}
	}
	raw, ok := root["shifts"]
	if !ok || len(raw) == 0 {
		return []ExamShift{}
	}
	var parsed []ExamShift
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return []ExamShift{}
	}
	return NormalizeExamShifts(parsed)
}

// NormalizeExamShifts deduplicates, validates, and sorts shift definitions by sesi ascending.
func NormalizeExamShifts(shifts []ExamShift) []ExamShift {
	if len(shifts) == 0 {
		return []ExamShift{}
	}
	seen := make(map[int]ExamShift, len(shifts))
	for _, sh := range shifts {
		if sh.Sesi <= 0 || sh.Selesai <= sh.Mulai {
			continue
		}
		sh.Label = strings.TrimSpace(sh.Label)
		seen[sh.Sesi] = sh
	}
	out := make([]ExamShift, 0, len(seen))
	for _, sh := range seen {
		out = append(out, sh)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sesi < out[j].Sesi })
	return out
}

// MergeShiftsIntoSettings merges shifts into an exam's settings_json without losing other keys.
func MergeShiftsIntoSettings(settingsJSON string, shifts []ExamShift) string {
	root := map[string]any{"acak_soal": true}
	if strings.TrimSpace(settingsJSON) != "" {
		_ = json.Unmarshal([]byte(settingsJSON), &root)
	}
	norm := NormalizeExamShifts(shifts)
	if len(norm) == 0 {
		delete(root, "shifts")
	} else {
		root["shifts"] = norm
	}
	b, err := json.Marshal(root)
	if err != nil {
		return `{"acak_soal":true}`
	}
	return string(b)
}

// ParseTokenExpiresAt returns the Unix timestamp when the exam's active token expires (0 = no expiration).
func ParseTokenExpiresAt(settingsJSON string) int64 {
	if strings.TrimSpace(settingsJSON) == "" {
		return 0
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(settingsJSON), &root); err != nil {
		return 0
	}
	raw, ok := root["token_expires_at"]
	if !ok || len(raw) == 0 {
		return 0
	}
	var exp int64
	if err := json.Unmarshal(raw, &exp); err != nil || exp < 0 {
		return 0
	}
	return exp
}

// MergeTokenExpiresAtIntoSettings stores or clears token_expires_at in exams.settings_json.
func MergeTokenExpiresAtIntoSettings(settingsJSON string, expiresAt int64) string {
	root := map[string]any{"acak_soal": true}
	if strings.TrimSpace(settingsJSON) != "" {
		_ = json.Unmarshal([]byte(settingsJSON), &root)
	}
	if expiresAt <= 0 {
		delete(root, "token_expires_at")
	} else {
		root["token_expires_at"] = expiresAt
	}
	b, err := json.Marshal(root)
	if err != nil {
		return `{"acak_soal":true}`
	}
	return string(b)
}

// FindShiftForStudent returns the shift configured for studentSesi (if any).
func FindShiftForStudent(settingsJSON string, studentSesi int) (ExamShift, bool) {
	if studentSesi <= 0 {
		return ExamShift{}, false
	}
	for _, sh := range ParseExamShifts(settingsJSON) {
		if sh.Sesi == studentSesi {
			return sh, true
		}
	}
	return ExamShift{}, false
}

// CheckExamAccessWindow enforces either the student's configured shift window (when exam has shifts
// and student has a matching sesi > 0) or the exam's general mulai..selesai window.
func CheckExamAccessWindow(examMulai, examSelesai int64, settingsJSON string, studentSesi int, nowUnix int64) error {
	if sh, ok := FindShiftForStudent(settingsJSON, studentSesi); ok {
		if nowUnix < sh.Mulai || nowUnix > sh.Selesai {
			return &ShiftNotOpenError{Shift: sh, BeforeStart: nowUnix < sh.Mulai}
		}
		return nil
	}
	if nowUnix < examMulai || nowUnix > examSelesai {
		return ErrExamNotOpen
	}
	return nil
}

// ShiftNotOpenError carries the exact shift schedule so API clients can display a helpful message.
type ShiftNotOpenError struct {
	Shift       ExamShift
	BeforeStart bool
}

func (e *ShiftNotOpenError) Error() string {
	name := fmt.Sprintf("Sesi %d", e.Shift.Sesi)
	if e.Shift.Label != "" {
		name = fmt.Sprintf("Sesi %d (%s)", e.Shift.Sesi, e.Shift.Label)
	}
	startStr := time.Unix(e.Shift.Mulai, 0).Local().Format("02/01 15:04")
	endStr := time.Unix(e.Shift.Selesai, 0).Local().Format("15:04")
	if time.Unix(e.Shift.Mulai, 0).Local().Format("2006-01-02") != time.Unix(e.Shift.Selesai, 0).Local().Format("2006-01-02") {
		endStr = time.Unix(e.Shift.Selesai, 0).Local().Format("02/01 15:04")
	}
	if e.BeforeStart {
		return fmt.Sprintf("Jadwal ujian Anda adalah %s pukul %s – %s. Belum memasuki waktu sesi Anda.", name, startStr, endStr)
	}
	return fmt.Sprintf("Jadwal ujian Anda (%s pukul %s – %s) sudah berakhir. Hubungi pengawas jika perlu pindah sesi.", name, startStr, endStr)
}

func (e *ShiftNotOpenError) Unwrap() error {
	return ErrShiftNotOpen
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
