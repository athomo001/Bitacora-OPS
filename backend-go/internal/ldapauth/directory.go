package ldapauth

import (
	"cmp"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/go-ldap/ldap/v3"
)

const (
	pageSize = 500
	// maxDepth: cuántos niveles de grupos dentro de grupos se siguen fuera de
	// AD (AD los resuelve solo).
	maxDepth = 10
	// MaxMembers: fuera de AD, hasta cuántos miembros se recorren de un grupo.
	MaxMembers = 10_000
	// groupResults: cuántos grupos muestra una búsqueda.
	groupResults = 20
	// inChain es la regla de AD que sigue los grupos anidados en una consulta.
	inChain = ":1.2.840.113556.1.4.1941:="
)

// Conn es lo que se usa de una conexión (*ldap.Conn lo cumple).
type Conn interface {
	Bind(username, password string) error
	Search(*ldap.SearchRequest) (*ldap.SearchResult, error)
	SearchWithPaging(*ldap.SearchRequest, uint32) (*ldap.SearchResult, error)
	Close() error
}

// Throttle limita los intentos de contraseña por persona (por su DN): el
// directorio bloquea la cuenta del dominio si falla muchas veces seguidas.
type Throttle interface {
	Take(dn string) bool
	Refund(dn string) // no se llegó a probar la contraseña
	Reset(dn string)  // la contraseña era la correcta
}

// Directory consulta el directorio configurado.
type Directory struct {
	Config Config
	// Dial abre la conexión con un servidor (nil = la real, con TLS).
	Dial     func(Config, string) (Conn, error)
	Throttle Throttle
}

// lastGood es el último servidor que respondió: se prueba primero, para no
// esperar al caído en cada ingreso.
var lastGood atomic.Value

// Session es una conexión abierta con la cuenta de servicio.
type Session struct {
	c    Config
	conn Conn
	url  string // el servidor que respondió
}

func (s *Session) Close() { _ = s.conn.Close() }

func (d Directory) dial(url string) (Conn, error) {
	if d.Dial != nil {
		return d.Dial(d.Config, url)
	}
	return dialTLS(d.Config, url)
}

// Open entra con la cuenta de servicio en el primer servidor que responde.
func (d Directory) Open() (*Session, error) {
	urls := slices.Clone(d.Config.URLs)
	if last, ok := lastGood.Load().(string); ok && slices.Contains(urls, last) {
		urls = append([]string{last}, slices.DeleteFunc(urls, func(u string) bool { return u == last })...)
	}
	err := errors.New("no hay ningún servidor configurado")
	for _, u := range urls {
		var conn Conn
		if conn, err = d.dial(u); err != nil {
			continue
		}
		s := &Session{c: d.Config, conn: conn, url: u}
		if err = s.serviceBind(); err != nil {
			s.Close()
			continue
		}
		lastGood.Store(u)
		return s, nil
	}
	return nil, unavailable(err)
}

func (s *Session) serviceBind() error {
	if s.c.BindPassword == "" {
		return errors.New("falta la contraseña de la cuenta de servicio")
	}
	if err := s.conn.Bind(s.c.BindDN, s.c.BindPassword); err != nil {
		return errors.New("el directorio rechazó la cuenta de servicio: " + err.Error())
	}
	return nil
}

// Authenticate busca a la persona y valida su contraseña con un bind con su DN.
func (d Directory) Authenticate(login, password string) (Entry, error) {
	e, _, err := d.authenticate(login, password, false)
	return e, err
}

// AuthenticateWithGroups devuelve además sus grupos (nil si no se pudieron leer).
func (d Directory) AuthenticateWithGroups(login, password string) (Entry, []Group, error) {
	return d.authenticate(login, password, true)
}

func (d Directory) authenticate(login, password string, withGroups bool) (Entry, []Group, error) {
	// Muchos servidores toman un bind sin contraseña como anónimo y lo dan
	// por bueno: se corta antes de llegar al directorio.
	if password == "" {
		return Entry{}, nil, ErrInvalidCredentials
	}
	s, err := d.Open()
	if err != nil {
		return Entry{}, nil, err
	}
	defer s.Close()
	e, err := s.Find(login)
	if err != nil {
		return Entry{}, nil, err
	}
	if err := d.bindPerson(s.conn, e.DN, password); err != nil {
		return Entry{}, nil, err
	}
	if !e.Enabled {
		return Entry{}, nil, ErrInvalidCredentials
	}
	var groups []Group
	if withGroups {
		// La conexión quedó como la persona: los grupos los lee la de servicio.
		if err := s.serviceBind(); err == nil {
			groups, err = s.Groups(e)
			if err != nil {
				groups = nil
			}
		}
	}
	return e, groups, nil
}

