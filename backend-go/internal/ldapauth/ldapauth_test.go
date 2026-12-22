package ldapauth

import (
	"errors"
	"strings"
	"testing"

	"github.com/go-ldap/ldap/v3"
)

// fakeConn es un directorio en memoria: una cuenta de servicio y personas
// con su contraseña.
type fakeConn struct {
	service, servicePass string
	people               map[string]string // DN → contraseña
	entries              []*ldap.Entry
	searchErr            error
	lastFilter           string
	binds                []string
	search               func(*ldap.SearchRequest) []*ldap.Entry
	bindErr              error
}

func (f *fakeConn) Bind(dn, password string) error {
	f.binds = append(f.binds, dn)
	if dn == f.service && password == f.servicePass {
		return nil
	}
	if f.bindErr != nil {
		return f.bindErr
	}
	if p, ok := f.people[dn]; ok && p == password {
		return nil
	}
	return ldap.NewError(ldap.LDAPResultInvalidCredentials, errors.New("invalid credentials"))
}

func (f *fakeConn) Search(req *ldap.SearchRequest) (*ldap.SearchResult, error) {
	f.lastFilter = req.Filter
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	if f.search != nil {
		return &ldap.SearchResult{Entries: f.search(req)}, nil
	}
	return &ldap.SearchResult{Entries: f.entries}, nil
}

func (f *fakeConn) SearchWithPaging(req *ldap.SearchRequest, _ uint32) (*ldap.SearchResult, error) {
	return f.Search(req)
}

func (f *fakeConn) Close() error { return nil }

func person(dn, user, name, mail string) *ldap.Entry {
	return ldap.NewEntry(dn, map[string][]string{"sAMAccountName": {user}, "displayName": {name}, "mail": {mail}})
}

func adConfig() Config {
	return Config{Flavor: FlavorAD, URLs: []string{"ldaps://dc01.empresa.local:636"}, VerifyTLS: true, BindDN: "CN=svc-bitacora,OU=Servicio,DC=empresa,DC=local",
		BindPassword: "secreto", BaseDN: "DC=empresa,DC=local", UserFilter: "(sAMAccountName={usuario})"}.WithDefaults()
}

const anaDN = "CN=Ana Pérez,OU=SOC,DC=empresa,DC=local"

func directory(f *fakeConn) Directory {
	return Directory{Config: adConfig(), Dial: func(Config, string) (Conn, error) { return f, nil }}
}

func lookup(f *fakeConn, login string) (Entry, error) {
	s, err := directory(f).Open()
	if err != nil {
		return Entry{}, err
	}
	defer s.Close()
	return s.Find(login)
}

func newFake() *fakeConn {
	return &fakeConn{service: adConfig().BindDN, servicePass: "secreto", people: map[string]string{anaDN: "Clave-del-dominio1"},
		entries: []*ldap.Entry{person(anaDN, "aperez", "Ana Pérez", "Ana.Perez@Empresa.cl")}}
}

func TestAuthenticateOK(t *testing.T) {
	f := newFake()
	e, err := directory(f).Authenticate("aperez", "Clave-del-dominio1")
	if err != nil {
		t.Fatal(err)
	}
	if e.DN != anaDN || e.Username != "aperez" || e.Name != "Ana Pérez" || e.Email != "ana.perez@empresa.cl" {
		t.Fatalf("entrada: %+v", e)
	}
	if len(f.binds) != 2 || f.binds[1] != anaDN {
		t.Fatalf("binds: %v (cuenta de servicio y después la persona)", f.binds)
	}
}

func TestAuthenticateRejects(t *testing.T) {
	cases := []struct {
		name     string
		password string
		setup    func(*fakeConn)
		want     error
	}{
		{"contraseña incorrecta", "otra", nil, ErrInvalidCredentials},
		{"no está", "Clave-del-dominio1", func(f *fakeConn) { f.entries = nil }, ErrNotFound},
		{"dos personas", "Clave-del-dominio1", func(f *fakeConn) {
			f.entries = append(f.entries, person("CN=Otra,DC=empresa,DC=local", "aperez", "Otra", "otra@empresa.cl"))
		}, ErrAmbiguous},
		{"límite de tamaño", "Clave-del-dominio1", func(f *fakeConn) {
			f.searchErr = ldap.NewError(ldap.LDAPResultSizeLimitExceeded, errors.New("size limit"))
		}, ErrAmbiguous},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			if c.setup != nil {
				c.setup(f)
			}
			if _, err := directory(f).Authenticate("aperez", c.password); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, quería %v", err, c.want)
			}
		})
	}
}

