package branding

import (
	"encoding/binary"
	"hash/crc32"
	"testing"
)

// Un PNG de 33 bytes que dice medir 50.000 × 50.000 se devuelve sin abrir.
func TestDecodeImageRechazaDimensionesEnormes(t *testing.T) {
	chunk := []byte("IHDR")
	chunk = binary.BigEndian.AppendUint32(chunk, 50_000)
	chunk = binary.BigEndian.AppendUint32(chunk, 50_000)
	chunk = append(chunk, 8, 6, 0, 0, 0)
	data := append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, 0, 13)
	data = append(data, chunk...)
	data = binary.BigEndian.AppendUint32(data, crc32.ChecksumIEEE(chunk))
	if _, _, err := decodeImage(data); err == nil || err.Error() != "branding: imagen demasiado grande" {
		t.Fatalf("error = %v", err)
	}
	if out, _ := EmailLogo(data, "image/png"); len(out) != len(data) {
		t.Fatal("el logo debía quedar igual")
	}
}