// VerifyDN valida la contraseña de alguien ya vinculado, directo con su DN
// (por ejemplo, para desactivar su verificación en dos pasos).
func (d Directory) VerifyDN(dn, password string) error {
	if password == "" {
		return ErrInvalidCredentials
	}
	s, err := d.Open()
	if err != nil {
		return err
	}
	defer s.Close()
	return d.bindPerson(s.conn, dn, password)
}

// adCode es el motivo que AD agrega a «credenciales inválidas».
var adCode = regexp.MustCompile(`data ([0-9a-fA-F]+)`)

// bindPerson: el bind con el DN de la persona. Un rechazo del servidor es
// contraseña incorrecta (o cuenta deshabilitada); un corte de red, no.
func (d Directory) bindPerson(conn Conn, dn, password string) error {
	if d.Throttle != nil && !d.Throttle.Take(dn) {
		return ErrThrottled
	}
	err := conn.Bind(dn, password)
	var le *ldap.Error
	switch {
	case err == nil:
	case errors.As(err, &le) && !slices.Contains([]uint16{ldap.ErrorNetwork, ldap.LDAPResultBusy, ldap.LDAPResultUnavailable}, le.ResultCode):
		// 532 (venció) y 773 (hay que cambiarla): AD solo los dice si la
		// contraseña era la correcta, así que contarlo no ayuda a adivinarla.
		m := adCode.FindStringSubmatch(err.Error())
		if d.Config.Flavor != FlavorAD || m == nil || (m[1] != "532" && m[1] != "773") {
			return ErrInvalidCredentials
		}
		err = ErrPasswordExpired
	default:
		if d.Throttle != nil {
			d.Throttle.Refund(dn)
		}
		return unavailable(err)
	}
	if d.Throttle != nil {
		d.Throttle.Reset(dn)
	}
	return err
}

func (c Config) personAttrs() []string {
	// Los tres últimos dicen si está deshabilitada, en AD, 389 DS / FreeIPA y OpenLDAP.
	return []string{c.UsernameAttr, c.NameAttr, c.EmailAttr, c.IDAttr, "uid", "userAccountControl", "nsAccountLock", "pwdAccountLockedTime"}
}

func (c Config) person(e *ldap.Entry) Entry {
	get := func(a string) string { return strings.TrimSpace(e.GetEqualFoldAttributeValue(a)) }
	uac, _ := strconv.ParseInt(get("userAccountControl"), 10, 64)
	return Entry{
		DN: e.DN, Username: get(c.UsernameAttr), Name: get(c.NameAttr), Email: strings.ToLower(get(c.EmailAttr)), ID: c.identity(e), uid: get("uid"),
		// 000001010000Z es el bloqueo sin fecha de término; con otra fecha, es temporal.
		Enabled: uac&2 == 0 && !strings.EqualFold(get("nsAccountLock"), "true") && !strings.HasPrefix(get("pwdAccountLockedTime"), "000001010000"),
	}
}

// identity: objectGUID es binario, se guarda en hexadecimal; los demás, texto.
func (c Config) identity(e *ldap.Entry) string {
	if strings.EqualFold(c.IDAttr, "objectGUID") {
		return hex.EncodeToString(e.GetEqualFoldRawAttributeValue(c.IDAttr))
	}
	return strings.TrimSpace(e.GetEqualFoldAttributeValue(c.IDAttr))
}

func (c Config) group(e *ldap.Entry) Group {
	return Group{ID: cmp.Or(c.identity(e), e.DN), DN: e.DN, Name: cmp.Or(strings.TrimSpace(e.GetEqualFoldAttributeValue("cn")), e.DN)}
}

func (s *Session) request(base string, scope, limit int, filter string, attrs ...string) *ldap.SearchRequest {
	return ldap.NewSearchRequest(base, scope, ldap.NeverDerefAliases, limit, int(s.c.Timeout.Seconds()), false, filter, attrs, nil)
}

