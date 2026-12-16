// Package ldapauth habla con un LDAP / Active Directory (spec/20): valida
// contraseñas, lee nombre, correo y grupos, y busca grupos para las reglas.
// Nunca escribe en el directorio. Sin DB ni HTTP; la conexión se reemplaza en
// las pruebas (Directory.Dial).
package ldapauth

import (
	"cmp"
	"crypto/x509"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// Placeholder es lo que el filtro de usuario reemplaza por lo que se tipeó.
const Placeholder = "{usuario}"

// maxLogin: más largo que esto no es un usuario ni un correo.
const maxLogin = 256

// Tipos de directorio: deciden lo que se usa en los campos que quedan vacíos.
const (
	FlavorAD       = "ad"
	FlavorOpenLDAP = "openldap"
	FlavorOther    = "other"
)

// Config es la conexión guardada en ldap_config, con la contraseña de la
// cuenta de servicio ya descifrada.
type Config struct {
	Flavor       string
	URLs         []string // se usa el primero que responde
	VerifyTLS    bool
	CAPEM        string
	BindDN       string
	BindPassword string
	BaseDN       string
	GroupBaseDN  string // vacío = la misma de las personas
	UserFilter   string
	UsernameAttr string
	NameAttr     string
	EmailAttr    string
	IDAttr       string
	GroupDN      string
	Timeout      time.Duration
}

// Defaults es lo que usa cada tipo de directorio en los campos vacíos.
type Defaults struct {
	UserFilter   string `json:"userFilter"`
	UsernameAttr string `json:"usernameAttr"`
	NameAttr     string `json:"nameAttr"`
	EmailAttr    string `json:"emailAttr"`
	IDAttr       string `json:"idAttr"`
}

var uidDefaults = Defaults{UserFilter: "(uid={usuario})", UsernameAttr: "uid", NameAttr: "cn", EmailAttr: "mail", IDAttr: "entryUUID"}

// FlavorDefaults, por tipo de directorio.
var FlavorDefaults = map[string]Defaults{
	FlavorAD: {UserFilter: "(|(sAMAccountName={usuario})(userPrincipalName={usuario}))", UsernameAttr: "sAMAccountName",
		NameAttr: "displayName", EmailAttr: "mail", IDAttr: "objectGUID"},
	FlavorOpenLDAP: uidDefaults,
	FlavorOther:    uidDefaults,
}

// WithDefaults completa los campos vacíos con los del tipo de directorio.
func (c Config) WithDefaults() Config {
	d, ok := FlavorDefaults[c.Flavor]
	if !ok {
		c.Flavor, d = FlavorAD, FlavorDefaults[FlavorAD]
	}
	c.UserFilter = cmp.Or(c.UserFilter, d.UserFilter)
	c.UsernameAttr = cmp.Or(c.UsernameAttr, d.UsernameAttr)
	c.NameAttr = cmp.Or(c.NameAttr, d.NameAttr)
	c.EmailAttr = cmp.Or(c.EmailAttr, d.EmailAttr)
	c.IDAttr = cmp.Or(c.IDAttr, d.IDAttr)
	c.GroupBaseDN = cmp.Or(c.GroupBaseDN, c.BaseDN)
	return c
}

// Entry es la persona que encontró el directorio.
type Entry struct {
	DN       string `json:"dn"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	// ID es su identidad fija (objectGUID, entryUUID): no cambia si la mueven.
	// Vacío si el directorio no la da.
	ID string `json:"-"`
	// Enabled: false si la cuenta está deshabilitada en el directorio.
	Enabled bool `json:"enabled"`
	uid     string
}

// Key identifica a la persona aunque el directorio no dé una identidad fija.
func (e Entry) Key() string { return cmp.Or(e.ID, strings.ToLower(e.DN)) }

// Group es un grupo del directorio. ID es su identidad fija o, si no hay, su DN.
type Group struct {
	ID   string `json:"id"`
	DN   string `json:"dn"`
	Name string `json:"name"`
}

var (
	// ErrNotFound: nadie con ese usuario o correo (o no está en el grupo permitido).
	ErrNotFound = errors.New("la persona no está en el directorio o no está en el grupo permitido")
	// ErrAmbiguous: el filtro encuentra a más de una persona.
	ErrAmbiguous = errors.New("el filtro de usuario encuentra a más de una persona")
	// ErrInvalidCredentials: el directorio rechazó la contraseña.
	ErrInvalidCredentials = errors.New("el directorio rechazó la contraseña")
	// ErrPasswordExpired: la contraseña es la correcta, pero venció o el
	// dominio exige cambiarla antes de usarla.
	ErrPasswordExpired = errors.New("la contraseña del dominio venció o hay que cambiarla")
	// ErrThrottled: demasiados intentos seguidos con esa persona; no se le
	// preguntó al directorio para no bloquear su cuenta del dominio.
	ErrThrottled = errors.New("demasiados intentos seguidos con esa cuenta del dominio")
	// ErrGroupNotFound: el grupo ya no está donde se buscan los grupos.
	ErrGroupNotFound = errors.New("ese grupo ya no está en el directorio")
)

// UnavailableError: no se pudo consultar el directorio (red, TLS o la
// cuenta de servicio). No dice nada de la contraseña de la persona.
type UnavailableError struct{ Err error }

func (e *UnavailableError) Error() string {
	return "no se pudo consultar el directorio: " + e.Err.Error()
}
func (e *UnavailableError) Unwrap() error { return e.Err }

func unavailable(err error) error { return &UnavailableError{Err: err} }

var attrName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*$`)

// Validate revisa la configuración (ya con sus valores por defecto) antes de
// guardarla: servidores con TLS, filtro con {usuario} y atributos válidos.
func Validate(c Config) error {
	if len(c.URLs) == 0 {
		return errors.New("falta la dirección del servidor (por ejemplo ldaps://dc01.empresa.local)")
	}
	for _, raw := range c.URLs {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return errors.New("la dirección del servidor no es válida: " + raw + " (por ejemplo ldaps://dc01.empresa.local)")
		}
		if s := strings.ToLower(u.Scheme); s != "ldaps" && s != "ldap" {
			return errors.New("la dirección empieza con ldaps:// o ldap://: " + raw)
		}
	}
	if strings.TrimSpace(c.BaseDN) == "" {
		return errors.New("falta dónde están las personas (por ejemplo DC=empresa,DC=local)")
	}
	if _, err := ldap.ParseDN(c.BaseDN); err != nil {
		return errors.New("donde están las personas no es un DN válido")
	}
	if _, err := ldap.ParseDN(c.GroupBaseDN); err != nil {
		return errors.New("donde están los grupos no es un DN válido")
	}
	if strings.TrimSpace(c.BindDN) == "" {
		return errors.New("falta la cuenta de servicio (DN o usuario@dominio)")
	}
	if !strings.Contains(c.UserFilter, Placeholder) {
		return errors.New("el filtro de usuario debe incluir " + Placeholder)
	}
	if _, err := ldap.CompileFilter(strings.ReplaceAll(c.UserFilter, Placeholder, "x")); err != nil {
		return errors.New("el filtro de usuario no es un filtro LDAP válido")
	}
	for _, a := range []string{c.UsernameAttr, c.NameAttr, c.EmailAttr, c.IDAttr} {
		if !attrName.MatchString(a) {
			return errors.New("los atributos de usuario, nombre, correo e identificador son nombres LDAP (por ejemplo sAMAccountName, displayName, mail, objectGUID)")
		}
	}
	if strings.TrimSpace(c.GroupDN) != "" {
		if _, err := ldap.ParseDN(c.GroupDN); err != nil {
			return errors.New("el grupo permitido no es un DN válido")
		}
	}
	if strings.TrimSpace(c.CAPEM) != "" && !x509.NewCertPool().AppendCertsFromPEM([]byte(c.CAPEM)) {
		return errors.New("el certificado de la autoridad no es un PEM válido")
	}
	return nil
}

