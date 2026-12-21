// Package netguard corta las salidas a direcciones que un administrador nunca
// necesita configurar: la propia máquina y los metadatos de la nube (que
// entregan credenciales). La red interna sigue permitida: ahí viven GLPI, el
// SIEM y los servicios de complementos.
package netguard

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// AllowLoopback deja conectar a esta misma máquina. Lo enciende main al
// arrancar si PUBLIC_BASE_URL es local (desarrollo), y las pruebas.
var AllowLoopback bool

// Metadatos de la nube que no están en el rango link-local.
var metadataAddrs = []netip.Addr{
	netip.MustParseAddr("fd00:ec2::254"),   // AWS por IPv6
	netip.MustParseAddr("100.100.100.200"), // Alibaba
}

func blocked(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if ip.IsLinkLocalUnicast() { // 169.254.169.254 y fe80::/10
		return true
	}
	for _, m := range metadataAddrs {
		if ip == m {
			return true
		}
	}
	return !AllowLoopback && (ip.IsLoopback() || ip.IsUnspecified())
}

// control corre con la IP ya resuelta, justo antes de conectar: un nombre que
// apunta a una dirección bloqueada tampoco pasa.
func control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("dirección inválida %q: %w", address, err)
	}
	if blocked(ap.Addr()) {
		return fmt.Errorf("no se permite conectar a %s: es esta misma máquina o un servicio interno de la nube", ap.Addr())
	}
	return nil
}

// Dialer es un net.Dialer que respeta el bloqueo.
func Dialer(timeout time.Duration) *net.Dialer {
	return &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second, Control: control}
}

// Transport es una copia de http.DefaultTransport que respeta el bloqueo.
func Transport() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = Dialer(30 * time.Second).DialContext
	// Con proxy, Control solo vería la IP del proxy y no la del destino (S-45).
	tr.Proxy = nil
	return tr
}