// one busca exactamente una persona.
func (s *Session) one(req *ldap.SearchRequest) (Entry, error) {
	res, err := s.conn.Search(req)
	switch {
	case ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded):
		return Entry{}, ErrAmbiguous
	case ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject):
		if req.Scope == ldap.ScopeBaseObject {
			return Entry{}, ErrNotFound
		}
		return Entry{}, unavailable(errors.New("la base de búsqueda no existe en el directorio"))
	case err != nil:
		return Entry{}, unavailable(err)
	case len(res.Entries) == 0:
		return Entry{}, ErrNotFound
	case len(res.Entries) > 1:
		return Entry{}, ErrAmbiguous
	}
	return s.c.person(res.Entries[0]), nil
}

// Find busca a una persona por su usuario o su correo.
func (s *Session) Find(login string) (Entry, error) {
	login = CleanLogin(login)
	if login == "" || len(login) > maxLogin {
		return Entry{}, ErrNotFound
	}
	return s.one(s.request(s.c.BaseDN, ldap.ScopeWholeSubtree, 2, Filter(s.c, login), s.c.personAttrs()...))
}

// FindByID busca a alguien ya vinculado: por su identidad fija (pudo cambiar
// de carpeta) o, si no se guardó, por su DN.
func (s *Session) FindByID(id, dn string) (Entry, error) {
	if id == "" {
		return s.one(s.request(dn, ldap.ScopeBaseObject, 2, "(objectClass=*)", s.c.personAttrs()...))
	}
	return s.one(s.request(s.c.BaseDN, ldap.ScopeWholeSubtree, 2, s.c.idFilter(id), s.c.personAttrs()...))
}

