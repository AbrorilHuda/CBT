package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"cat-aida/internal/store"
	"golang.org/x/crypto/bcrypt"
)

const (
	CookieName = "cat_session"
	// Unambiguous alphabet without 0, O, 1, I, l for printable student PINs and generated passwords.
	UnambiguousAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrForbidden          = errors.New("forbidden")
	ErrNeedsRelease       = errors.New("needs_release")
	ErrSessionReplaced    = errors.New("session_replaced")
	ErrSessionReleased    = errors.New("session_released")
	ErrRateLimited        = errors.New("rate_limited")
	ErrExamTokenClosed    = errors.New("exam_token_closed")
	ErrExamTokenExpired   = errors.New("exam_token_expired")
)

type ServiceOptions struct {
	HMACSecret      string
	ActiveWindowSec int64 // Default 90 seconds
}

type Service struct {
	store           *store.Store
	mu              sync.RWMutex
	hmacSecret      string
	activeWindowSec int64
	now             func() time.Time
}

func NewService(st *store.Store, opts ServiceOptions) *Service {
	win := opts.ActiveWindowSec
	if win <= 0 {
		win = 90
	}
	return &Service{
		store:           st,
		hmacSecret:      opts.HMACSecret,
		activeWindowSec: win,
		now:             time.Now,
	}
}

func (s *Service) SetNowFunc(fn func() time.Time) {
	s.now = fn
}

func (s *Service) ComputePinHMAC(pin string) string {
	return ComputePinHMAC(pin, s.getHMACSecret())
}

func (s *Service) getHMACSecret() string {
	s.mu.RLock()
	sec := s.hmacSecret
	s.mu.RUnlock()
	return sec
}

// SetHMACSecret updates the in-memory HMAC secret (e.g. immediately after live DB restore).
func (s *Service) SetHMACSecret(secret string) {
	if strings.TrimSpace(secret) == "" {
		return
	}
	s.mu.Lock()
	s.hmacSecret = secret
	s.mu.Unlock()
}

func (s *Service) ActiveWindowSec() int64 {
	return s.activeWindowSec
}

func GenerateToken() (raw string, hash string, err error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", "", fmt.Errorf("generate token: %w", err)
	}
	raw = hex.EncodeToString(buf[:])
	hash = HashToken(raw)
	return raw, hash, nil
}

// GenerateUnambiguousCode generates a random code of the given length using UnambiguousAlphabet.
func GenerateUnambiguousCode(length int) (string, error) {
	var sb strings.Builder
	sb.Grow(length)
	max := big.NewInt(int64(len(UnambiguousAlphabet)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", fmt.Errorf("generate random code: %w", err)
		}
		sb.WriteByte(UnambiguousAlphabet[n.Int64()])
	}
	return sb.String(), nil
}

// ComputePinHMAC computes hex(HMAC-SHA256(normalizedPIN, serverSecret)).
func ComputePinHMAC(pin, secret string) string {
	norm := strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(pin)), " ", "")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(norm))
	return hex.EncodeToString(mac.Sum(nil))
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func ConstantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

type LoginResult struct {
	User     *store.User
	RawToken string
	ExamID   int64       // Populated for student login
	Exam     *store.Exam // Populated for student login (instruction screen metadata)
}

