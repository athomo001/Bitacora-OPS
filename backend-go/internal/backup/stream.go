package backup

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/klauspost/compress/zstd"
)

// Formato por partes (BKP-3 y BKP-K2): crear y abrir un respaldo usa la
// memoria de una fila, no la de toda la base. Después de la cabecera van la
// sal y trozos AES-GCM de chunkSize; adentro, zstd de valores JSON seguidos:
// primero Meta, luego el nombre de cada tabla ("users") y sus filas ({...}).
const (
	chunkSize  = 1 << 20
	gcmTagSize = 16
	// maxWindow frena un archivo que pide una ventana de descompresión enorme.
	maxWindow = 64 << 20
)

// ErrCorrupt: el archivo se abrió, pero está cortado o alterado.
var ErrCorrupt = errors.New("backup: el archivo está dañado o incompleto")

// Meta describe un respaldo.
type Meta struct {
	Version int    `json:"version"`
	Kind    string `json:"kind"`
	From    string `json:"windowFrom,omitempty"`
	To      string `json:"windowTo,omitempty"`
}

// chunkCipher numera los trozos en el nonce y marca el último: reordenar,
// repetir o cortar trozos no pasa la verificación. La llave es única por
// archivo (sal al azar), así un nonce nunca se repite.
type chunkCipher struct {
	aead  cipher.AEAD
	count uint64
}

func newChunkCipher(key []byte) (*chunkCipher, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &chunkCipher{aead: aead}, nil
}

func (c *chunkCipher) nonce(last bool) []byte {
	n := make([]byte, 12)
	binary.BigEndian.PutUint64(n, c.count)
	if last {
		n[11] = 1
	}
	c.count++
	return n
}

// fileKey deriva la llave de un archivo por partes.
func fileKey(passphrase string, installation [32]byte, salt []byte) ([]byte, error) {
	if passphrase != "" {
		key := passphraseKey(passphrase, salt)
		return key[:], nil
	}
	return hkdf.Key(sha256.New, installation[:], salt, "bitacora-respaldo-por-partes", 32)
}

type sealer struct {
	*chunkCipher
	out io.Writer
	buf []byte
}

func (s *sealer) Write(p []byte) (int, error) {
	written := len(p)
	for len(p) > 0 {
		// Se cierra un trozo lleno solo si hay más: el último lleva su marca.
		if len(s.buf) == chunkSize {
			if err := s.flush(false); err != nil {
				return 0, err
			}
		}
		n := min(chunkSize-len(s.buf), len(p))
		s.buf = append(s.buf, p[:n]...)
		p = p[n:]
	}
	return written, nil
}

func (s *sealer) flush(last bool) error {
	sealed := s.aead.Seal(s.buf[:0], s.nonce(last), s.buf, nil)
	_, err := s.out.Write(sealed)
	s.buf = s.buf[:0]
	return err
}

type unsealer struct {
	*chunkCipher
	in    *bufio.Reader
	buf   []byte
	plain []byte
	done  bool
}

func (u *unsealer) Read(p []byte) (int, error) {
	for len(u.plain) == 0 {
		if u.done {
			return 0, io.EOF
		}
		n, err := io.ReadFull(u.in, u.buf)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			return 0, err
		}
		if err == nil {
			_, err = u.in.Peek(1)
			if err != nil && !errors.Is(err, io.EOF) {
				return 0, err
			}
		}
		u.done = err != nil
		if u.plain, err = u.aead.Open(u.buf[:0], u.nonce(u.done), u.buf[:n], nil); err != nil {
			return 0, ErrCorrupt
		}
	}
	n := copy(p, u.plain)
	u.plain = u.plain[n:]
	return n, nil
}

// Writer escribe un respaldo por partes.
type Writer struct {
	seal *sealer
	zstd *zstd.Encoder
	// Records son las filas escritas.
	Records int
}

// newWriter cifra con la frase o, sin ella, con la llave de la instalación.
func newWriter(out io.Writer, meta Meta, passphrase string, installation [32]byte) (*Writer, error) {
	header := headerInstallationV2
	if passphrase != "" {
		header = headerPassphraseV3
	}
	salt := make([]byte, saltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	key, err := fileKey(passphrase, installation, salt)
	if err != nil {
		return nil, err
	}
	chunks, err := newChunkCipher(key)
	if err != nil {
		return nil, err
	}
	if _, err := out.Write(append([]byte(header), salt...)); err != nil {
		return nil, err
	}
	seal := &sealer{chunkCipher: chunks, out: out, buf: make([]byte, 0, chunkSize+gcmTagSize)}
	encoder, err := zstd.NewWriter(seal, zstd.WithEncoderLevel(zstd.SpeedBetterCompression), zstd.WithEncoderConcurrency(1))
	if err != nil {
		return nil, err
	}
	w := &Writer{seal: seal, zstd: encoder}
	meta.Version = 2
	return w, w.value(meta)
}

func (w *Writer) value(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.zstd.Write(raw)
	return err
}

// Table empieza una tabla: las filas que siguen son suyas.
func (w *Writer) Table(name string) error { return w.value(name) }

// Row escribe una fila (un objeto JSON).
func (w *Writer) Row(row []byte) error {
	w.Records++
	_, err := w.zstd.Write(row)
	return err
}

// Query escribe una tabla con las filas de una consulta que devuelve
// row_to_json(...)::text, sin juntarlas en memoria.
func (w *Writer) Query(ctx context.Context, tx pgx.Tx, table, sql string, args ...any) error {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return fmt.Errorf("tabla %s: %w", table, err)
	}
	defer rows.Close()
	if err := w.Table(table); err != nil {
		return err
	}
	for rows.Next() {
		if err := w.Row(rows.RawValues()[0]); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("tabla %s: %w", table, err)
	}
	return nil
}

