package handler

import (
	"context"
	"errors"
	"fmt"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/service/mail"
)

// ErrMailDisabled: el interruptor general de Administración → Correo está apagado.
var ErrMailDisabled = errors.New("el envío de correo está apagado (Administración → Correo)")

// buildMailSender arma un mail.Sender a partir de smtp_config, descifrando
// la contraseña en el momento (nunca queda en texto plano fuera de esta
// llamada) — ver spec/07-backend-arquitectura-go.md sección 6.6.
func buildMailSender(ctx context.Context, queries *db.Queries, box *crypto.Box) (*mail.Sender, string, error) {
	config, err := queries.GetSMTPConfig(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("handler: SMTP no configurado: %w", err)
	}
	if !config.Enabled {
		return nil, "", ErrMailDisabled
	}

	password := ""
	if config.PasswordEncrypted.Valid && config.PasswordEncrypted.String != "" {
		password, err = box.Decrypt(config.PasswordEncrypted.String)
		if err != nil {
			return nil, "", fmt.Errorf("handler: descifrando password de smtp_config: %w", err)
		}
	}

	username := ""
	if config.Username.Valid {
		username = config.Username.String
	}

	sender := mail.NewSender(mail.Config{
		Host:        config.Host,
		Port:        int(config.Port),
		Username:    username,
		Password:    password,
		FromAddress: config.FromAddress,
		FromName:    config.FromName.String,
		RequireTLS:  config.RequireTls,
	})
	return sender, config.FromAddress, nil
}

// BuildMailSender exposes the existing SMTP configuration seam to background
// dispatchers without duplicating decryption and connection policy.
func BuildMailSender(ctx context.Context, queries *db.Queries, box *crypto.Box) (*mail.Sender, string, error) {
	return buildMailSender(ctx, queries, box)
}
