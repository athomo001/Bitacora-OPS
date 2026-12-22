package legacyetl

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"sort"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

var nonUserChars = regexp.MustCompile(`[^a-z0-9._-]+`)

// ghostEmail arma un correo que nunca recibe nada (.invalid está reservado, RFC 2606).
func ghostEmail(username string) string {
	slug := strings.Trim(nonUserChars.ReplaceAllString(strings.ToLower(username), "-"), "-")
	if slug == "" {
		slug = "usuario"
	}
	return slug + "@usuario-eliminado.invalid"
}

// migrateGhostAuthors conserva el historial de quien ya no existe en el legacy.
// Una entrada o un check guarda el id y el nombre de su autor; si ese usuario se
// borró después, la exportación no lo trae y el historial se perdía. Aquí cada
// autor ausente que dejó su nombre se crea como usuario DESACTIVADO, sin
// permisos y con una contraseña al azar que nadie conoce: aparece como autor
// del historial y no puede entrar. Solo entradas y checklists lo usan (m.ghosts):
// guardias, dotación y notas siguen descartando a quien no existe.
func (m *Migrator) migrateGhostAuthors(ctx context.Context) error {
	var entries []struct {
		CreatedBy         string `json:"createdBy"`
		CreatedByUsername string `json:"createdByUsername"`
	}
	var checks []struct {
		UserID   string `json:"userId"`
		Username string `json:"username"`
	}
	if err := m.ex.Decode("entries", &entries); err != nil {
		return err
	}
	if err := m.ex.Decode("checks", &checks); err != nil {
		return err
	}
	missing := map[string]string{} // id del legacy → nombre
	count := map[string]int{}
	add := func(id, name string) {
		name = strings.TrimSpace(name)
		if _, ok := m.users[id]; id == "" || ok {
			return
		}
		count[id]++
		if name != "" {
			missing[id] = name
		}
	}
	for _, e := range entries {
		add(e.CreatedBy, e.CreatedByUsername)
	}
	for _, c := range checks {
		add(c.UserID, c.Username)
	}
	step := newStep("autores que ya no existen", len(count))
	m.rep.Steps = append(m.rep.Steps, step)

	taken := map[string]bool{}
	rows, err := m.tx.Query(ctx, `SELECT lower(username), lower(email) FROM users`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var u, e string
		if err := rows.Scan(&u, &e); err != nil {
			rows.Close()
			return err
		}
		taken[u], taken[e] = true, true
	}
	rows.Close()

	ids := make([]string, 0, len(count))
	for id := range count {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		name := missing[id]
		email := ghostEmail(name)
		switch {
		case name == "":
			step.skip("su historial no trae el nombre del autor")
			continue
		case taken[strings.ToLower(name)] || taken[email]:
			step.skip("su nombre ya lo usa otro usuario")
			continue
		}
		secret := make([]byte, 24)
		if _, err := rand.Read(secret); err != nil {
			return err
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(secret)), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		gid := ID("users", id)
		if _, err := m.tx.Exec(ctx, `INSERT INTO users (id, username, email, full_name, password_hash, role, active)
			VALUES ($1, $2, $3, $2, $4, 'user', false)`, gid, name, email, string(hash)); err != nil {
			return err
		}
		taken[strings.ToLower(name)], taken[email] = true, true
		m.ghosts[id] = gid
		step.Loaded++
		step.note("%d registros de historial (entradas y checklists) quedan a nombre de un usuario desactivado", count[id])
	}
	return nil
}

// authorOf busca al autor entre los usuarios y, si no, entre los desactivados.
func (m *Migrator) authorOf(legacyID string) (uuid.UUID, bool) {
	if id, ok := m.users[legacyID]; ok {
		return id, true
	}
	id, ok := m.ghosts[legacyID]
	return id, ok
}
