package auth

import (
	"net/http/httptest"
	"testing"
)

func TestSessionAndCSRF(t *testing.T) {
	manager, err := NewSessionManager("01234567890123456789012345678901", false)
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	if err := manager.SetSession(recorder, 42); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("GET", "/", nil)
	request.AddCookie(recorder.Result().Cookies()[0])
	if userID, ok := manager.UserID(request); !ok || userID != 42 {
		t.Fatalf("unexpected session result: id=%d ok=%v", userID, ok)
	}

	csrfRecorder := httptest.NewRecorder()
	csrfRequest := httptest.NewRequest("GET", "/", nil)
	token := manager.EnsureCSRF(csrfRecorder, csrfRequest)
	protected := httptest.NewRequest("POST", "/", nil)
	protected.AddCookie(csrfRecorder.Result().Cookies()[0])
	protected.Header.Set("X-CSRF-Token", token)
	if !manager.ValidCSRF(protected) {
		t.Fatal("valid CSRF token was rejected")
	}
}