func (w *Writer) close() error {
	if err := w.zstd.Close(); err != nil {
		return err
	}
	return w.seal.flush(true)
}

// Reader recorre un respaldo de cualquier formato, fila por fila.
type Reader struct {
	Meta
	// Tables son las tablas vistas hasta ahora (todas, al llegar a io.EOF).
	Tables []string
	next   func() (json.RawMessage, error)
}

// Next devuelve la fila siguiente y su tabla; io.EOF al terminar.
func (r *Reader) Next() (string, json.RawMessage, error) {
	for {
		raw, err := r.next()
		if err != nil {
			return "", nil, err
		}
		if raw[0] != '"' {
			if len(r.Tables) == 0 {
				return "", nil, ErrCorrupt
			}
			return r.Tables[len(r.Tables)-1], raw, nil
		}
		var name string
		if err := json.Unmarshal(raw, &name); err != nil {
			return "", nil, err
		}
		r.Tables = append(r.Tables, name)
	}
}

// Drain recorre lo que queda: sin error, el archivo está entero.
func (r *Reader) Drain() error {
	for {
		if _, _, err := r.Next(); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
	}
}

// CopyTo pasa todo a otro respaldo, con sus tablas vacías.
func (r *Reader) CopyTo(w *Writer) error {
	tables := 0
	for {
		_, row, err := r.Next()
		for ; tables < len(r.Tables); tables++ {
			if err := w.Table(r.Tables[tables]); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := w.Row(row); err != nil {
			return err
		}
	}
}

// NewReader abre un respaldo: sin frase con la llave de la instalación; con
// frase, con la frase (ErrPassphraseRequired si no vino).
func NewReader(in io.Reader, passphrase string, installation [32]byte) (*Reader, error) {
	buffered := bufio.NewReader(in)
	head, _ := buffered.Peek(len(headerInstallationV2))
	withPassphrase := bytes.HasPrefix(head, []byte(headerPassphraseV3))
	if !withPassphrase && !bytes.HasPrefix(head, []byte(headerInstallationV2)) {
		// Los formatos anteriores son un solo bloque cifrado: hay que leerlo entero.
		data, err := io.ReadAll(buffered)
		if err != nil {
			return nil, err
		}
		envelope, err := Open(data, passphrase, installation)
		if err != nil {
			return nil, err
		}
		if envelope.Kind == "full" {
			upgradeTables(envelope.Tables)
		}
		return envelope.reader()
	}
	header := headerInstallationV2
	if withPassphrase {
		header = headerPassphraseV3
		if passphrase == "" {
			return nil, ErrPassphraseRequired
		}
	} else {
		passphrase = ""
	}
	salt := make([]byte, saltSize)
	if _, err := buffered.Discard(len(header)); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(buffered, salt); err != nil {
		return nil, ErrCorrupt
	}
	key, err := fileKey(passphrase, installation, salt)
	if err != nil {
		return nil, err
	}
	chunks, err := newChunkCipher(key)
	if err != nil {
		return nil, err
	}
	// Con concurrencia 1 el lector no deja goroutines: no hace falta cerrarlo.
	decoder, err := zstd.NewReader(&unsealer{chunkCipher: chunks, in: buffered, buf: make([]byte, chunkSize+gcmTagSize)},
		zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(maxWindow))
	if err != nil {
		return nil, openError(withPassphrase)
	}
	values := json.NewDecoder(decoder)
	r := &Reader{next: func() (raw json.RawMessage, err error) {
		if err = values.Decode(&raw); err != nil && !errors.Is(err, io.EOF) {
			err = fmt.Errorf("%w: %w", ErrCorrupt, err)
		}
		return raw, err
	}}
	if err := values.Decode(&r.Meta); err != nil {
		return nil, openError(withPassphrase)
	}
	return r, nil
}

func openError(withPassphrase bool) error {
	if withPassphrase {
		return errors.New("backup: passphrase o checksum inválido")
	}
	return errors.New("backup: este respaldo sin frase es de otra instalación (otra APP_ENCRYPTION_KEY) o está dañado")
}

// reader recorre un respaldo de los formatos anteriores, ya en memoria.
func (e Envelope) reader() (*Reader, error) {
	var values []json.RawMessage
	for _, name := range slices.Sorted(maps.Keys(e.Tables)) {
		var rows []json.RawMessage
		if err := json.Unmarshal(e.Tables[name], &rows); err != nil {
			return nil, fmt.Errorf("tabla %s: %w", name, err)
		}
		quoted, err := json.Marshal(name)
		if err != nil {
			return nil, err
		}
		values = append(append(values, quoted), rows...)
	}
	return &Reader{Meta: Meta{Version: e.Version, Kind: e.Kind, From: e.From, To: e.To}, next: func() (json.RawMessage, error) {
		if len(values) == 0 {
			return nil, io.EOF
		}
		v := values[0]
		values = values[1:]
		return v, nil
	}}, nil
}
