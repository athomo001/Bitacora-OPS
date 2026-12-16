package mail

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
)

// Un servidor sin STARTTLS: con «Exigir TLS» el correo no llega a salir; sin
// exigirlo, sí.
func TestDeliverExigeTLS(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	received := make(chan bool, 2)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			got := false
			say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
			say("220 prueba")
			in := bufio.NewScanner(conn)
			data := false
			for in.Scan() {
				line := in.Text()
				switch {
				case data:
					if line == "." {
						data, got = false, true
						say("250 ok")
					}
				case strings.HasPrefix(line, "DATA"):
					data = true
					say("354 sigue")
				default:
					say("250 ok")
				}
			}
			_ = conn.Close()
			received <- got
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	for _, requireTLS := range []bool{true, false} {
		err := NewSender(Config{Host: "127.0.0.1", Port: port, FromAddress: "a@b.local", RequireTLS: requireTLS}).Send("c@d.local", "hola", "texto")
		if (err != nil) != requireTLS {
			t.Errorf("exigir TLS = %v: error = %v", requireTLS, err)
		}
		if got := <-received; got == requireTLS {
			t.Errorf("exigir TLS = %v: llegó = %v", requireTLS, got)
		}
	}
}

// Puerto 465: la conexión va cifrada desde el primer byte, y con un
// certificado que no es de confianza el correo no sale.
func TestDeliverTLSDirecto(t *testing.T) {
	srv := httptest.NewUnstartedServer(nil) // solo por su certificado de prueba
	srv.StartTLS()
	defer srv.Close()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: srv.TLS.Certificates})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte("220 prueba\r\n"))
			in := bufio.NewScanner(conn)
			data := false
			for in.Scan() {
				switch line := in.Text(); {
				case data && line != ".":
				case strings.HasPrefix(line, "DATA"):
					data = true
					_, _ = conn.Write([]byte("354 sigue\r\n"))
				default:
					data = false
					_, _ = conn.Write([]byte("250 ok\r\n"))
				}
			}
			_ = conn.Close()
		}
	}()
	implicitTLSPort = ln.Addr().(*net.TCPAddr).Port
	defer func() { implicitTLSPort, rootCAs = 465, nil }()
	sender := NewSender(Config{Host: "127.0.0.1", Port: implicitTLSPort, FromAddress: "a@b.local", RequireTLS: true})
	if err := sender.Send("c@d.local", "hola", "texto"); err == nil {
		t.Fatal("aceptó un certificado que no es de confianza")
	}
	rootCAs = x509.NewCertPool()
	rootCAs.AddCert(srv.Certificate())
	if err := sender.Send("c@d.local", "hola", "texto"); err != nil {
		t.Fatal(err)
	}
}

// Una casilla que ya no existe no deja a los demás sin correo.
func TestDeliverSigueConLosDemas(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
			say("220 prueba")
			in := bufio.NewScanner(conn)
			data := false
			for in.Scan() {
				switch line := in.Text(); {
				case data && line != ".":
				case strings.Contains(line, "baja@"):
					say("550 no existe")
				case strings.HasPrefix(line, "DATA"):
					data = true
					say("354 sigue")
				default:
					data = false
					say("250 ok")
				}
			}
			_ = conn.Close()
		}
	}()
	s := NewSender(Config{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, FromAddress: "a@b.local"})
	if err := s.SendMany([]string{"baja@b.local", "ana@b.local"}, nil, "hola", "texto"); err != nil {
		t.Fatalf("no salió para los demás: %v", err)
	}
	if r := s.Rejected(); len(r) != 1 || r[0] != "baja@b.local" {
		t.Errorf("rechazados: %v", r)
	}
	if err := s.Send("baja@b.local", "hola", "texto"); err == nil {
		t.Error("sin ningún destinatario aceptado tiene que fallar")
	}
}
