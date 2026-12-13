package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"cat-aida/internal/store"
	"golang.org/x/crypto/bcrypt"
)

const CookieName = "cat_session"

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrForbidden          = errors.New("forbidden")
)

type Service struct {
	store *store.Store
	now   func() time.Time
}

func NewService(st *store.Store) *Service {
	return &Service{
		store: st,
		now:   time.Now,
	}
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
	ExamID   int64 // Populated for student login
}

// LoginStudent authenticates a student using NIS and exam token (constant-time comparison, no bcrypt).
// Enforces a single active session per user by replacing any previous auth_session.
func (s *Service) LoginStudent(ctx context.Context, nis, examToken, device string) (*LoginResult, error) {
	nis = strings.TrimSpace(nis)
	examToken = strings.TrimSpace(examToken)
	if nis == "" || examToken == "" {
		return nil, ErrInvalidCredentials
	}

	user, err := s.store.GetUserByNIS(ctx, nis)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if user.Role != "murid" {
		return nil, ErrInvalidCredentials
	}

	exams, err := s.store.ListExams(ctx)
	if err != nil {
		return nil, err
	}

	nowUnix := s.now().Unix()
	var matchedExam *store.Exam
	for i := range exams {
		e := &exams[i]
		// Always compare in constant time without short-circuiting the loop.
		ok := ConstantTimeEqual(e.Token, examToken)
		if ok && nowUnix >= e.Mulai && nowUnix <= e.Selesai {
			matchedExam = e
		}
	}
	if matchedExam == nil {
		return nil, ErrInvalidCredentials
	}

	rawToken, tokenHash, err := GenerateToken()
	if err != nil {
		return nil, err
	}

	sess := store.AuthSession{
		TokenHash: tokenHash,
		UserID:    user.ID,
		Perangkat: truncateDevice(device),
		CreatedAt: nowUnix,
		LastSeen:  nowUnix,
	}
	if err := s.store.ReplaceAuthSession(ctx, sess); err != nil {
		return nil, err
	}

	return &LoginResult{
		User:     user,
		RawToken: rawToken,
		ExamID:   matchedExam.ID,
	}, nil
}

// LoginAdmin authenticates an admin or teacher using NIS and bcrypt password.
func (s *Service) LoginAdmin(ctx context.Context, nis, password, device string) (*LoginResult, error) {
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
	if user.Role != "admin" && user.Role != "guru" {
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
		Perangkat: truncateDevice(device),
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

// Authenticate validates an opaque session token and returns the associated user and token hash.
func (s *Service) Authenticate(ctx context.Context, rawToken string) (*store.User, string, error) {
	if rawToken == "" {
		return nil, "", ErrUnauthorized
	}
	tokenHash := HashToken(rawToken)
	authSess, err := s.store.GetAuthSessionByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, "", ErrUnauthorized
		}
		return nil, "", err
	}
	user, err := s.store.GetUserByID(ctx, authSess.UserID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, "", ErrUnauthorized
		}
		return nil, "", err
	}
	return user, tokenHash, nil
}

func truncateDevice(s string) string {
	if len(s) > 200 {
		return s[:200]
	}
	return s
}