func (c Config) idFilter(id string) string {
	if strings.EqualFold(c.IDAttr, "objectGUID") {
		var b strings.Builder
		for i := 0; i+1 < len(id); i += 2 {
			b.WriteString(`\` + ldap.EscapeFilter(id[i:i+2]))
		}
		return "(objectGUID=" + b.String() + ")"
	}
	return "(" + c.IDAttr + "=" + ldap.EscapeFilter(id) + ")"
}

// SearchGroups: los primeros grupos cuyo nombre contiene q. more: hay otros.
func (s *Session) SearchGroups(q string) (groups []Group, more bool, err error) {
	name := "(cn=*)"
	if q = strings.TrimSpace(q); q != "" {
		name = "(cn=*" + ldap.EscapeFilter(q) + "*)"
	}
	res, err := s.conn.Search(s.request(s.c.GroupBaseDN, ldap.ScopeWholeSubtree, groupResults, "(&"+s.c.groupFilter()+name+")", "cn", s.c.IDAttr))
	if ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) {
		more, err = true, nil
	}
	if err != nil {
		return nil, false, unavailable(err)
	}
	groups = []Group{}
	for _, e := range res.Entries {
		groups = append(groups, s.c.group(e))
	}
	sortGroups(groups)
	return groups, more, nil
}

func sortGroups(g []Group) {
	slices.SortFunc(g, func(a, b Group) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
}

// Group busca un grupo por su identidad: no se le cree al navegador su nombre ni su DN.
func (s *Session) Group(id string) (Group, error) {
	attrs := []string{"cn", s.c.IDAttr}
	req := s.request(s.c.GroupBaseDN, ldap.ScopeWholeSubtree, 2, "(&"+s.c.groupFilter()+s.c.idFilter(id)+")", attrs...)
	if strings.Contains(id, "=") { // sin identidad fija, es su DN
		dn, err := ldap.ParseDN(id)
		root, rootErr := ldap.ParseDN(s.c.GroupBaseDN)
		if err != nil || rootErr != nil || !root.AncestorOfFold(dn) {
			return Group{}, ErrGroupNotFound
		}
		req = s.request(id, ldap.ScopeBaseObject, 2, s.c.groupFilter(), attrs...)
	}
	res, err := s.conn.Search(req)
	if ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
		return Group{}, ErrGroupNotFound
	}
	if err != nil {
		return Group{}, unavailable(err)
	}
	if len(res.Entries) != 1 {
		return Group{}, ErrGroupNotFound
	}
	return s.c.group(res.Entries[0]), nil
}

// Groups son los grupos de una persona, también los heredados (grupos dentro
// de grupos). shortcut: en AD no sale su grupo primario (normalmente
// «Usuarios del dominio»); si alguien pide una regla con él, sumarlo por
// primaryGroupID.
func (s *Session) Groups(e Entry) ([]Group, error) {
	if s.c.Flavor == FlavorAD {
		return s.groups("(member" + inChain + ldap.EscapeFilter(e.DN) + ")")
	}
	out := []Group{}
	seen := map[string]bool{}
	terms := memberTerms(e.DN)
	if e.uid != "" {
		terms += "(memberUid=" + ldap.EscapeFilter(e.uid) + ")"
	}
	for depth := 0; depth < maxDepth && terms != ""; depth++ {
		found, err := s.groups("(|" + terms + ")")
		if err != nil {
			return nil, err
		}
		terms = ""
		for _, g := range found {
			if key := strings.ToLower(g.DN); !seen[key] {
				seen[key] = true
				out = append(out, g)
				terms += memberTerms(g.DN)
			}
		}
	}
	sortGroups(out)
	return out, nil
}

func memberTerms(dn string) string {
	v := ldap.EscapeFilter(dn)
	return "(member=" + v + ")(uniqueMember=" + v + ")"
}

func (s *Session) groups(cond string) ([]Group, error) {
	res, err := s.conn.SearchWithPaging(s.request(s.c.GroupBaseDN, ldap.ScopeWholeSubtree, 0, "(&"+s.c.groupFilter()+cond+")", "cn", s.c.IDAttr), pageSize)
	if err != nil {
		return nil, unavailable(err)
	}
	out := make([]Group, 0, len(res.Entries))
	for _, e := range res.Entries {
		out = append(out, s.c.group(e))
	}
	sortGroups(out)
	return out, nil
}

// Members: la gente del grupo, directa o por grupos dentro de él, también la
// deshabilitada. more: el grupo es demasiado grande y la lista quedó cortada.
func (s *Session) Members(g Group) (people []Entry, more bool, err error) {
	seen := map[string]bool{}
	add := func(base string, scope int, cond string) (int, error) {
		res, err := s.conn.SearchWithPaging(s.request(base, scope, 0, "(&"+s.c.personFilter()+cond+")", s.c.personAttrs()...), pageSize)
		if ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
			return 0, nil
		}
		if err != nil {
			return 0, unavailable(err)
		}
		for _, e := range res.Entries {
			if p := s.c.person(e); !seen[p.Key()] {
				seen[p.Key()] = true
				people = append(people, p)
			}
		}
		return len(res.Entries), nil
	}
	if s.c.Flavor == FlavorAD {
		_, err := add(s.c.BaseDN, ldap.ScopeWholeSubtree, "(memberOf"+inChain+ldap.EscapeFilter(g.DN)+")")
		return people, false, err
	}
	root, err := ldap.ParseDN(s.c.BaseDN)
	if err != nil {
		return nil, false, unavailable(err)
	}
	visited := map[string]bool{strings.ToLower(g.DN): true}
	queue := []string{g.DN}
	for depth := 0; depth < maxDepth && len(queue) > 0; depth++ {
		var next []string
		for _, dn := range queue {
			res, err := s.conn.Search(s.request(dn, ldap.ScopeBaseObject, 1, s.c.groupFilter(), "member", "uniqueMember", "memberUid"))
			if ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
				continue
			}
			if err != nil {
				return nil, false, unavailable(err)
			}
			for _, e := range res.Entries {
				for _, uid := range e.GetEqualFoldAttributeValues("memberUid") {
					if len(seen) >= MaxMembers {
						return people, true, nil
					}
					if _, err := add(s.c.BaseDN, ldap.ScopeWholeSubtree, "(uid="+ldap.EscapeFilter(uid)+")"); err != nil {
						return nil, false, err
					}
				}
				for _, m := range append(e.GetEqualFoldAttributeValues("member"), e.GetEqualFoldAttributeValues("uniqueMember")...) {
					if visited[strings.ToLower(m)] {
						continue
					}
					visited[strings.ToLower(m)] = true
					if len(visited) > MaxMembers {
						return people, true, nil
					}
					// Cada miembro es una persona o un grupo: si no es persona, se sigue como grupo.
					found := 0
					if mdn, err := ldap.ParseDN(m); err == nil && root.AncestorOfFold(mdn) {
						if found, err = add(m, ldap.ScopeBaseObject, ""); err != nil {
							return nil, false, err
						}
					}
					if found == 0 {
						next = append(next, m)
					}
				}
			}
		}
		queue = next
	}
	return people, false, nil
}

// tlsConfig: verifica el certificado salvo que se apague a propósito; la CA
// propia se suma a las del sistema.
func tlsConfig(c Config, host string) (*tls.Config, error) {
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: !c.VerifyTLS} //nolint:gosec // apagar la verificación es una opción explícita del admin, como en GLPI
	if pem := strings.TrimSpace(c.CAPEM); pem != "" {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM([]byte(pem)) {
			return nil, errors.New("el certificado de la autoridad no es un PEM válido")
		}
		cfg.RootCAs = pool
	}
	return cfg, nil
}

// dialTimeout: un servidor vivo de la red contesta en milisegundos; esperar
// más por uno apagado solo demora el ingreso.
const dialTimeout = 3 * time.Second

// dialTLS abre la conexión, siempre cifrada: ldaps:// o ldap:// con StartTLS.
func dialTLS(c Config, raw string) (Conn, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	tc, err := tlsConfig(c, u.Hostname())
	if err != nil {
		return nil, err
	}
	conn, err := ldap.DialURL(raw, ldap.DialWithDialer(&net.Dialer{Timeout: min(c.Timeout, dialTimeout)}), ldap.DialWithTLSConfig(tc))
	if err != nil {
		return nil, err
	}
	conn.SetTimeout(c.Timeout)
	if strings.EqualFold(u.Scheme, "ldap") {
		if err := conn.StartTLS(tc); err != nil {
			_ = conn.Close()
			return nil, errors.New("StartTLS falló: " + err.Error())
		}
	}
	return conn, nil
}

// Inspection es lo que «Probar un usuario» muestra de una persona: además de
// lo que se usa al entrar, el filtro, los nombres de sus atributos (nunca sus
// valores) y los que faltan de los que se usan.
type Inspection struct {
	Entry      Entry
	Filter     string
	Server     string
	Attributes []string
	Missing    []string
	// ID: su identificador fijo, legible (objectGUID con guiones).
	ID string
	// DNs: con ErrAmbiguous, a quiénes encuentra el filtro.
	DNs []string
}

// Inspect busca a una persona como al entrar, sin su contraseña.
func (s *Session) Inspect(login string) (Inspection, error) {
	login = CleanLogin(login)
	in := Inspection{Filter: Filter(s.c, login), Server: s.url, Attributes: []string{}, Missing: []string{}}
	if login == "" || len(login) > maxLogin {
		return in, ErrNotFound
	}
	res, err := s.conn.Search(s.request(s.c.BaseDN, ldap.ScopeWholeSubtree, 2, in.Filter, append([]string{"*"}, s.c.personAttrs()...)...))
	more := ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded)
	switch {
	case ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject):
		return in, unavailable(errors.New("la base de búsqueda no existe en el directorio"))
	case err != nil && !more:
		return in, unavailable(err)
	case res == nil || len(res.Entries) == 0:
		return in, ErrNotFound
	case more || len(res.Entries) > 1:
		for _, e := range res.Entries {
			in.DNs = append(in.DNs, e.DN)
		}
		return in, ErrAmbiguous
	}
	e := res.Entries[0]
	in.Entry = s.c.person(e)
	for _, a := range e.Attributes {
		if !slices.ContainsFunc(in.Attributes, func(n string) bool { return strings.EqualFold(n, a.Name) }) {
			in.Attributes = append(in.Attributes, a.Name)
		}
	}
	slices.SortFunc(in.Attributes, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	for _, a := range []string{s.c.UsernameAttr, s.c.NameAttr, s.c.EmailAttr, s.c.IDAttr} {
		if e.GetEqualFoldAttributeValue(a) == "" && len(e.GetEqualFoldRawAttributeValue(a)) == 0 {
			in.Missing = append(in.Missing, a)
		}
	}
	in.ID = readableID(s.c.IDAttr, e.GetEqualFoldRawAttributeValue(s.c.IDAttr))
	return in, nil
}

// readableID: objectGUID son 16 bytes con los tres primeros grupos al revés;
// los demás directorios lo guardan como texto.
func readableID(attr string, v []byte) string {
	switch {
	case len(v) == 0:
		return ""
	case strings.EqualFold(attr, "objectGUID") && len(v) == 16:
		return hex.EncodeToString([]byte{v[3], v[2], v[1], v[0]}) + "-" + hex.EncodeToString([]byte{v[5], v[4]}) + "-" +
			hex.EncodeToString([]byte{v[7], v[6]}) + "-" + hex.EncodeToString(v[8:10]) + "-" + hex.EncodeToString(v[10:])
	case utf8.Valid(v):
		return string(v)
	}
	return hex.EncodeToString(v)
}
