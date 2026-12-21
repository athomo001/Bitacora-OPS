package handler

import "testing"

func TestSniffImageJXL(t *testing.T) {
	for name, raw := range map[string][]byte{
		"codestream": {0xFF, 0x0A, 0x00},
		"contenedor": []byte("\x00\x00\x00\x0cJXL \x0d\x0a\x87\x0a...."),
	} {
		if got := sniffImage(raw); got != "image/jxl" {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := sniffImage([]byte("\x89PNG\r\n\x1a\n")); got != "image/png" {
		t.Errorf("png: %q", got)
	}
}
