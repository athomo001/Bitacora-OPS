package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// Los respaldos hechos antes de Argon2id se siguen abriendo.
func TestDecodeFormatoAnterior(t *testing.T) {
	want := Envelope{Version: 1, Kind: "full", Tables: map[string]json.RawMessage{}}
	old := encode(t, want, sha256.Sum256([]byte("corta-08")), headerPassphraseV1, nil)
	if got, err := Open(old, "corta-08", [32]byte{}); err != nil || got.Kind != "full" {
		t.Fatalf("formato anterior: %v", err)
	}
	if _, err := Open(old, "otra-frase", [32]byte{}); err == nil {
		t.Fatal("abrió con otra frase")
	}
	if _, err := Decode([]byte(headerPassphrase+"QUJD"), "corta-08"); err == nil {
		t.Fatal("aceptó un archivo truncado")
	}
}

// encode escribe como lo hacían las versiones anteriores.
func encode(t *testing.T, envelope Envelope, key [32]byte, header string, salt []byte) []byte {
	t.Helper()
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	encoder, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, aead.NonceSize())
	sealed := aead.Seal(append(salt, nonce...), nonce, encoder.EncodeAll(raw, nil), nil)
	return []byte(header + base64.RawStdEncoding.EncodeToString(sealed))
}
