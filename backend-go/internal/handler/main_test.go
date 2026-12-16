package handler

import "github.com/athomo001/Bitacora-OPS/backend-go/internal/netguard"

// Los servidores falsos de las pruebas corren en esta misma máquina.
func init() { netguard.AllowLoopback = true }
