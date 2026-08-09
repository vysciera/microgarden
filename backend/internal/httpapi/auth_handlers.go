package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"microgarden/internal/auth"
	"microgarden/internal/store"
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{3,32}$`)

func (s *Server) currentUser(r *http.Request) (store.User, bool) {
	uid, version, ok := s.sessions.UserIDVersion(r)
	if !ok {
		return store.User{}, false
	}
	user, err := s.store.UserByID(uid)
	if err != nil || user.SessionVersion != version {
		return store.User{}, false
	}
	return user, true
}
func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(r)
	if !ok {
		s.sessions.ClearSession(w)
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": false, "setup_required": s.store.UserCount() == 0})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "setup_required": false, "user": user.Public()})
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var input credentials
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	user, err := s.store.UserByUsername(input.Username)
	if err != nil || !auth.CheckPassword(user.PasswordHash, input.Password) {
		writeError(w, http.StatusUnauthorized, "invalid username/password")
		return
	}
	if auth.NeedsPasswordRehash(user.PasswordHash) {
		hash, hashErr := auth.HashPassword(input.Password)
		if hashErr != nil {
			s.internalError(w, hashErr)
			return
		}
		user, err = s.store.UpdatePasswordRecovery(user.ID, hash, "", false)
		if err != nil {
			s.internalError(w, err)
			return
		}
	}
	if err := s.sessions.SetVersionedSession(w, user.ID, user.SessionVersion); err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "login successful", "user": user.Public()})
}
func (s *Server) logout(w http.ResponseWriter, _ *http.Request) {
	s.sessions.ClearSession(w)
	writeJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}
func validateUsername(username string) error {
	if !usernamePattern.MatchString(username) {
		return errors.New("username must be 3–32 characters using letters, numbers, or underscores")
	}
	return nil
}
func validatePassword(password string) error {
	if len(password) < 12 {
		return errors.New("password must be at least 12 characters")
	}
	if len(password) > 1024 {
		return errors.New("password is too long")
	}
	letters, numbers := false, false
	for _, r := range password {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			letters = true
		}
		if r >= '0' && r <= '9' {
			numbers = true
		}
	}
	if !letters || !numbers {
		return errors.New("password must contain letters and numbers")
	}
	return nil
}

type registrationInput struct {
	SetupToken           string `json:"setup_token"`
	Username             string `json:"username"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if s.store.UserCount() > 0 || s.config.SetupToken == "" {
		writeError(w, http.StatusForbidden, "initial setup is closed")
		return
	}
	var input registrationInput
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	if !secureTokenEqual(strings.TrimSpace(input.SetupToken), s.config.SetupToken) {
		writeError(w, http.StatusForbidden, "setup token is invalid or unavailable")
		return
	}
	if err := validateUsername(input.Username); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := validatePassword(input.Password); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if input.Password != input.PasswordConfirmation {
		writeError(w, http.StatusUnprocessableEntity, "passwords do not match")
		return
	}
	hash, err := auth.HashPassword(input.Password)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	recovery := auth.GenerateRecoveryKey()
	user, err := s.store.CreateInitialUser(input.Username, hash, auth.HashRecoveryKey(recovery))
	if errors.Is(err, store.ErrSetupClosed) {
		writeError(w, http.StatusForbidden, "initial setup is closed")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	if err := s.sessions.SetVersionedSession(w, user.ID, user.SessionVersion); err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"message": "registered", "user": user.Public(), "recovery_key": recovery})
}

type recoveryInput struct {
	Username             string `json:"username"`
	RecoveryKey          string `json:"recovery_key"`
	Password             string `json:"password,omitempty"`
	PasswordConfirmation string `json:"password_confirmation,omitempty"`
}

func (s *Server) recoveryUser(input recoveryInput) (store.User, bool) {
	user, err := s.store.UserByUsername(strings.TrimSpace(input.Username))
	if err != nil || user.RecoveryKeyHash == "" || !auth.CheckRecoveryKey(user.RecoveryKeyHash, input.RecoveryKey) {
		return store.User{}, false
	}
	return user, true
}
func (s *Server) passwordResetVerify(w http.ResponseWriter, r *http.Request) {
	var input recoveryInput
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, ok := s.recoveryUser(input); !ok {
		writeError(w, http.StatusUnauthorized, "username and recovery key do not match our records")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"valid": true})
}
func (s *Server) passwordReset(w http.ResponseWriter, r *http.Request) {
	var input recoveryInput
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	user, ok := s.recoveryUser(input)
	if !ok {
		writeError(w, http.StatusUnauthorized, "username and recovery key do not match our records")
		return
	}
	if err := validatePassword(input.Password); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if input.Password != input.PasswordConfirmation {
		writeError(w, http.StatusUnprocessableEntity, "passwords do not match")
		return
	}
	hash, err := auth.HashPassword(input.Password)
	if err != nil {
		s.internalError(w, err)
		return
	}
	newKey := auth.GenerateRecoveryKey()
	if _, err = s.store.UpdatePasswordRecovery(user.ID, hash, auth.HashRecoveryKey(newKey), true); err != nil {
		s.internalError(w, err)
		return
	}
	s.sessions.ClearSession(w)
	writeJSON(w, http.StatusOK, map[string]any{"message": "password updated", "recovery_key": newKey})
}