// Un bind sin contraseña es «anónimo» en muchos servidores y devuelve éxito:
// ni se llega a conectar.
func TestEmptyPasswordNeverReachesDirectory(t *testing.T) {
	dialed := false
	d := Directory{Config: adConfig(), Dial: func(Config, string) (Conn, error) { dialed = true; return newFake(), nil }}
	if _, err := d.Authenticate("aperez", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}
	if dialed {
		t.Fatal("con contraseña vacía no debe conectarse al directorio")
	}
}

func TestUnavailable(t *testing.T) {
	var ue *UnavailableError
	f := newFake()
	f.servicePass = "cambiada"
	if _, err := directory(f).Authenticate("aperez", "Clave-del-dominio1"); !errors.As(err, &ue) {
		t.Fatalf("cuenta de servicio rechazada: err = %v", err)
	}
	down := Directory{Config: adConfig(), Dial: func(Config, string) (Conn, error) { return nil, errors.New("connection refused") }}
	if _, err := down.Authenticate("aperez", "x"); !errors.As(err, &ue) {
		t.Fatalf("directorio caído: err = %v", err)
	}
	f = newFake()
	f.searchErr = ldap.NewError(ldap.ErrorNetwork, errors.New("reset"))
	if _, err := lookup(f, "aperez"); !errors.As(err, &ue) {
		t.Fatalf("búsqueda caída: err = %v", err)
	}
}

func TestFilterEscapesAndRestrictsToGroup(t *testing.T) {
	f := newFake()
	_, _ = lookup(f, "*)(sAMAccountName=*")
	if strings.Contains(f.lastFilter, "(sAMAccountName=*)") || !strings.Contains(f.lastFilter, `\2a\29\28sAMAccountName=\2a`) {
		t.Fatalf("lo tipeado no quedó escapado: %s", f.lastFilter)
	}
	c := adConfig()
	c.GroupDN = "CN=Bitacora,OU=Grupos,DC=empresa,DC=local"
	got := Filter(c, "ana@empresa.cl")
	want := "(&(&(objectCategory=person)(objectClass=user))(|(sAMAccountName=ana@empresa.cl)(mail=ana@empresa.cl))(memberOf=CN=Bitacora,OU=Grupos,DC=empresa,DC=local))"
	if got != want {
		t.Fatalf("filtro:\n got %s\nwant %s", got, want)
	}
	if _, err := ldap.CompileFilter(got); err != nil {
		t.Fatalf("el filtro no compila: %v", err)
	}
}

func TestValidate(t *testing.T) {
	if err := Validate(adConfig()); err != nil {
		t.Fatalf("configuración de AD válida: %v", err)
	}
	bad := map[string]func(*Config){
		"otro esquema":       func(c *Config) { c.URLs = append(c.URLs, "https://dc01") },
		"sin servidor":       func(c *Config) { c.URLs = []string{"ldaps://"} },
		"sin dirección":      func(c *Config) { c.URLs = nil },
		"grupos no es DN":    func(c *Config) { c.GroupBaseDN = "Grupos" },
		"sin base":           func(c *Config) { c.BaseDN = "" },
		"sin cuenta":         func(c *Config) { c.BindDN = "" },
		"filtro sin usuario": func(c *Config) { c.UserFilter = "(sAMAccountName=ana)" },
		"filtro roto":        func(c *Config) { c.UserFilter = "(sAMAccountName={usuario}" },
		"atributo raro":      func(c *Config) { c.EmailAttr = "mail)(x" },
		"grupo no es DN":     func(c *Config) { c.GroupDN = "Bitacora" },
		"CA no es PEM":       func(c *Config) { c.CAPEM = "hola" },
	}
	for name, mutate := range bad {
		c := adConfig()
		mutate(&c)
		if Validate(c) == nil {
			t.Errorf("%s: debió rechazarse", name)
		}
	}
	for flavor := range FlavorDefaults {
		c := Config{Flavor: flavor, URLs: []string{"ldap://dc01.empresa.local:389"}, BindDN: "svc@empresa.local", BaseDN: "DC=empresa,DC=local"}
		if err := Validate(c.WithDefaults()); err != nil {
			t.Fatalf("%s con lo mínimo: %v", flavor, err)
		}
	}
}