// CleanLogin quita los espacios y el dominio de «EMPRESA\usuario».
func CleanLogin(login string) string {
	return strings.TrimSpace(login[strings.LastIndex(login, `\`)+1:])
}

// Filter arma la búsqueda de lo que se tipeó: por el filtro de usuario o
// por correo, y solo dentro del grupo permitido si hay uno. Lo tipeado va
// escapado (RFC 4515): «*)(cn=*» no amplía la búsqueda.
func Filter(c Config, login string) string {
	v := ldap.EscapeFilter(login)
	f := "(|" + strings.ReplaceAll(c.UserFilter, Placeholder, v) + "(" + c.EmailAttr + "=" + v + "))"
	if g := strings.TrimSpace(c.GroupDN); g != "" {
		f += "(memberOf=" + ldap.EscapeFilter(g) + ")"
	}
	return "(&" + c.personFilter() + f + ")"
}

func (c Config) personFilter() string {
	if c.Flavor == FlavorAD {
		return "(&(objectCategory=person)(objectClass=user))"
	}
	return "(" + c.UsernameAttr + "=*)"
}

func (c Config) groupFilter() string {
	if c.Flavor == FlavorAD {
		return "(objectCategory=group)"
	}
	return "(|(objectClass=groupOfNames)(objectClass=groupOfUniqueNames)(objectClass=posixGroup)(objectClass=group))"
}
