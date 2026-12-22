package ldapauth

import (
	"crypto/tls"
	"slices"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// «Probar conexión», como en Kudawiki: cada servidor se prueba entero, paso a
// paso (un error de tipeo en el segundo controlador también es un error), y
// cada paso que falla trae un código que la pantalla traduce a qué hacer.

// Estados de un paso.
const (
	StatusOK   = "ok"
	StatusWarn = "warn"
	StatusFail = "fail"
)

// Pasos, en orden.
const (
	StepTCP       = "tcp"
	StepTLS       = "tls"
	StepBind      = "bind"
	StepUserBase  = "user_base"
	StepGroupBase = "group_base"
	StepUsers     = "users"
	StepGroups    = "groups"
)

// Códigos de un paso que no pasó.
const (
	codeUnreach    = "unreachable"
	codeTLS        = "tls"
	codeTLSCA      = "tls_ca"
	codeTLSName    = "tls_name"
	codeTLSExpired = "tls_expired"
	codeInsecure   = "tls_insecure"  // no se revisa el certificado
	codeExpiring   = "cert_expiring" // le quedan menos de expiringDays
	codeRejected   = "rejected"      // la cuenta de servicio no entra
	codeNoBase     = "base_not_found"
	codeSearch     = "search_failed"
	codeNoUsers    = "no_users"
	codeNoGroups   = "no_groups"
)

// expiringDays: con menos días que esto, el certificado se avisa.
const expiringDays = 30

// Step es un paso de la prueba de un servidor.
type Step struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Code   string `json:"code,omitempty"`
	// Detail: lo que contestó el servidor, para quien configura.
	Detail string `json:"detail,omitempty"`
}

// Cert es el certificado que presentó el servidor.
type Cert struct {
	Subject    string `json:"subject"`
	Issuer     string `json:"issuer"`
	NotAfter   string `json:"notAfter"`
	DaysLeft   int    `json:"daysLeft"`
	TLSVersion string `json:"tlsVersion"`
}

// ServerCheck es la prueba de un servidor.
type ServerCheck struct {
	URL   string `json:"url"`
	Ms    int64  `json:"ms"`
	Steps []Step `json:"steps"`
	Cert  *Cert  `json:"cert,omitempty"`
	// Users y Groups: cuántos hay (hasta 1000; More si hay más).
	Users  *int `json:"users,omitempty"`
	Groups *int `json:"groups,omitempty"`
	More   bool `json:"more,omitempty"`
}

// Suggestion sale del Root DSE del primer servidor que respondió: quien
// configura la confirma.
type Suggestion struct {
	Flavor string `json:"flavor"`
	IDAttr string `json:"idAttr,omitempty"`
	Vendor string `json:"vendor,omitempty"`
}

// Report es el resultado de «Probar conexión». OK solo si todos los
// servidores pasan todos los pasos (los avisos no lo impiden).
type Report struct {
	OK         bool          `json:"ok"`
	Servers    []ServerCheck `json:"servers"`
	Suggestion *Suggestion   `json:"suggestion,omitempty"`
}

// Check prueba cada servidor configurado.
func (d Directory) Check() Report {
	r := Report{OK: true, Servers: []ServerCheck{}}
	for _, u := range d.Config.URLs {
		srv, sug := d.checkServer(u, r.Suggestion == nil)
		if sug != nil {
			r.Suggestion = sug
		}
		if slices.ContainsFunc(srv.Steps, func(s Step) bool { return s.Status == StatusFail }) {
			r.OK = false
		}
		r.Servers = append(r.Servers, srv)
	}
	if len(r.Servers) == 0 {
		r.OK = false
	}
	return r
}

func (srv *ServerCheck) add(name, status, code string, err error) {
	s := Step{Name: name, Status: status, Code: code}
	if err != nil {
		s.Detail = err.Error()
	}
	srv.Steps = append(srv.Steps, s)
}

