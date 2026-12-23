package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/backup"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/branding"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/complements"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/eventbus"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/forward"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/handler"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/netguard"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ratelimit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/reporting"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/scheduler"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/service/mail"
	"github.com/jackc/pgx/v5/pgxpool"
)

// app junta lo que usan las rutas y las tareas programadas.
type app struct {
	queries                 *db.Queries
	pool                    *pgxpool.Pool
	logger                  *slog.Logger
	auditLog                *audit.Logger
	cryptoBox               *crypto.Box
	authMW                  *middleware.Auth
	apiRateLimit            func(http.Handler) http.Handler
	hostname                string
	publicBaseURL           string
	addr                    string
	complementsAddr         string
	complementsPublicURL    string
	dispatchReports         func(force bool) func(context.Context) error
	sse                     *handler.SSEHandler
	health                  *handler.HealthHandler
	setupHandler            *handler.SetupHandler
	authHandler             *handler.AuthHandler
	usersHandler            *handler.UsersHandler
	permissionGroupsHandler *handler.PermissionGroupsHandler
	auditLogHandler         *handler.AuditLogHandler
	backupService           *backup.Service
	backupsHandler          *handler.BackupsHandler
	systemHandler           *handler.SystemHandler
	configHandler           *handler.ConfigHandler
	systemFeaturesHandler   *handler.SystemFeaturesHandler
	territorialUnitsHandler *handler.TerritorialUnitsHandler
	mapHandler              *handler.MapHandler
	notifier                *handler.Notifier
	notificationsHandler    *handler.NotificationsHandler
	ldapHandler             *handler.LdapHandler
	inventoryHandler        *handler.InventoryHandler
	agendaHandler           *handler.AgendaHandler
	organizationsHandler    *handler.OrganizationsHandler
	directoryHandler        *handler.DirectoryHandler
	smtpConfigHandler       *handler.SMTPConfigHandler
	glpiHandler             *handler.GlpiHandler
	escalationHandler       *handler.EscalationHandler
	teamsHandler            *handler.TeamsHandler
	rotationHandler         *handler.RotationHandler
	checklistsHandler       *handler.ChecklistsHandler
	dotacionHandler         *handler.DotacionHandler
	complementsHandler      *handler.ComplementsHandler
	runtimeAPI              *handler.RuntimeAPI
	shiftRemindersHandler   *handler.ShiftRemindersHandler
	entriesHandler          *handler.EntriesHandler
	ticketMailer            *handler.TicketMailer
	ticketSettingsHandler   *handler.TicketSettingsHandler
	ticketSeriesHandler     *handler.TicketSeriesHandler
	ticketsHandler          *handler.TicketsHandler
	notesHandler            *handler.NotesHandler
	draftsHandler           *handler.DraftsHandler
	moduleAccess            *repository.ModuleAccess
	brandingHandler         *handler.BrandingHandler
	passwordPolicyHandler   *handler.PasswordPolicyHandler
	retentionHandler        *handler.RetentionHandler
	bulkImport              *handler.BulkImportHandler
	placementHandler        *handler.PlacementHandler
	areasHandler            *handler.AreasHandler
	departmentsHandler      *handler.DepartmentsHandler
	teamHandler             *handler.TeamHandler
	managementHandler       *handler.ManagementHandler
	guardsHandler           *handler.GuardsHandler
	workShiftMembersHandler *handler.WorkShiftMembersHandler
	publicLinksHandler      *handler.PublicLinksHandler
	calendarFeedHandler     *handler.CalendarFeedHandler
	reportDispatcher        *reporting.Dispatcher
	tasks                   *scheduler.Lock
	reportsHandler          *handler.ReportsHandler
	integrationsHandler     *handler.IntegrationsHandler
	integrationsAPI         *handler.IntegrationsAPI
	birthdaysHandler        *handler.BirthdaysHandler
	shiftAlertsHandler      *handler.ShiftAlertsHandler
	mailSamplesHandler      *handler.MailSamplesHandler
}

// newApp lee la configuración y arma todo, sin abrir puertos ni arrancar tareas.
// minSecretLen: largo mínimo de los secretos que firman o autorizan.
const minSecretLen = 32

