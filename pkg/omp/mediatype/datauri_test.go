package mediatype_test

import (
	"testing"

	"github.com/cbrnrd/openmodelprovider/pkg/omp/mediatype"
)

func TestParseDataURI(t *testing.T) {
	tests := []struct {
		name     string
		uri      string
		wantMIME string
		wantData string
		wantOK   bool
	}{
		{
			name:     "jpeg",
			uri:      "data:image/jpeg;base64,/9j/4AAQ",
			wantMIME: "image/jpeg",
			wantData: "/9j/4AAQ",
			wantOK:   true,
		},
		{
			name:     "png",
			uri:      "data:image/png;base64,iVBOR",
			wantMIME: "image/png",
			wantData: "iVBOR",
			wantOK:   true,
		},
		{
			name:   "not data uri",
			uri:    "https://example.com/image.jpg",
			wantOK: false,
		},
		{
			name:   "no base64",
			uri:    "data:text/plain,hello",
			wantOK: false,
		},
		{
			name:   "empty",
			uri:    "",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mime, data, ok := mediatype.ParseDataURI(tt.uri)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if mime != tt.wantMIME {
				t.Errorf("mime = %q, want %q", mime, tt.wantMIME)
			}
			if data != tt.wantData {
				t.Errorf("data = %q, want %q", data, tt.wantData)
			}
		})
	}
}

func TestIsDataURI(t *testing.T) {
	if !mediatype.IsDataURI("data:image/jpeg;base64,abc") {
		t.Error("expected true for valid data URI")
	}
	if mediatype.IsDataURI("https://example.com/img.png") {
		t.Error("expected false for regular URL")
	}
}