func (d Directory) checkServer(u string, suggest bool) (ServerCheck, *Suggestion) {
	srv := ServerCheck{URL: u, Steps: []Step{}}
	start := time.Now()
	conn, err := d.dial(u)
	srv.Ms = time.Since(start).Milliseconds()
	if err != nil {
		code := dialCode(err)
		if code == codeUnreach {
			srv.add(StepTCP, StatusFail, code, err)
		} else {
			srv.add(StepTCP, StatusOK, "", nil)
			srv.add(StepTLS, StatusFail, code, err)
		}
		return srv, nil
	}
	defer func() { _ = conn.Close() }()
	srv.add(StepTCP, StatusOK, "", nil)
	srv.Cert = certOf(conn)
	switch {
	case !d.Config.VerifyTLS:
		srv.add(StepTLS, StatusWarn, codeInsecure, nil)
	case srv.Cert != nil && srv.Cert.DaysLeft < expiringDays:
		srv.add(StepTLS, StatusWarn, codeExpiring, nil)
	default:
		srv.add(StepTLS, StatusOK, "", nil)
	}
	s := &Session{c: d.Config, conn: conn}
	if err := s.serviceBind(); err != nil {
		srv.add(StepBind, StatusFail, codeRejected, err)
		return srv, nil
	}
	srv.add(StepBind, StatusOK, "", nil)
	var sug *Suggestion
	if suggest {
		sug = rootDSE(conn)
	}
	if !srv.base(s, StepUserBase, d.Config.BaseDN) {
		return srv, sug
	}
	if d.Config.GroupBaseDN != d.Config.BaseDN && !srv.base(s, StepGroupBase, d.Config.GroupBaseDN) {
		return srv, sug
	}
	n, more, err := s.count(d.Config.BaseDN, d.Config.personFilter())
	switch {
	case err != nil:
		srv.add(StepUsers, StatusFail, searchCode(err), err)
		return srv, sug
	case n == 0:
		srv.add(StepUsers, StatusFail, codeNoUsers, nil)
	default:
		srv.add(StepUsers, StatusOK, "", nil)
	}
	srv.Users, srv.More = &n, more
	// Sin grupos se puede entrar igual, pero no habrá reglas.
	g, gmore, err := s.count(d.Config.GroupBaseDN, d.Config.groupFilter())
	switch {
	case err != nil:
		srv.add(StepGroups, StatusWarn, searchCode(err), err)
	case g == 0:
		srv.add(StepGroups, StatusWarn, codeNoGroups, nil)
	default:
		srv.add(StepGroups, StatusOK, "", nil)
	}
	if err == nil {
		srv.Groups, srv.More = &g, srv.More || gmore
	}
	return srv, sug
}

// base: la rama existe y se puede leer.
func (srv *ServerCheck) base(s *Session, step, dn string) bool {
	_, err := s.conn.Search(s.request(dn, ldap.ScopeBaseObject, 1, "(objectClass=*)", "1.1"))
	if err != nil {
		srv.add(step, StatusFail, searchCode(err), err)
		return false
	}
	srv.add(step, StatusOK, "", nil)
	return true
}

// count: cuántas entradas hay, hasta 1000.
func (s *Session) count(base, filter string) (int, bool, error) {
	res, err := s.conn.Search(s.request(base, ldap.ScopeWholeSubtree, 1000, filter, "1.1"))
	more := ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded)
	if err != nil && !more {
		return 0, false, err
	}
	if res == nil {
		return 0, more, nil
	}
	return len(res.Entries), more, nil
}

func searchCode(err error) string {
	if ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
		return codeNoBase
	}
	return codeSearch
}

func certOf(conn Conn) *Cert {
	t, ok := conn.(interface {
		TLSConnectionState() (tls.ConnectionState, bool)
	})
	if !ok {
		return nil
	}
	state, ok := t.TLSConnectionState()
	if !ok || len(state.PeerCertificates) == 0 {
		return nil
	}
	c := state.PeerCertificates[0]
	return &Cert{Subject: c.Subject.String(), Issuer: c.Issuer.String(), NotAfter: c.NotAfter.UTC().Format("2006-01-02"),
		DaysLeft: int(time.Until(c.NotAfter).Hours() / 24), TLSVersion: tls.VersionName(state.Version)}
}

// adCapability: con esto en su Root DSE, es un Active Directory (o Samba AD).
const adCapability = "1.2.840.113556.1.4.800"

// rootDSE sugiere el tipo de directorio y su identificador fijo. Si no se
// puede leer, no sugiere nada.
func rootDSE(conn Conn) *Suggestion {
	res, err := conn.Search(ldap.NewSearchRequest("", ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0, false,
		"(objectClass=*)", []string{"vendorName", "supportedCapabilities", "objectClass", "namingContexts"}, nil))
	if err != nil || res == nil || len(res.Entries) != 1 {
		return nil
	}
	e := res.Entries[0]
	vendor := strings.Join(e.GetEqualFoldAttributeValues("vendorName"), " ")
	has := func(attr, want string) bool {
		return slices.ContainsFunc(e.GetEqualFoldAttributeValues(attr), func(v string) bool { return strings.EqualFold(v, want) })
	}
	lower := strings.ToLower(vendor)
	switch {
	case has("supportedCapabilities", adCapability):
		return &Suggestion{Flavor: FlavorAD, IDAttr: "objectGUID", Vendor: vendor}
	case has("namingContexts", "o=ipaca"): // FreeIPA guarda su CA en o=ipaca
		return &Suggestion{Flavor: FlavorOpenLDAP, IDAttr: "ipaUniqueID", Vendor: vendor}
	case strings.Contains(lower, "389") || strings.Contains(lower, "red hat") || strings.Contains(lower, "fedora"):
		return &Suggestion{Flavor: FlavorOpenLDAP, IDAttr: "nsUniqueId", Vendor: vendor}
	case has("objectClass", "OpenLDAProotDSE"), strings.Contains(lower, "oracle"), strings.Contains(lower, "sun"):
		return &Suggestion{Flavor: FlavorOpenLDAP, IDAttr: "entryUUID", Vendor: vendor}
	}
	return nil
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
