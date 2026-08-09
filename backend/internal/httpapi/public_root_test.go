package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestPublicRootRendersImageAndYeah(t *testing.T) {
	s := &Server{config: Config{StaticFS: fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("spa")},
		"him.png":    &fstest.MapFile{Data: []byte("png-bytes")},
	}}}
	request := httptest.NewRequest("GET", "http://example.test/", nil)
	response := httptest.NewRecorder()
	s.serveSPA(response, request)
	if response.Code != 200 {
		t.Fatalf("status = %d", response.Code)
	}
	body := response.Body.String()
	if !strings.Contains(body, `src="/him.png"`) || !strings.Contains(body, "yeah?") {
		t.Fatalf("unexpected root body: %s", body)
	}
	if got := response.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Fatalf("content-type = %q", got)
	}
}

func TestPublicImageIsServed(t *testing.T) {
	s := &Server{config: Config{StaticFS: fstest.MapFS{"him.png": &fstest.MapFile{Data: []byte("png-bytes")}}}}
	request := httptest.NewRequest("GET", "http://example.test/him.png", nil)
	response := httptest.NewRecorder()
	s.serveSPA(response, request)
	if response.Code != 200 || response.Body.String() != "png-bytes" {
		t.Fatalf("unexpected image response")
	}
}