func newApp(ctx context.Context, logger *slog.Logger) (*app, error) {
	a := &app{logger: logger}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return nil, errors.New("DATABASE_URL no configurada")
	}
	a.addr = os.Getenv("HTTP_ADDR")
	if a.addr == "" {
		a.addr = ":8080"
	}
	jwtSigningKey := os.Getenv("JWT_SIGNING_KEY")
	if len(jwtSigningKey) < minSecretLen {
		return nil, errors.New("JWT_SIGNING_KEY no configurada o con menos de 32 caracteres")
	}
	if rs := os.Getenv("RATE_LIMIT_RESET_SECRET"); rs != "" && len(rs) < minSecretLen {
		return nil, errors.New("RATE_LIMIT_RESET_SECRET debe tener al menos 32 caracteres (o dejarse vacío)")
	}
	encryptionKeyB64 := os.Getenv("APP_ENCRYPTION_KEY")
	if encryptionKeyB64 == "" {
		return nil, errors.New("APP_ENCRYPTION_KEY no configurada")
	}
	encryptionKey, err := crypto.LoadKeyFromEnv(encryptionKeyB64)
	if err != nil {
		return nil, err
	}
	a.cryptoBox, err = crypto.New(encryptionKey)
	if err != nil {
		return nil, err
	}
	a.publicBaseURL = os.Getenv("PUBLIC_BASE_URL")
	if a.publicBaseURL == "" {
		a.publicBaseURL = "http://localhost"
	}
	if err := rejectExampleSecrets(a.publicBaseURL); err != nil {
		return nil, err
	}

	// En desarrollo GLPI, el SIEM o un complemento suelen correr en esta máquina.
	netguard.AllowLoopback = isLoopbackURL(a.publicBaseURL)
	a.pool, err = repository.NewPool(ctx, dsn)
	if err != nil {
		return nil, err
	}
	a.queries = db.New(a.pool)
	// Las migraciones vienen en la imagen y se aplican aquí, antes de atender:
	// actualizar es bajar la imagen nueva y levantarla. MIGRATE_ON_START=false
	// vuelve al paso manual (`migrate up`).
	if os.Getenv("MIGRATE_ON_START") != "false" {
		if err := repository.Migrate(ctx, a.pool, a.logger); err != nil {
			a.pool.Close()
			return nil, err
		}
	}

	// ===== Primitivos =====
	jwtIssuer := auth.NewJWTIssuer([]byte(jwtSigningKey))
	auditStore := &repository.AuditStore{Queries: a.queries}
	a.auditLog = audit.NewLogger(auditStore, a.logger)

	// Reenvío de eventos a un SIEM (spec/19): todo lo auditado pasa por la cola.
	a.hostname, _ = os.Hostname()
	forwardEmitter := &forward.Emitter{Queries: a.queries, Logger: a.logger, Node: a.hostname}
	auditStore.After = forwardEmitter.FromAudit

	// ===== Hub SSE genérico (Fase 2) =====
	eventStore := &repository.EventStore{Queries: a.queries}
	hub := eventbus.NewHub()
	hub.Store = eventStore
	a.sse = &handler.SSEHandler{Hub: hub, Lister: eventStore, Shutdown: ctx.Done()}

	// ===== Rate limiting (Fase 4, spec/07-backend-arquitectura-go.md sección 6.3) =====
	loginLimiter := &ratelimit.LoginLimiter{
		Store: &repository.LoginRateLimitStore{Queries: a.queries},
		// Por red: una oficina entera comparte IP. A cada persona la frena antes su pausa.
		MaxAttempts:    20,
		WindowDuration: 15 * time.Minute,
		Now:            time.Now,
	}
	anonymousAPILimiter := ratelimit.NewAPILimiter(300, 15*time.Minute)
	authenticatedAPILimiter := ratelimit.NewAPILimiter(1200, 15*time.Minute)

	// ===== Auth middleware =====
	a.authMW = middleware.NewAuth(jwtIssuer, &repository.UserLookup{Queries: a.queries}, &repository.TokenDenylist{Queries: a.queries}, a.auditLog)
	a.apiRateLimit = middleware.APIRateLimit(anonymousAPILimiter, authenticatedAPILimiter)
	rateLimitOff := rateLimitDisabled(a.publicBaseURL, a.logger)
	if rateLimitOff {
		loginLimiter = nil
		a.apiRateLimit = func(next http.Handler) http.Handler { return next }
	}

	// ===== Handlers =====
	a.health = &handler.HealthHandler{Queries: a.queries}
	a.setupHandler = &handler.SetupHandler{Pool: a.pool, Queries: a.queries, JWT: jwtIssuer, AuditLog: a.auditLog}

	// Admin por defecto opcional (BOOTSTRAP_ADMIN_* en .env): solo actúa si el
	// setup todavía no se hizo; si ya hay setup, no toca nada.
	if envAdmin, ok := handler.EnvBootstrapFromEnv(); ok {
		a.setupHandler.BootstrapFromEnv(ctx, envAdmin, a.logger)
	}
	a.authHandler = &handler.AuthHandler{
		Queries: a.queries, JWT: jwtIssuer, Crypto: a.cryptoBox,
		LoginLimiter: loginLimiter, AuditLog: a.auditLog, PublicBaseURL: a.publicBaseURL,
	}
	a.usersHandler = &handler.UsersHandler{Queries: a.queries, Pool: a.pool, Crypto: a.cryptoBox, AuditLog: a.auditLog}
	a.permissionGroupsHandler = &handler.PermissionGroupsHandler{Queries: a.queries, AuditLog: a.auditLog}
	a.auditLogHandler = &handler.AuditLogHandler{Queries: a.queries, AuditLog: a.auditLog}

	// Respaldos (Fase 13): un solo servicio para la API y el planificador, con un
	// candado compartido para que copia, restauración y purga nunca se pisen.
	a.backupService = &backup.Service{Pool: a.pool, Queries: a.queries, Crypto: a.cryptoBox, LocalDir: os.Getenv("BACKUP_DIR")}
	a.backupsHandler = &handler.BackupsHandler{
		Pool: a.pool, Queries: a.queries, AuditLog: a.auditLog, Crypto: a.cryptoBox, Service: a.backupService,
		// Tras purgar, el sistema queda como recién instalado: si hay admin en .env se recrea; si no, vuelve el asistente /setup.
		AfterPurge: func(ctx context.Context) {
			if envAdmin, ok := handler.EnvBootstrapFromEnv(); ok {
				a.setupHandler.BootstrapFromEnv(ctx, envAdmin, a.logger)
			}
		},
	}
	a.systemHandler = &handler.SystemHandler{
		Queries: a.queries, APILimiter: anonymousAPILimiter, AuditLog: a.auditLog,
		ResetSecret: handler.ResetSecretFromEnv(),
	}
	a.configHandler = &handler.ConfigHandler{Queries: a.queries, AuditLog: a.auditLog, Hub: hub}
	a.systemFeaturesHandler = &handler.SystemFeaturesHandler{Queries: a.queries, AuditLog: a.auditLog, Hub: hub}
	a.territorialUnitsHandler = &handler.TerritorialUnitsHandler{Pool: a.pool, Queries: a.queries, AuditLog: a.auditLog}
	a.mapHandler = &handler.MapHandler{Queries: a.queries, AuditLog: a.auditLog, Hub: hub}

	// Notificaciones (spec/16 §4.5, 9.5): campana, emergente, navegador y correo.
	a.notifier = &handler.Notifier{Queries: a.queries, Hub: hub, AuditLog: a.auditLog, Sender: func(ctx context.Context) (*mail.Sender, error) {
		sender, _, err := handler.BuildMailSender(ctx, a.queries, a.cryptoBox)
		return sender, err
	}}
	a.notificationsHandler = &handler.NotificationsHandler{Queries: a.queries, AuditLog: a.auditLog, Notify: a.notifier}

	// Entrar con la cuenta del dominio (spec/20, pendiente 10k), detrás de ldap.
	a.authHandler.Notify = a.notifier
	a.authHandler.Pool = a.pool
	a.ldapHandler = &handler.LdapHandler{Queries: a.queries, Crypto: a.cryptoBox, AuditLog: a.auditLog, Auth: a.authHandler}
	a.inventoryHandler = &handler.InventoryHandler{Pool: a.pool, Queries: a.queries, AuditLog: a.auditLog, Hub: hub, Notify: a.notifier}
	a.agendaHandler = &handler.AgendaHandler{Queries: a.queries, AuditLog: a.auditLog, Hub: hub, Notify: a.notifier}
	a.organizationsHandler = &handler.OrganizationsHandler{Pool: a.pool, Queries: a.queries, AuditLog: a.auditLog}
	a.directoryHandler = &handler.DirectoryHandler{Pool: a.pool, Queries: a.queries, Crypto: a.cryptoBox, AuditLog: a.auditLog}
	a.smtpConfigHandler = &handler.SMTPConfigHandler{Queries: a.queries, Crypto: a.cryptoBox, AuditLog: a.auditLog}

	// Importación de equipos desde GLPI (spec/16 §5.1, 9.6), detrás de glpi_sync.
	a.glpiHandler = &handler.GlpiHandler{Queries: a.queries, Crypto: a.cryptoBox, AuditLog: a.auditLog, Notify: a.notifier, Inventory: a.inventoryHandler, Hub: hub, Forward: forwardEmitter}
	a.escalationHandler = &handler.EscalationHandler{DB: a.pool, Queries: a.queries, Crypto: a.cryptoBox, AuditLog: a.auditLog, Modules: &repository.ModuleAccess{Queries: a.queries}}
	a.teamsHandler = &handler.TeamsHandler{Pool: a.pool, Queries: a.queries, AuditLog: a.auditLog, NOCEnabled: func(r *http.Request) bool {
		flags, err := (&repository.ModuleAccess{Queries: a.queries}).InstanceFlags(r.Context())
		return err == nil && flags.NOC
	}}
	a.rotationHandler = &handler.RotationHandler{Queries: a.queries, AuditLog: a.auditLog}
	a.checklistsHandler = &handler.ChecklistsHandler{Pool: a.pool, Queries: a.queries, AuditLog: a.auditLog, Crypto: a.cryptoBox}
	a.dotacionHandler = &handler.DotacionHandler{Queries: a.queries, AuditLog: a.auditLog, PublicBaseURL: a.publicBaseURL, Sender: func(ctx context.Context) (*mail.Sender, error) {
		sender, _, err := handler.BuildMailSender(ctx, a.queries, a.cryptoBox)
		return sender, err
	}}

	// Complementos (spec/11, Fase 13b): se sirven desde un origen aislado
	// (segundo puerto por defecto) para que no puedan leer la sesión.
	a.complementsPublicURL = strings.TrimRight(os.Getenv("COMPLEMENTS_PUBLIC_URL"), "/")
	if a.complementsPublicURL == "" {
		a.complementsPublicURL = "http://127.0.0.1:8082"
	}
	a.complementsAddr = os.Getenv("COMPLEMENTS_ADDR")
	if a.complementsAddr == "" {
		a.complementsAddr = ":8082"
	}
	a.complementsHandler = &handler.ComplementsHandler{
		Pool: a.pool, Queries: a.queries, AuditLog: a.auditLog, JWT: jwtIssuer,
		Signer: complements.NewSigner([]byte(jwtSigningKey)), Breaker: complements.NewBreaker(),
		AppOrigin: complements.Origin(a.publicBaseURL), OriginURL: a.complementsPublicURL,
		DeleteLimiter: ratelimit.NewAPILimiter(3, time.Hour),
		// 10i: secretos, cola de eventos, préstamo de las tareas programadas y
		// la dirección de /api/v1 que se le da a un servicio (por defecto la
		// pública; en el compose puede ser la interna).
		Crypto: a.cryptoBox, Forward: forwardEmitter, Owner: forward.Owner(a.hostname),
		Location: complementsLocation(), InternalAPIURL: os.Getenv("COMPLEMENTS_INTERNAL_API_URL"),
	}
	a.complementsHandler.PreviewCacheInit()
	if rateLimitOff {
		a.complementsHandler.DeleteLimiter = nil
	}
	a.runtimeAPI = &handler.RuntimeAPI{Complements: a.complementsHandler, Limiter: ratelimit.NewAPILimiter(200, 15*time.Minute), BadTokenLimiter: ratelimit.NewAPILimiter(60, 15*time.Minute), AppVersion: os.Getenv("APP_VERSION")}
	if rateLimitOff {
		a.runtimeAPI.Limiter = nil
	}
	a.shiftRemindersHandler = &handler.ShiftRemindersHandler{Queries: a.queries, AuditLog: a.auditLog, Sender: a.dotacionHandler.Sender}

	// 200 imágenes al día por persona, entre Bitácora y Ticketera.
	// shortcut: se cuenta en memoria y por nodo, vuelve a cero al reiniciar; si hace falta exacto, contar en la base.
	imageLimiter := ratelimit.NewAPILimiter(200, 24*time.Hour)
	a.entriesHandler = &handler.EntriesHandler{Pool: a.pool, Queries: a.queries, AuditLog: a.auditLog, Glpi: a.glpiHandler, ImageLimiter: imageLimiter}

	// 30 intentos de PIN por token cada 15 min: un cliente real no llega, un ataque de 10^6 PIN tarda ~1 año.
	// Avisos por correo de la Ticketera (spec/15) y Administración → Ticketera.
	a.ticketMailer = &handler.TicketMailer{Queries: a.queries, Crypto: a.cryptoBox, AuditLog: a.auditLog, PublicBaseURL: a.publicBaseURL}
	a.ticketSettingsHandler = &handler.TicketSettingsHandler{Queries: a.queries, Crypto: a.cryptoBox, AuditLog: a.auditLog}
	a.ticketSeriesHandler = &handler.TicketSeriesHandler{Pool: a.pool, Queries: a.queries, AuditLog: a.auditLog}
	a.ticketsHandler = &handler.TicketsHandler{Pool: a.pool, Queries: a.queries, AuditLog: a.auditLog, PinLimiter: ratelimit.NewAPILimiter(30, 15*time.Minute), Hub: hub, Mailer: a.ticketMailer, Notify: a.notifier, Glpi: a.glpiHandler, ImageLimiter: imageLimiter}
	a.complementsHandler.Tickets = a.ticketsHandler
	a.entriesHandler.Tickets = a.ticketsHandler
	a.notesHandler = &handler.NotesHandler{Queries: a.queries, AuditLog: a.auditLog}
	a.draftsHandler = &handler.DraftsHandler{Queries: a.queries, AuditLog: a.auditLog, Hub: hub}

	// Gate de módulo de dominio (HU-0/0b/PERM-2): 403 si la instancia tiene
	// el módulo apagado o el usuario no lo tiene en su alcance. Va dentro de
	// RequireAuth (necesita el usuario) y antes del chequeo de rol.
	a.moduleAccess = &repository.ModuleAccess{Queries: a.queries}
	a.brandingHandler = &handler.BrandingHandler{Queries: a.queries, AuditLog: a.auditLog, Hub: hub}
	a.passwordPolicyHandler = &handler.PasswordPolicyHandler{Queries: a.queries, AuditLog: a.auditLog}
	a.retentionHandler = &handler.RetentionHandler{Queries: a.queries, AuditLog: a.auditLog}

	// Cargas masivas por CSV (10g): plantilla, revisión (?dryRun=true) y carga.
	a.bulkImport = &handler.BulkImportHandler{Queries: a.queries, Pool: a.pool, AuditLog: a.auditLog}

	// Usuarios por área y nivel: los grupos se arman solos (2026-10-13).
	a.placementHandler = &handler.PlacementHandler{Queries: a.queries, Pool: a.pool, AuditLog: a.auditLog}

	// Administración → Áreas y niveles (spec/16, 9b).
	a.areasHandler = &handler.AreasHandler{Queries: a.queries, Pool: a.pool, AuditLog: a.auditLog, Hub: hub}

	// Departamentos (spec/16 §3.5.1): agrupan áreas, su jefatura, las que comparten equipo y qué ve cada CSM.
	a.departmentsHandler = &handler.DepartmentsHandler{Queries: a.queries, Pool: a.pool, AuditLog: a.auditLog}

	// Mi equipo: jefatura de área (spec/16 §3.5, 9d).
	a.teamHandler = &handler.TeamHandler{Queries: a.queries, Pool: a.pool, AuditLog: a.auditLog, Notify: a.notifier}

	// Gestión CSM (spec/16 §4.4, 9.4): Clientes, Metas, Indicadores y
	// Plantillas. El handler decide quién la ve (perfil Gestión, jefaturas y
	// admin); las metas de una persona las ve también la persona (Agenda → Mis metas).
	a.managementHandler = &handler.ManagementHandler{Queries: a.queries, Pool: a.pool, AuditLog: a.auditLog, Hub: hub, Agenda: a.agendaHandler, Notify: a.notifier}

	// Guardias en línea de tiempo (canvas "Turnos: guardias", 2026-10-07).
	a.guardsHandler = &handler.GuardsHandler{Pool: a.pool, Queries: a.queries, AuditLog: a.auditLog}

	// Personas del turno (WorkShiftAssignment del legacy): a quién le llegan los recordatorios.
	a.workShiftMembersHandler = &handler.WorkShiftMembersHandler{Queries: a.queries, AuditLog: a.auditLog}

	// Enlaces públicos (10h): Administración → Enlaces públicos y las vistas sin sesión
	// (guardias, Ticketera y Mapa en TV, estado de un cliente) en /p/v/{token}.
	a.publicLinksHandler = &handler.PublicLinksHandler{Queries: a.queries, AuditLog: a.auditLog, PublicBaseURL: a.publicBaseURL}

	// Calendario en Outlook (spec/16 §6.1, 9.7): el enlace propio de cada
	// persona (Perfil) y la suscripción ICS pública (el token es la llave).
	a.calendarFeedHandler = &handler.CalendarFeedHandler{Queries: a.queries, Crypto: a.cryptoBox, AuditLog: a.auditLog, PublicBaseURL: a.publicBaseURL}
	a.reportDispatcher = &reporting.Dispatcher{Queries: a.queries, Sender: func(ctx context.Context) (*mail.Sender, error) {
		sender, _, err := handler.BuildMailSender(ctx, a.queries, a.cryptoBox)
		return sender, err
	}, Schedules: func(ctx context.Context, sender *mail.Sender) error {
		return a.dotacionHandler.DispatchDueSchedules(ctx, sender)
	}, Brand: func(ctx context.Context) reporting.Brand {
		// Administración → Marca (favicon de la cabecera: la URL externa si hay).
		b := branding.Load(ctx, a.queries, false)
		return reporting.Brand{AppTitle: b.AppTitle, FaviconURL: b.FaviconURL}
	}}

	// Lo que manda correos o avisos corre en un solo servidor a la vez.
	a.tasks = &scheduler.Lock{Config: a.pool.Config().ConnConfig}
	a.dispatchReports = func(force bool) func(context.Context) error {
		return a.tasks.Only("reportDispatcher.DispatchPending", func(ctx context.Context) error { return a.reportDispatcher.DispatchPending(ctx, force) })
	}

	// Reportes (comentario del dueño #10) y Avisos por cliente.
	a.reportsHandler = &handler.ReportsHandler{Queries: a.queries, Crypto: a.cryptoBox, AuditLog: a.auditLog, Hub: hub, Sender: func(ctx context.Context) (*mail.Sender, error) {
		sender, _, err := handler.BuildMailSender(ctx, a.queries, a.cryptoBox)
		return sender, err
	}}
	a.teamHandler.Reports = a.reportsHandler                            // el resumen mensual usa sus destinatarios válidos
	a.managementHandler.Reports = a.reportsHandler                      // «Exportar resumen» por correo, mismos destinatarios válidos
	a.escalationHandler.ClientNotice = a.managementHandler.WindowNotice // ventana de un cliente → «Avisar al cliente» al CSM
	a.bulkImport.ClientNotice = a.managementHandler.WindowNotice        // lo mismo con las ventanas cargadas por CSV

	// Administración → Integraciones y API de integraciones (spec/19, 10b).
	a.integrationsHandler = &handler.IntegrationsHandler{Queries: a.queries, AuditLog: a.auditLog, Crypto: a.cryptoBox, Forward: forwardEmitter, Hostname: a.hostname}
	a.integrationsAPI = &handler.IntegrationsAPI{Queries: a.queries, Pool: a.pool, AuditLog: a.auditLog, Crypto: a.cryptoBox,
		Limiter: ratelimit.NewAPILimiter(600, 15*time.Minute), BadKeyLimiter: ratelimit.NewAPILimiter(60, 15*time.Minute), Tickets: a.ticketsHandler, Reports: a.reportsHandler, Hub: hub, AppVersion: os.Getenv("APP_VERSION")}
	a.complementsHandler.API = a.integrationsAPI

	// Correos de cumpleaños (comentario del dueño #21): una vez al día, desde la hora configurada.
	a.birthdaysHandler = &handler.BirthdaysHandler{Queries: a.queries, Crypto: a.cryptoBox, AuditLog: a.auditLog}

	// Avisos del legacy: checklist no realizado y guardia sin cubrir (revisión de paridad 2026-10-16).
	a.shiftAlertsHandler = &handler.ShiftAlertsHandler{Queries: a.queries, Crypto: a.cryptoBox, AuditLog: a.auditLog}

	// Muestras de todos los correos (pendiente 4: revisarlos en Outlook y Gmail).
	a.mailSamplesHandler = &handler.MailSamplesHandler{Queries: a.queries, Crypto: a.cryptoBox, AuditLog: a.auditLog, PublicBaseURL: a.publicBaseURL, Reports: a.reportsHandler, Dotacion: a.dotacionHandler, Birthdays: a.birthdaysHandler}
	return a, nil
}

// complementsLocation es la zona horaria de las tareas programadas de los
// complementos: TZ si está, si no la de Chile.
func complementsLocation() *time.Location {
	for _, name := range []string{os.Getenv("TZ"), "America/Santiago"} {
		if name == "" {
			continue
		}
		if loc, err := time.LoadLocation(name); err == nil {
			return loc
		}
	}
	return time.Local
}