// Si el primer servidor no responde se usa el siguiente, y el que respondió
// queda primero la próxima vez.
func TestOpenUsesNextServer(t *testing.T) {
	c := adConfig()
	c.URLs = []string{"ldaps://caido", "ldaps://vivo"}
	var dialed []string
	d := Directory{Config: c, Dial: func(_ Config, u string) (Conn, error) {
		dialed = append(dialed, u)
		if u == "ldaps://caido" {
			return nil, errors.New("connection refused")
		}
		return newFake(), nil
	}}
	for range 2 {
		s, err := d.Open()
		if err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
	if got := strings.Join(dialed, " "); got != "ldaps://caido ldaps://vivo ldaps://vivo" {
		t.Fatalf("servidores probados: %s", got)
	}
	r := d.Check()
	// Como en Kudawiki: un servidor caído también es un error, aunque el otro ande.
	down, up := r.Servers[0], r.Servers[1]
	if r.OK || len(down.Steps) != 1 || down.Steps[0].Code != codeUnreach || up.Users == nil || *up.Users != 1 {
		t.Fatalf("probar conexión: %+v", r)
	}
	for _, s := range up.Steps {
		if s.Status == StatusFail {
			t.Fatalf("el servidor vivo no falla ningún paso: %+v", up.Steps)
		}
	}
	if names := len(up.Steps); names < 5 {
		t.Fatalf("pasos del servidor vivo: %+v", up.Steps)
	}
}

func TestCleanLogin(t *testing.T) {
	for in, want := range map[string]string{`EMPRESA\aperez `: "aperez", " aperez": "aperez", "ana@empresa.cl": "ana@empresa.cl"} {
		if got := CleanLogin(in); got != want {
			t.Errorf("%q: %q, quería %q", in, got, want)
		}
	}
}

type fakeThrottle struct{ left, refunds, resets int }

func (f *fakeThrottle) Take(string) bool { f.left--; return f.left >= 0 }
func (f *fakeThrottle) Refund(string)    { f.refunds++ }
func (f *fakeThrottle) Reset(string)     { f.resets++ }

// AD dice por qué rechazó; y pasado el límite no se le pregunta más, para no
// bloquear la cuenta del dominio.
func TestBindReasonsAndThrottle(t *testing.T) {
	f := newFake()
	th := &fakeThrottle{left: 3}
	d := directory(f)
	d.Throttle = th
	ad := func(code string) error {
		return ldap.NewError(ldap.LDAPResultInvalidCredentials, errors.New("80090308: LdapErr: DSID-0C09042A, comment: AcceptSecurityContext error, data "+code+", v3839"))
	}
	for _, c := range []struct {
		bind, want error
	}{{ad("773"), ErrPasswordExpired}, {ad("52e"), ErrInvalidCredentials}} {
		f.bindErr = c.bind
		if _, err := d.Authenticate("aperez", "x"); !errors.Is(err, c.want) {
			t.Fatalf("err = %v, quería %v", err, c.want)
		}
	}
	f.bindErr = ldap.NewError(ldap.ErrorNetwork, errors.New("reset"))
	var ue *UnavailableError
	if _, err := d.Authenticate("aperez", "x"); !errors.As(err, &ue) || th.refunds != 1 || th.resets != 1 {
		t.Fatalf("corte de red: %v %+v", err, th)
	}
	before := len(f.binds)
	if _, err := d.Authenticate("aperez", "x"); !errors.Is(err, ErrThrottled) || len(f.binds) != before+1 {
		t.Fatalf("pasado el límite: %v, binds %v", err, f.binds[before:])
	}
}

// Deshabilitada en el directorio no entra aunque la contraseña sea la correcta.
func TestDisabledNeverEnters(t *testing.T) {
	for attr, v := range map[string]string{"userAccountControl": "514", "nsAccountLock": "TRUE", "pwdAccountLockedTime": "000001010000Z"} {
		f := newFake()
		f.entries = []*ldap.Entry{ldap.NewEntry(anaDN, map[string][]string{"sAMAccountName": {"aperez"}, attr: {v}})}
		if _, err := directory(f).Authenticate("aperez", "Clave-del-dominio1"); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%s=%s: err = %v", attr, v, err)
		}
	}
}

