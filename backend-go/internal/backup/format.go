package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/klauspost/compress/zstd"
	"golang.org/x/crypto/argon2"
)

// Envelope es un respaldo de los formatos anteriores, entero en memoria.
type Envelope struct {
	Version int                        `json:"version"`
	Kind    string                     `json:"kind"`
	From    string                     `json:"windowFrom,omitempty"`
	To      string                     `json:"windowTo,omitempty"`
	Tables  map[string]json.RawMessage `json:"tables"`
}

// Cabeceras: con frase (BKP-3) o sin frase, cifrado con la llave de la
// instalación (BKP-K2). La cabecera dice cuál pedir al abrir. Los formatos
// anteriores solo se leen: BKP-1 (frase en sha256 sin sal), BKP-2 y BKP-K1
// (un solo bloque cifrado, ver stream.go).
const (
	headerPassphraseV1 = "BITACORA-BKP-1\n"
	headerPassphrase   = "BITACORA-BKP-2\n"
	headerInstallation = "BITACORA-BKP-K1\n"

	headerPassphraseV3   = "BITACORA-BKP-3\n"
	headerInstallationV2 = "BITACORA-BKP-K2\n"
)

// MinPassphrase es el largo mínimo de la frase de un respaldo nuevo. Al abrir
// no se exige: los anteriores admitían 8.
const MinPassphrase = 12

const (
	saltSize = 16
	// maxDecoded frena un archivo pequeño que se expande sin fin.
	maxDecoded = 4 << 30
)

// passphraseKey deriva la llave con Argon2id: probar cada frase cuesta 64 MB
// y una fracción de segundo. Cambiar los parámetros exige otra cabecera.
func passphraseKey(passphrase string, salt []byte) [32]byte {
	return [32]byte(argon2.IDKey([]byte(passphrase), salt, 3, 64*1024, 4, 32))
}

// ErrPassphraseRequired: el respaldo se hizo con frase y no vino.
var ErrPassphraseRequired = errors.New("backup: este respaldo se hizo con frase: escríbela")

// NeedsPassphrase dice si el respaldo se hizo con frase (si no, lo abre la
// llave de la instalación).
func NeedsPassphrase(data []byte) bool {
	return !bytes.HasPrefix(data, []byte(headerInstallation)) && !bytes.HasPrefix(data, []byte(headerInstallationV2))
}

// Open abre un respaldo de los formatos anteriores: sin frase con la
// llave de la instalación; con frase, con la frase (ErrPassphraseRequired
// si no vino).
func Open(data []byte, passphrase string, installation [32]byte) (Envelope, error) {
	if !NeedsPassphrase(data) {
		sealed, err := payload(data, headerInstallation)
		if err != nil {
			return Envelope{}, err
		}
		return decode(sealed, installation, headerInstallation)
	}
	if passphrase == "" {
		return Envelope{}, ErrPassphraseRequired
	}
	return Decode(data, passphrase)
}

// Decode abre un respaldo hecho con frase, del formato actual o del anterior.
func Decode(data []byte, passphrase string) (Envelope, error) {
	if bytes.HasPrefix(data, []byte(headerPassphraseV1)) {
		sealed, err := payload(data, headerPassphraseV1)
		if err != nil {
			return Envelope{}, err
		}
		return decode(sealed, sha256.Sum256([]byte(passphrase)), headerPassphraseV1)
	}
	sealed, err := payload(data, headerPassphrase)
	if err != nil {
		return Envelope{}, err
	}
	if len(sealed) < saltSize {
		return Envelope{}, fmt.Errorf("backup: payload truncado")
	}
	return decode(sealed[saltSize:], passphraseKey(passphrase, sealed[:saltSize]), headerPassphrase)
}

func payload(data []byte, header string) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte(header)) {
		return nil, fmt.Errorf("backup: header inválido")
	}
	return base64.RawStdEncoding.DecodeString(string(data[len(header):]))
}

func decode(sealed []byte, key [32]byte, header string) (Envelope, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return Envelope{}, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return Envelope{}, err
	}
	if len(sealed) < aead.NonceSize() {
		return Envelope{}, fmt.Errorf("backup: payload truncado")
	}
	plain, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], nil)
	if err != nil {
		if header == headerInstallation {
			return Envelope{}, fmt.Errorf("backup: este respaldo sin frase es de otra instalación (otra APP_ENCRYPTION_KEY)")
		}
		return Envelope{}, fmt.Errorf("backup: passphrase o checksum inválido")
	}
	decoder, err := zstd.NewReader(nil, zstd.WithDecoderMaxMemory(maxDecoded))
	if err != nil {
		return Envelope{}, err
	}
	raw, err := decoder.DecodeAll(plain, nil)
	decoder.Close()
	if err != nil {
		return Envelope{}, err
	}
	var envelope Envelope
	if err = json.Unmarshal(raw, &envelope); err != nil {
		return Envelope{}, err
	}
	return envelope, nil
}
