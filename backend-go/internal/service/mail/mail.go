// Package mail envía correo real vía SMTP (Fase 2 del roadmap: "SMTP básico,
// envío de prueba" — spec/02-alcance-y-roadmap.md). Base para Auth (Fase 4,
// forgot-password) y Escalamiento (Fase 7, POST /api/escalation/notify).
package mail

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

// Config son los datos de conexión ya resueltos: Password viene DESCIFRADA
// (el llamador es responsable de leer smtp_config.password_encrypted y pasar
// por internal/crypto.Decrypt antes de construir este struct — mail nunca
// toca la capa de cifrado directamente, mismo principio de capas separadas
// que el resto del backend).
type Config struct {
	Host        string
	Port        int
	Username    string
	Password    string
	FromAddress string
	// FromName es el nombre visible ("Bitácora Ops <noc@empresa.cl>"); vacío = solo la dirección.
	FromName string
	// RequireTLS: si el servidor no ofrece STARTTLS, el correo no sale.
	RequireTLS bool
}

// Sender despacha correo real por SMTP.
type Sender struct {
	cfg      Config
	rejected []string
}

// Rejected son las direcciones que el servidor no aceptó en el último envío:
// el correo salió igual para las demás.
func (s *Sender) Rejected() []string { return s.rejected }

// NewSender construye un Sender a partir de una config ya resuelta.
func NewSender(cfg Config) *Sender {
	return &Sender{cfg: cfg}
}

// Send despacha un correo de texto plano a un único destinatario.
func (s *Sender) Send(to, subject, body string) error {
	return s.SendMany([]string{to}, nil, subject, body)
}

// SendMany despacha un solo correo con varios destinatarios en To y Cc
// (miembros recipient_type=to/cc de un equipo de escalamiento).
func (s *Sender) SendMany(to, cc []string, subject, body string) error {
	to, cc = nonEmpty(to), nonEmpty(cc)
	if len(to) == 0 {
		return fmt.Errorf("mail: destinatario vacío")
	}
	msg := buildMessage(s.fromHeader(), to, cc, subject, body, time.Now())

	rcpt := append(append([]string{}, to...), cc...)
	return s.deliver(rcpt, msg)
}

// SendHTML sends a UTF-8 HTML message. Existing Send/SendMany callers remain
// plain text so older operational notifications keep their current format.
func (s *Sender) SendHTML(to, cc []string, subject, htmlBody string) error {
	to, cc = nonEmpty(to), nonEmpty(cc)
	if len(to) == 0 {
		return fmt.Errorf("mail: destinatario vacío")
	}
	msg := buildHTMLMessage(s.fromHeader(), to, cc, subject, htmlBody, time.Now())
	rcpt := append(append([]string{}, to...), cc...)
	return s.deliver(rcpt, msg)
}

// SendAlternative manda la versión HTML y la de texto plano en un mismo
// correo (multipart/alternative), como el sendEmail del legacy: el cliente
// que no muestra HTML usa el texto.
func (s *Sender) SendAlternative(to, cc []string, subject, textBody, htmlBody string) error {
	to, cc = nonEmpty(to), nonEmpty(cc)
	if len(to) == 0 {
		return fmt.Errorf("mail: destinatario vacío")
	}
	msg := buildAlternativeMessage(s.fromHeader(), to, cc, subject, textBody, htmlBody, time.Now())
	rcpt := append(append([]string{}, to...), cc...)
	return s.deliver(rcpt, msg)
}

const (
	dialTimeout = 15 * time.Second
	// sendTimeout cubre la conversación entera: un servidor que deja de
	// responder no puede colgar la solicitud ni la tarea programada.
	sendTimeout = 2 * time.Minute
)

// Variables solo para las pruebas: no pueden abrir el 465 ni usar una CA real.
var (
	implicitTLSPort = 465
	rootCAs         *x509.CertPool
)

