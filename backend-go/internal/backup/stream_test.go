package backup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// write arma un respaldo con una tabla vacía y filas que no comprimen, para
// que ocupe varios trozos.
func write(t *testing.T, passphrase string, key [32]byte, rows int) []byte {
	t.Helper()
	var out bytes.Buffer
	w, err := newWriter(&out, Meta{Kind: "full"}, passphrase, key)
	if err != nil {
		t.Fatal(err)
	}
	steps := []error{w.Table("users"), w.Row([]byte(`{"id":1}`)), w.Table("vacia"), w.Table("ticket_images")}
	random := rand.NewChaCha8([32]byte{})
	for i := range rows {
		data := make([]byte, 256<<10)
		_, _ = random.Read(data)
		row, _ := json.Marshal(map[string]any{"id": i, "file_data": data})
		steps = append(steps, w.Row(row))
	}
	if err := errors.Join(append(steps, w.close())...); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func read(data []byte, passphrase string, key [32]byte) (*Reader, []string, error) {
	r, err := NewReader(bytes.NewReader(data), passphrase, key)
	if err != nil {
		return nil, nil, err
	}
	var rows []string
	for {
		table, row, err := r.Next()
		if errors.Is(err, io.EOF) {
			return r, rows, nil
		}
		if err != nil {
			return r, rows, err
		}
		rows = append(rows, table+string(row))
	}
}

func TestRespaldoPorPartes(t *testing.T) {
	install, other := [32]byte{1}, [32]byte{2}

	// Sin frase: lo abre la instalación sola, sin pedir nada.
	data := write(t, "", install, 12)
	if NeedsPassphrase(data) {
		t.Fatal("un respaldo sin frase no debe pedirla")
	}
	r, rows, err := read(data, "", install)
	if err != nil || r.Kind != "full" || len(rows) != 13 || rows[0] != `users{"id":1}` || !strings.HasPrefix(rows[12], `ticket_images{`) {
		t.Fatalf("sin frase: %d filas, %v", len(rows), err)
	}
	if !slices.Equal(r.Tables, []string{"users", "vacia", "ticket_images"}) {
		t.Fatalf("tablas: %v", r.Tables)
	}
	if _, _, err := read(data, "", other); err == nil {
		t.Fatal("otra instalación no debe poder abrirlo")
	}

	// Con frase: la pide si falta y la usa si viene.
	withPass := write(t, "una frase larga", install, 0)
	if !NeedsPassphrase(withPass) {
		t.Fatal("un respaldo con frase debe pedirla")
	}
	if _, _, err := read(withPass, "", install); !errors.Is(err, ErrPassphraseRequired) {
		t.Fatalf("sin la frase: %v", err)
	}
	if _, _, err := read(withPass, "otra frase larga", install); err == nil {
		t.Fatal("abrió con otra frase")
	}
	if _, rows, err := read(withPass, "una frase larga", other); err != nil || len(rows) != 1 {
		t.Fatalf("con la frase: %v", err)
	}
}

// Un archivo cortado justo entre dos trozos, con trozos cambiados de orden o
// con un byte distinto no se da por bueno.
func TestRespaldoAlterado(t *testing.T) {
	key := [32]byte{1}
	data := write(t, "", key, 16)
	start, chunk := len(headerInstallationV2)+saltSize, chunkSize+gcmTagSize
	if len(data) < start+3*chunk {
		t.Fatalf("la prueba necesita 3 trozos: %d bytes", len(data))
	}
	flipped := slices.Clone(data)
	flipped[start+2*chunk+5] ^= 1
	swapped := slices.Concat(data[:start], data[start+chunk:start+2*chunk], data[start:start+chunk], data[start+2*chunk:])
	for name, bad := range map[string][]byte{
		"cortado entre trozos": data[:start+2*chunk], "cortado": data[:len(data)-7], "byte cambiado": flipped, "trozos cambiados": swapped,
		"alargado": append(slices.Clone(data), 'x'),
	} {
		if _, _, err := read(bad, "", key); err == nil {
			t.Errorf("%s: se dio por bueno", name)
		} else if name != "trozos cambiados" && !errors.Is(err, ErrCorrupt) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Los respaldos de las versiones anteriores se abren, actualizan y copian.
func TestLeeFormatosAnteriores(t *testing.T) {
	key := [32]byte{1}
	salt := []byte("0123456789abcdef")
	old := Envelope{Version: 1, Kind: "full", Tables: map[string]json.RawMessage{
		"users": json.RawMessage(`[{"id":1},{"id":2}]`), "vacia": json.RawMessage(`[]`), "tickets": json.RawMessage(`[{"id":"t","scope":"noc"}]`)}}
	for name, data := range map[string][]byte{
		"BKP-K1": encode(t, old, key, headerInstallation, nil),
		"BKP-2":  encode(t, old, passphraseKey("frase", salt), headerPassphrase, slices.Clone(salt)),
	} {
		if NeedsPassphrase(data) != (name == "BKP-2") {
			t.Errorf("%s: pide frase al revés", name)
		}
		r, err := NewReader(bytes.NewReader(data), "frase", key)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var out bytes.Buffer
		w, err := newWriter(&out, r.Meta, "", key)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(r.CopyTo(w), w.close()); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		copied, rows, err := read(out.Bytes(), "", key)
		if err != nil || !slices.Contains(rows, `users{"id":2}`) || !slices.Contains(copied.Tables, "vacia") {
			t.Fatalf("%s: %v %v %v", name, rows, copied.Tables, err)
		}
		if !strings.Contains(fmt.Sprint(rows), areaNOCID) {
			t.Errorf("%s: el ticket no quedó con el área de hoy", name)
		}
	}
}