// LoginStudent authenticates a student using NIS, per-student PIN (HMAC-SHA256 constant-time),
// optional active exam token (constant-time), and device_id.
// When examToken is empty, the student enters Standby Mode (exam_id=0) unless they already have
// an actively running ('berjalan') exam session to resume automatically.
// Enforces device-aware single active session: same device_id replaces immediately; different
// device_id is rejected with ErrNeedsRelease while active within activeWindowSec.
func (s *Service) LoginStudent(ctx context.Context, nis, pin, examToken, deviceID, userAgent string) (*LoginResult, error) {
	nis = strings.TrimSpace(nis)
	pin = strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(pin)), " ", "")
	examToken = strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(examToken)), " ", "")
	deviceID = strings.TrimSpace(deviceID)
	if nis == "" || pin == "" {
		return nil, ErrInvalidCredentials
	}
	if deviceID == "" {
		deviceID = "unknown"
	}

	user, err := s.store.GetUserByNIS(ctx, nis)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if user.Role != "murid" || !user.PinHMAC.Valid || user.PinHMAC.String == "" {
		return nil, ErrInvalidCredentials
	}

	expectedHMAC := ComputePinHMAC(pin, s.getHMACSecret())
	if !ConstantTimeEqual(user.PinHMAC.String, expectedHMAC) {
		return nil, ErrInvalidCredentials
	}

	nowUnix := s.now().Unix()
	var matchedExam *store.Exam
	if examToken != "" {
		var matchErr error
		matchedExam, matchErr = s.matchOpenExamByToken(ctx, user, examToken, nowUnix)
		if matchErr != nil {
			return nil, matchErr
		}
	} else {
		// Standby login: automatically resume if the student already has a running exam session
		if runningExamID, rErr := s.store.FindRunningExamIDForUser(ctx, user.ID); rErr == nil && runningExamID > 0 {
			if ex, exErr := s.store.GetExamByID(ctx, runningExamID); exErr == nil && ex != nil {
				matchedExam = ex
			}
		}
	}

	rawToken, tokenHash, err := GenerateToken()
	if err != nil {
		return nil, err
	}

	var examID int64
	if matchedExam != nil {
		examID = matchedExam.ID
	}

	sess := store.AuthSession{
		TokenHash: tokenHash,
		UserID:    user.ID,
		ExamID:    examID,
		DeviceID:  truncateStr(deviceID, 128),
		Perangkat: truncateStr(userAgent, 200),
		CreatedAt: nowUnix,
		LastSeen:  nowUnix,
	}
	if err := s.store.ReplaceAuthSessionWithPolicy(ctx, sess, s.activeWindowSec); err != nil {
		if errors.Is(err, store.ErrNeedsRelease) {
			return nil, ErrNeedsRelease
		}
		return nil, err
	}

	return &LoginResult{
		User:     user,
		RawToken: rawToken,
		ExamID:   examID,
		Exam:     matchedExam,
	}, nil
}

func (s *Service) matchOpenExamByToken(ctx context.Context, user *store.User, examToken string, nowUnix int64) (*store.Exam, error) {
	examToken = strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(examToken)), " ", "")
	if examToken == "" {
		return nil, ErrInvalidCredentials
	}
	exams, err := s.store.ListExams(ctx)
	if err != nil {
		return nil, err
	}

	var matchedExam *store.Exam
	var windowErr error
	var tokenClosed bool
	var tokenExpired bool
	for i := range exams {
		e := &exams[i]
		// Always compare in constant time without short-circuiting the loop.
		ok := ConstantTimeEqual(strings.ToUpper(strings.TrimSpace(e.Token)), examToken)
		if !ok {
			continue
		}
		if !e.TokenActive {
			tokenClosed = true
			continue
		}
		if exp := store.ParseTokenExpiresAt(e.SettingsJSON); exp > 0 && nowUnix > exp {
			tokenExpired = true
			continue
		}
		if winErr := store.CheckExamAccessWindow(e.Mulai, e.Selesai, e.SettingsJSON, user.Sesi, nowUnix); winErr == nil {
			matchedExam = e
		} else {
			windowErr = winErr
		}
	}
	if matchedExam == nil {
		if windowErr != nil {
			return nil, windowErr
		}
		if tokenExpired {
			return nil, ErrExamTokenExpired
		}
		if tokenClosed {
			return nil, ErrExamTokenClosed
		}
		return nil, ErrInvalidCredentials
	}
	return matchedExam, nil
}

// JoinExamByToken binds an authenticated student's standby auth session to the exam matching examToken.
func (s *Service) JoinExamByToken(ctx context.Context, tokenHash string, user *store.User, examToken string) (*store.Exam, error) {
	nowUnix := s.now().Unix()
	ex, err := s.matchOpenExamByToken(ctx, user, examToken, nowUnix)
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateAuthSessionExam(ctx, tokenHash, ex.ID, nowUnix); err != nil {
		return nil, err
	}
	return ex, nil
}

// LeaveExamToStandby unbinds exam_id on the student's auth session so they return to standby mode.
func (s *Service) LeaveExamToStandby(ctx context.Context, tokenHash string) error {
	return s.store.UpdateAuthSessionExam(ctx, tokenHash, 0, s.now().Unix())
}

