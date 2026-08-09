package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	SessionCookieName = "microgarden_session"
	CSRFCookieName    = "microgarden_csrf"
)

type SessionManager struct {
	secret   []byte
	secure   bool
	now      func() time.Time
	lifetime time.Duration
}

type sessionPayload struct {
	UserID    int64 `json:"uid"`
	Version   int64 `json:"ver,omitempty"`
	ExpiresAt int64 `json:"exp"`
}

func NewSessionManager(secret string, secure bool) (*SessionManager, error) {
	if len(secret) < 32 {
		return nil, errors.New("SESSION_SECRET must contain at least 32 characters")
	}
	return &SessionManager{secret: []byte(secret), secure: secure, now: time.Now, lifetime: 30 * 24 * time.Hour}, nil
}

func (m *SessionManager) SetLifetime(lifetime time.Duration) {
	if lifetime >= time.Hour && lifetime <= 365*24*time.Hour {
		m.lifetime = lifetime
	}
}

func (m *SessionManager) SetSession(w http.ResponseWriter, userID int64) error {
	return m.SetVersionedSession(w, userID, 1)
}

func (m *SessionManager) SetVersionedSession(w http.ResponseWriter, userID, version int64) error {
	payload := sessionPayload{UserID: userID, Version: version, ExpiresAt: m.now().Add(m.lifetime).Unix()}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	value := m.sign(body)
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    value,
		Path:     "/",
		Expires:  time.Unix(payload.ExpiresAt, 0),
		MaxAge:   int(m.lifetime.Seconds()),
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (m *SessionManager) ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: m.secure, SameSite: http.SameSiteLaxMode,
	})
}

func (m *SessionManager) UserID(r *http.Request) (int64, bool) {
	uid, _, ok := m.UserIDVersion(r)
	return uid, ok
}

func (m *SessionManager) UserIDVersion(r *http.Request) (int64, int64, bool) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil {
		return 0, 0, false
	}
	body, ok := m.verify(cookie.Value)
	if !ok {
		return 0, 0, false
	}
	var payload sessionPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return 0, 0, false
	}
	if payload.UserID < 1 || payload.ExpiresAt < m.now().Unix() {
		return 0, 0, false
	}
	if payload.Version < 1 {
		payload.Version = 1
	}
	return payload.UserID, payload.Version, true
}

func (m *SessionManager) EnsureCSRF(w http.ResponseWriter, r *http.Request) string {
	if cookie, err := r.Cookie(CSRFCookieName); err == nil && validToken(cookie.Value) {
		return cookie.Value
	}
	token := randomToken(32)
	http.SetCookie(w, &http.Cookie{
		Name: CSRFCookieName, Value: token, Path: "/", MaxAge: 30 * 24 * 60 * 60,
		HttpOnly: false, Secure: m.secure, SameSite: http.SameSiteStrictMode,
	})
	return token
}

func (m *SessionManager) ValidCSRF(r *http.Request) bool {
	cookie, err := r.Cookie(CSRFCookieName)
	if err != nil || !validToken(cookie.Value) {
		return false
	}
	header := r.Header.Get("X-CSRF-Token")
	if len(header) != len(cookie.Value) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(header), []byte(cookie.Value)) == 1
}

func (m *SessionManager) sign(body []byte) string {
	encoded := base64.RawURLEncoding.EncodeToString(body)
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + sig
}

func (m *SessionManager) verify(value string) ([]byte, bool) {
	parts := strings.Split(value, ".")
	if len(parts) != 2 {
		return nil, false
	}
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(parts[0]))
	expected := mac.Sum(nil)
	actual, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || subtle.ConstantTimeCompare(actual, expected) != 1 {
		return nil, false
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[0])
	return body, err == nil
}

func randomToken(size int) string {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

func validToken(token string) bool {
	if len(token) < 32 || len(token) > 128 {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil
}

type projectAccessPayload struct {
	ProjectID int64 `json:"pid"`
	ExpiresAt int64 `json:"exp"`
}

func projectCookieName(projectID int64) string {
	return "microgarden_project_" + strconv.FormatInt(projectID, 10)
}

// SetProjectAccess grants short-lived access to a password-protected project.
func (m *SessionManager) SetProjectAccess(w http.ResponseWriter, projectID int64) error {
	payload := projectAccessPayload{ProjectID: projectID, ExpiresAt: m.now().Add(12 * time.Hour).Unix()}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: projectCookieName(projectID), Value: m.sign(body), Path: "/", Expires: time.Unix(payload.ExpiresAt, 0), MaxAge: int((12 * time.Hour).Seconds()), HttpOnly: true, Secure: m.secure, SameSite: http.SameSiteLaxMode})
	return nil
}

func (m *SessionManager) HasProjectAccess(r *http.Request, projectID int64) bool {
	cookie, err := r.Cookie(projectCookieName(projectID))
	if err != nil {
		return false
	}
	body, ok := m.verify(cookie.Value)
	if !ok {
		return false
	}
	var payload projectAccessPayload
	if json.Unmarshal(body, &payload) != nil {
		return false
	}
	return payload.ProjectID == projectID && payload.ExpiresAt >= m.now().Unix()
}
