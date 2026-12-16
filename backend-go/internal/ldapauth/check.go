package ldapauth

import (
	"crypto/tls"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// Códigos de «Probar conexión»: la pantalla los traduce a qué hacer.
const (
	CodeOK         = "ok"
	CodeSkipped    = "skipped" // no se probó: falló algo antes
	CodeError      = "error"
	CodeRejected   = "rejected" // la cuenta de servicio no entra
	CodeNoBase     = "no_base"  // esa rama no existe
	CodeEmpty      = "empty"    // no hay nada ahí
	codeUnreach    = "unreachable"
	codeTLS        = "tls"
	codeTLSCA      = "tls_ca"
	codeTLSName    = "tls_name"
	codeTLSExpired = "tls_expired"
)

// ServerCheck es la prueba de un servidor: si responde y su certificado.
type ServerCheck struct {
	URL    string `json:"url"`
	Code   string `json:"code"`
	Ms     int64  `json:"ms"`
	Detail string `json:"detail,omitempty"`
	// CertDays: días que le quedan al certificado (nil = no se sabe).
	CertDays *int `json:"certDays,omitempty"`
}

// StepCheck es un paso siguiente: cuenta de servicio, personas o grupos.
type StepCheck struct {
	Code   string `json:"code"`
	Count  int    `json:"count"`
	More   bool   `json:"more"`
	Detail string `json:"detail,omitempty"`
}

// Report es el resultado de «Probar conexión».
type Report struct {
	OK      bool          `json:"ok"`
	Servers []ServerCheck `json:"servers"`
	Bind    StepCheck     `json:"bind"`
	People  StepCheck     `json:"people"`
	Groups  StepCheck     `json:"groups"`
}

// Check prueba todos los servidores y, con el primero que responde, la cuenta
// de servicio y las dos búsquedas. OK: con esto la gente puede entrar.
func (d Directory) Check() Report {
	r := Report{Servers: []ServerCheck{}, Bind: StepCheck{Code: CodeSkipped}, People: StepCheck{Code: CodeSkipped}, Groups: StepCheck{Code: CodeSkipped}}
	var s *Session
	for _, u := range d.Config.URLs {
		start := time.Now()
		conn, err := d.dial(u)
		sc := ServerCheck{URL: u, Code: CodeOK, Ms: time.Since(start).Milliseconds()}
		if err != nil {
			sc.Code, sc.Detail = dialCode(err), err.Error()
			r.Servers = append(r.Servers, sc)
			continue
		}
		if t, ok := conn.(interface {
			TLSConnectionState() (tls.ConnectionState, bool)
		}); ok {
			if state, ok := t.TLSConnectionState(); ok && len(state.PeerCertificates) > 0 {
				days := int(time.Until(state.PeerCertificates[0].NotAfter).Hours() / 24)
				sc.CertDays = &days
			}
		}
		r.Servers = append(r.Servers, sc)
		if s != nil {
			_ = conn.Close()
			continue
		}
		s = &Session{c: d.Config, conn: conn}
	}
	if s == nil {
		return r
	}
	defer s.Close()
	if err := s.serviceBind(); err != nil {
		r.Bind = StepCheck{Code: CodeRejected, Detail: err.Error()}
		return r
	}
	r.Bind.Code = CodeOK
	r.People = s.count(d.Config.BaseDN, d.Config.personFilter())
	r.Groups = s.count(d.Config.GroupBaseDN, d.Config.groupFilter())
	r.OK = r.People.Code == CodeOK
	return r
}

// count: cuántas entradas hay, hasta 1000.
func (s *Session) count(base, filter string) StepCheck {
	res, err := s.conn.Search(s.request(base, ldap.ScopeWholeSubtree, 1000, filter, "1.1"))
	more := ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded)
	switch {
	case ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject):
		return StepCheck{Code: CodeNoBase}
	case err != nil && !more:
		return StepCheck{Code: CodeError, Detail: err.Error()}
	case res == nil || len(res.Entries) == 0:
		return StepCheck{Code: CodeEmpty}
	}
	return StepCheck{Code: CodeOK, Count: len(res.Entries), More: more}
}

// dialCode por el texto: con StartTLS la librería pierde el tipo del error.
func dialCode(err error) string {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "unknown authority"):
		return codeTLSCA
	case strings.Contains(msg, "certificate is valid for"), strings.Contains(msg, "not valid for any names"), strings.Contains(msg, "doesn't contain any ip sans"), strings.Contains(msg, "certificate is not valid"):
		return codeTLSName
	case strings.Contains(msg, "expired"):
		return codeTLSExpired
	case strings.Contains(msg, "tls:"), strings.Contains(msg, "x509:"), strings.Contains(msg, "starttls"):
		return codeTLS
	}
	return codeUnreach
}