// OpenLDAP: grupos dentro de grupos, en los dos sentidos y con un ciclo.
func TestNestedGroupsOpenLDAP(t *testing.T) {
	const ana, g1, g2 = "uid=ana,dc=empresa", "cn=g1,dc=empresa", "cn=g2,dc=empresa"
	members := map[string][]string{g1: {ana}, g2: {g1, "uid=baja,dc=empresa"}}
	f := &fakeConn{service: "cn=svc", servicePass: "secreto"}
	f.search = func(req *ldap.SearchRequest) (out []*ldap.Entry) {
		if strings.Contains(req.Filter, "(uid=*)") { // persona
			if strings.HasPrefix(req.BaseDN, "uid=") {
				out = append(out, ldap.NewEntry(req.BaseDN, map[string][]string{"uid": {strings.Split(req.BaseDN[4:], ",")[0]}}))
			}
			return out
		}
		for dn, m := range members {
			entry := ldap.NewEntry(dn, map[string][]string{"cn": {dn[3:5]}, "member": m})
			if req.Scope == ldap.ScopeBaseObject {
				if req.BaseDN == dn {
					out = append(out, entry)
				}
				continue
			}
			for _, v := range m {
				if strings.Contains(req.Filter, "(member="+v+")") {
					out = append(out, entry)
					break
				}
			}
		}
		return out
	}
	s := &Session{conn: f, c: Config{Flavor: FlavorOpenLDAP, BaseDN: "dc=empresa"}.WithDefaults()}
	members[g1] = append(members[g1], g2)
	groups, err := s.Groups(Entry{DN: ana, uid: "ana"})
	if err != nil || len(groups) != 2 || groups[0].Name != "g1" || groups[1].ID != g2 {
		t.Fatalf("grupos de ana: %+v %v", groups, err)
	}
	people, more, err := s.Members(Group{DN: g2})
	if err != nil || more || len(people) != 2 {
		t.Fatalf("gente de g2: %+v %v %v", people, more, err)
	}
}

func TestDialCode(t *testing.T) {
	for msg, want := range map[string]string{
		"LDAP Result Code 200: tls: failed to verify certificate: x509: certificate signed by unknown authority": codeTLSCA,
		"StartTLS falló: x509: certificate is valid for dc01, not dc02":                                          codeTLSName,
		"tls: failed to verify certificate: x509: certificate has expired or is not yet valid":                   codeTLSExpired,
		"dial tcp 10.0.0.1:636: i/o timeout":                                                                     codeUnreach,
		"LDAP Result Code 200 \"Network Error\": tls: first record does not look like a TLS handshake":           codeTLS,
	} {
		if got := dialCode(errors.New(msg)); got != want {
			t.Errorf("%q: %s, quería %s", msg, got, want)
		}
	}
}

// El Root DSE dice qué directorio es, como en Kudawiki.
func TestRootDSESuggestion(t *testing.T) {
	f := &fakeConn{search: func(req *ldap.SearchRequest) []*ldap.Entry {
		if req.BaseDN != "" {
			return nil
		}
		return []*ldap.Entry{ldap.NewEntry("", map[string][]string{"supportedCapabilities": {"1.2.840.113556.1.4.800"}})}
	}}
	if s := rootDSE(f); s == nil || s.Flavor != FlavorAD || s.IDAttr != "objectGUID" {
		t.Fatalf("AD: %+v", s)
	}
	f.search = func(*ldap.SearchRequest) []*ldap.Entry {
		return []*ldap.Entry{ldap.NewEntry("", map[string][]string{"objectClass": {"top", "OpenLDAProotDSE"}})}
	}
	if s := rootDSE(f); s == nil || s.Flavor != FlavorOpenLDAP || s.IDAttr != "entryUUID" {
		t.Fatalf("OpenLDAP: %+v", s)
	}
	if got := readableID("objectGUID", []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}); got != "04030201-0605-0807-090a-0b0c0d0e0f10" {
		t.Fatalf("objectGUID legible: %s", got)
	}
}