// LoginAdmin authenticates an admin, proktor, or guru using NIS and bcrypt password.
func (s *Service) LoginAdmin(ctx context.Context, nis, password, deviceID, userAgent string) (*LoginResult, error) {
	nis = strings.TrimSpace(nis)
	if nis == "" || password == "" {
		return nil, ErrInvalidCredentials
	}

	user, err := s.store.GetUserByNIS(ctx, nis)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if !IsPanelStaff(user.Role) {
		return nil, ErrInvalidCredentials
	}
	if !user.PasswordHash.Valid || !CheckPassword(user.PasswordHash.String, password) {
		return nil, ErrInvalidCredentials
	}

	rawToken, tokenHash, err := GenerateToken()
	if err != nil {
		return nil, err
	}

	nowUnix := s.now().Unix()
	sess := store.AuthSession{
		TokenHash: tokenHash,
		UserID:    user.ID,
		DeviceID:  truncateStr(deviceID, 128),
		Perangkat: truncateStr(userAgent, 200),
		CreatedAt: nowUnix,
		LastSeen:  nowUnix,
	}
	if err := s.store.ReplaceAuthSession(ctx, sess); err != nil {
		return nil, err
	}

	return &LoginResult{
		User:     user,
		RawToken: rawToken,
	}, nil
}

// Authenticate validates an opaque session token and returns the associated user and auth session.
// Returns ErrSessionReplaced or ErrSessionReleased when the cookie belongs to a revoked session.
func (s *Service) Authenticate(ctx context.Context, rawToken string) (*store.User, *store.AuthSession, error) {
	if rawToken == "" {
		return nil, nil, ErrUnauthorized
	}
	tokenHash := HashToken(rawToken)
	authSess, err := s.store.GetAuthSessionByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil, ErrUnauthorized
		}
		return nil, nil, err
	}
	switch authSess.RevokedReason {
	case "":
		// Active session
	case "replaced":
		return nil, nil, ErrSessionReplaced
	case "released":
		return nil, nil, ErrSessionReleased
	default:
		return nil, nil, ErrUnauthorized
	}
	user, err := s.store.GetUserByID(ctx, authSess.UserID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil, ErrUnauthorized
		}
		return nil, nil, err
	}
	return user, authSess, nil
}

func (s *Service) Logout(ctx context.Context, tokenHash string, userID int64) error {
	return s.store.LogoutAuthSession(ctx, tokenHash, userID)
}

func (s *Service) ReleaseStudentSession(ctx context.Context, userID int64) (int64, error) {
	return s.store.ReleaseUserAuthSession(ctx, userID)
}

func (s *Service) SetExamTokenActive(ctx context.Context, examID int64, active bool, newToken string) error {
	return s.store.SetExamTokenActive(ctx, examID, active, newToken)
}

// SetExamTokenWithTTL updates an exam's token gate and expiration.
// If the exam's previous token already expired (or forceRotate is true) and active is true,
// an old expired token is NEVER reactivated — a fresh random 6-character token is always generated.
func (s *Service) SetExamTokenWithTTL(ctx context.Context, examID int64, active bool, newToken string, ttlSeconds int64) (finalToken string, expiresAt int64, err error) {
	nowUnix := s.now().Unix()
	ex, err := s.store.GetExamByID(ctx, examID)
	if err != nil {
		return "", 0, err
	}
	cleanNew := strings.ToUpper(strings.TrimSpace(newToken))
	prevExp := store.ParseTokenExpiresAt(ex.SettingsJSON)
	wasExpired := prevExp > 0 && nowUnix > prevExp

	if active {
		if ttlSeconds > 0 {
			expiresAt = nowUnix + ttlSeconds
		}
		// Never allow reactivating an expired token with the same code — always rotate to a fresh random code.
		if wasExpired && (cleanNew == "" || strings.EqualFold(cleanNew, ex.Token)) {
			for attempt := 0; attempt < 10; attempt++ {
				gen, gErr := GenerateUnambiguousCode(6)
				if gErr != nil {
					return "", 0, gErr
				}
				if !strings.EqualFold(gen, ex.Token) {
					cleanNew = gen
					break
				}
			}
		}
	}
	finalToken, err = s.store.SetExamTokenWithExpiry(ctx, examID, active, cleanNew, expiresAt)
	if err != nil {
		return "", 0, err
	}
	return finalToken, expiresAt, nil
}

// IsPanelStaff returns true for any non-student staff role allowed to log in to /panel.
func IsPanelStaff(role string) bool {
	return role == "admin" || role == "guru" || role == "proktor"
}

// IsProktorOrAdmin returns true for roles allowed to supervise exams, manage student PINs/sessions, and run gladi.
func IsProktorOrAdmin(role string) bool {
	return role == "admin" || role == "proktor"
}

// IsGuruOrAdmin returns true for roles allowed to author exams/questions, view answer keys, and grade essays.
func IsGuruOrAdmin(role string) bool {
	return role == "admin" || role == "guru"
}

func truncateStr(s string, max int) string {
	if len(s) > max {
		return s[:max]
	}
	return s
}