// deliver es smtp.SendMail con plazo y con RequireTLS de verdad.
func (s *Sender) deliver(rcpt []string, msg []byte) error {
	s.rejected = nil
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port)), dialTimeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(sendTimeout)); err != nil {
		return err
	}
	// 465 habla TLS desde el primer byte; en los demás puertos se pide con STARTTLS.
	implicitTLS := s.cfg.Port == implicitTLSPort
	if implicitTLS {
		conn = tls.Client(conn, &tls.Config{ServerName: s.cfg.Host, RootCAs: rootCAs})
	}
	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		return err
	}
	if implicitTLS {
		// Ya va cifrado.
	} else if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: s.cfg.Host}); err != nil {
			return err
		}
	} else if s.cfg.RequireTLS {
		return errors.New("mail: el servidor no ofrece cifrado (STARTTLS) y «Exigir TLS» está activo: el correo no se envió")
	}
	if auth := s.auth(); auth != nil {
		if ok, _ := c.Extension("AUTH"); !ok {
			return errors.New("mail: el servidor no admite usuario y contraseña")
		}
		if err := c.Auth(auth); err != nil {
			return err
		}
	}
	if err := c.Mail(s.cfg.FromAddress); err != nil {
		return err
	}
	var rejected []string
	var refusal *textproto.Error
	for _, to := range rcpt {
		err := c.Rcpt(to)
		if errors.As(err, &refusal) {
			rejected = append(rejected, to)
		} else if err != nil {
			return err
		}
	}
	if len(rejected) == len(rcpt) {
		return refusal
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	s.rejected = rejected
	if len(rejected) > 0 {
		slog.Warn("el servidor de correo rechazó destinatarios; el correo salió para los demás", "rejected", rejected)
	}
	// El servidor ya aceptó el correo: un fallo al despedirse no es un fallo de
	// envío (tratarlo así lo mandaría dos veces).
	_ = c.Quit()
	return nil
}

// fromHeader arma el From visible. net/mail codifica el nombre según RFC 2047
// (tildes) y lo entrecomilla, así un nombre con saltos de línea no puede
// inyectar cabeceras. El remitente del sobre SMTP sigue siendo la dirección.
func (s *Sender) fromHeader() string {
	name := strings.TrimSpace(s.cfg.FromName)
	if name == "" {
		return s.cfg.FromAddress
	}
	return (&netmail.Address{Name: name, Address: s.cfg.FromAddress}).String()
}

func nonEmpty(addrs []string) []string {
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

// buildMessage arma el mensaje. El asunto se codifica según RFC 2047
// (mime.QEncoding): en UTF-8 crudo, "Recuperación de contraseña - Bitácora
// Ops" llega roto a varios clientes de correo — bug de las fases anteriores,
// encontrado en la Fase 7. Date es obligatorio según RFC 5322 y su ausencia
// sube el puntaje de spam.
func buildMessage(from string, to, cc []string, subject, body string, now time.Time) []byte {
	const crlf = "\r\n"
	var b strings.Builder
	writeHeaders(&b, from, to, cc, subject, now)
	b.WriteString(`Content-Type: text/plain; charset="UTF-8"` + crlf)
	b.WriteString(crlf)
	b.WriteString(body)
	return []byte(b.String())
}

func buildHTMLMessage(from string, to, cc []string, subject, body string, now time.Time) []byte {
	const crlf = "\r\n"
	var b strings.Builder
	writeHeaders(&b, from, to, cc, subject, now)
	b.WriteString(`Content-Type: text/html; charset="UTF-8"` + crlf + crlf)
	b.WriteString(body)
	return []byte(b.String())
}

// buildAlternativeMessage arma un multipart/alternative con las partes en
// quoted-printable: el HTML de las plantillas del legacy tiene líneas más
// largas que las 998 columnas que permite SMTP.
func buildAlternativeMessage(from string, to, cc []string, subject, textBody, htmlBody string, now time.Time) []byte {
	const crlf = "\r\n"
	random := make([]byte, 12)
	_, _ = rand.Read(random)
	boundary := "bitacora-" + hex.EncodeToString(random)
	var b strings.Builder
	writeHeaders(&b, from, to, cc, subject, now)
	b.WriteString(`Content-Type: multipart/alternative; boundary="` + boundary + `"` + crlf + crlf)
	for _, part := range []struct{ kind, body string }{{"text/plain", textBody}, {"text/html", htmlBody}} {
		b.WriteString("--" + boundary + crlf)
		b.WriteString(`Content-Type: ` + part.kind + `; charset="UTF-8"` + crlf)
		b.WriteString("Content-Transfer-Encoding: quoted-printable" + crlf + crlf)
		var encoded bytes.Buffer
		w := quotedprintable.NewWriter(&encoded)
		_, _ = w.Write([]byte(part.body))
		_ = w.Close()
		b.WriteString(encoded.String() + crlf)
	}
	b.WriteString("--" + boundary + "--" + crlf)
	return []byte(b.String())
}

// writeHeaders escribe las cabeceras comunes a los tres formatos.
func writeHeaders(b *strings.Builder, from string, to, cc []string, subject string, now time.Time) {
	const crlf = "\r\n"
	b.WriteString("From: " + from + crlf)
	b.WriteString("To: " + strings.Join(to, ", ") + crlf)
	if len(cc) > 0 {
		b.WriteString("Cc: " + strings.Join(cc, ", ") + crlf)
	}
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + crlf)
	b.WriteString("Date: " + now.Format(time.RFC1123Z) + crlf)
	b.WriteString("MIME-Version: 1.0" + crlf)
}
