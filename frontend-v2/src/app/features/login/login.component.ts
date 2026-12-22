/**
 * Login con los 6 temas históricos — PORTADO DEL LEGACY
 * (frontend/src/app/pages/login/login.component.{ts,html,scss} + los 5
 * login-*.scss), no rediseñado: template y estilos son los originales,
 * copiados y adaptados. Reemplaza al LoginShellComponent de la Fase 3, que
 * había reinventado los skins como simples paletas sobre un solo formulario.
 *
 * Adaptaciones respecto del legacy (lo demás es idéntico):
 *   - Auth contra la API Go (spec/04-contratos-api.md): login devuelve
 *     {token} o {tempToken, mfaPending}; errores RFC 7807.
 *   - Zoneless (Angular 22): tras cada cambio asíncrono se llama
 *     markForCheck() — en el legacy lo hacía zone.js solo.
 *   - Sin SSO Google/Microsoft (fuera de alcance del núcleo, spec 02) ni
 *     easter egg (el backend nuevo no emite la señal): sus bloques se
 *     quitaron del template.
 *   - Tema: preferencia guardada en localStorage (igual que el legacy); si no
 *     hay, el que eligió el admin en Administración → Marca (GET /api/branding).
 *   - Título: el nombre visible de Administración → Marca.
 *   - Sin enrolamiento MFA desde el login: la API nueva exige sesión para
 *     /api/auth/mfa/setup (se activa en Perfil).
 *   - Estilos: CRT (el de por defecto) va en el componente; los otros 5 son
 *     hojas aparte que se cargan al elegirlos (loadSkin), sin cambiar su CSS.
 */
import {
  ChangeDetectorRef,
  Component,
  DOCUMENT,
  NgZone,
  OnDestroy,
  OnInit,
  inject,
} from '@angular/core';
import { FormBuilder, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { NgTemplateOutlet } from '@angular/common';
import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Router } from '@angular/router';
import { Title } from '@angular/platform-browser';
import { firstValueFrom } from 'rxjs';
import { BrandingService } from '../../core/branding/branding.service';
import { AuthService } from '../../core/auth/auth.service';
import { ApiEnvelope, isMfaPending } from '../../core/auth/auth.models';

import { LOGIN_THEMES, LOGIN_THEME_STORAGE_KEY as THEME_STORAGE_KEY, LoginTheme } from './login-themes';
import { CdkTrapFocus } from '@angular/cdk/a11y';
import { SponsorCardComponent } from '../../shared/sponsor/sponsor';

export { LOGIN_THEMES };
export type { LoginTheme };

type ViewState = 'login' | 'recovery' | 'mfa';

/** Hoja de cada tema que no es CRT (angular.json, inject: false). */
const SKIN_FILES: Partial<Record<LoginTheme, string>> = {
  infoflow: 'login-infoflow.css',
  modern: 'login-modern.css',
  surrealism: 'login-surrealism.css',
  win311: 'login-win311.css',
  unix89: 'login-unix89.css',
};
/** easeOutExpo: arranca de golpe y frena, como un tubo de TV. */
const CRT_EASING = 'cubic-bezier(0.16, 1, 0.3, 1)';

/** Año y mes de public/legal/aviso-privacidad.html: si el texto cambia, se sube acá y todos lo aceptan de nuevo. */
const PRIVACY_VERSION = '2026-12';
const PRIVACY_STORAGE_KEY = 'privacyConsentAccepted';

/** Lo que falta esperar según el servidor (Retry-After, en segundos). */
function waitText(error: unknown): string {
  const seconds = Number(error instanceof HttpErrorResponse ? error.headers.get('Retry-After') : 0);
  if (!seconds) return 'unos minutos';
  return seconds <= 90 ? `${seconds} segundos` : `${Math.ceil(seconds / 60)} minutos`;
}

@Component({
  selector: 'app-login',
  standalone: true,
  imports: [CdkTrapFocus, NgTemplateOutlet, ReactiveFormsModule, SponsorCardComponent],
  // Mientras llega la hoja del tema no se muestra nada (sin destello sin estilos).
  // role=main: la región principal de la página para los lectores de pantalla (los 6 diseños comparten el host).
  host: { role: 'main', '[style.visibility]': "skinPending ? 'hidden' : null" },
  templateUrl: './login.component.html',
  styleUrl: './login.component.scss',
})
export class LoginComponent implements OnInit, OnDestroy {
  loginForm!: FormGroup;
  recoveryForm!: FormGroup;
  mfaForm!: FormGroup;
  loading = false;
  hidePassword = true;
  currentView: ViewState = 'login';
  bannerMessage = '';
  showBanner = false;
  bannerType: 'success' | 'error' | 'info' = 'info';
  mfaToken = '';
  /** LDAP encendido: la recuperación avisa que las cuentas del dominio no aplican. */
  domainAccounts = false;
  /** Página de la organización para la contraseña del dominio (LDAP → Otros); vacía, solo el aviso. */
  passwordHelpUrl = '';
  private domainAccountsLoaded = false;
  private glitchTimer?: ReturnType<typeof setTimeout>;

  activeTheme: LoginTheme = 'crt';
  showThemeMenu = false;
  readonly themeMenu: readonly { code: LoginTheme; icon: string; label: string }[] = [
    { code: 'modern', icon: '💻', label: 'Moderno / Split' },
    { code: 'crt', icon: '📟', label: 'Retro (CRT)' },
    { code: 'infoflow', icon: '🟢', label: 'Matrix / Cyber' },
    { code: 'surrealism', icon: '🌌', label: 'Surrealismo Digital' },
    { code: 'win311', icon: '🪟', label: 'Windows 3.11' },
    { code: 'unix89', icon: '📟', label: 'Unix Terminal (1989)' },
  ];
  showPrivacyConsent = true;
  unix89Time = '';

  currentTime = '';
  private clockInterval?: ReturnType<typeof setInterval>;

  private matrixAnimFrame?: number;
  private matrixCtx?: CanvasRenderingContext2D | null;
  private matrixDrops: number[] = [];
  private matrixResize?: () => void;

  themeLoaded = false;
  skinPending = false;
  appTitle = 'Bitácora Ops';
  appVersion = 'dev';
  typingTitle = '';
  private readonly fullSubtitle = 'SISTEMA DE OPERACIONES > AUTENTICACIÓN SEGURA';
  private typingTimer?: ReturnType<typeof setTimeout>;

  private readonly fb = inject(FormBuilder);
  private readonly authService = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly router = inject(Router);
  private readonly ngZone = inject(NgZone);
  private readonly cdr = inject(ChangeDetectorRef);
  private readonly titleService = inject(Title);
  private readonly branding = inject(BrandingService);
  private readonly document = inject(DOCUMENT);

  showsError(form: FormGroup, field: string, error: string): boolean {
    const control = form.get(field);
    return !!control?.touched && control.hasError(error);
  }

  ngOnInit(): void {
    if (this.authService.isAuthenticated()) {
      void this.router.navigate(['/']);
    }

    const hasAccepted = readStorage(PRIVACY_STORAGE_KEY) === PRIVACY_VERSION;
    this.showPrivacyConsent = !hasAccepted;

    this.loginForm = this.fb.group({
      username: ['', [Validators.required, Validators.minLength(3)]],
      password: ['', [Validators.required]],
      privacyConsent: [hasAccepted, [Validators.requiredTrue]], // QA-COMPLIANCE-PRIVACY-NOTICE (legacy)
    });
    this.recoveryForm = this.fb.group({
      email: ['', [Validators.required, Validators.email]],
    });
    this.mfaForm = this.fb.group({
      code: ['', [Validators.required, Validators.pattern(/^\d{6}$/)]],
    });

    // Marca (comentario del dueño #8): nombre visible y tema por defecto del
    // admin; la preferencia guardada en este navegador manda, como el legacy.
    const brand = this.branding.brand();
    this.appTitle = brand.appTitle;
    const localTheme = readStorage(THEME_STORAGE_KEY);
    const adminTheme = LOGIN_THEMES.includes(brand.loginTheme as LoginTheme) ? (brand.loginTheme as LoginTheme) : 'crt';
    this.activeTheme = LOGIN_THEMES.includes(localTheme as LoginTheme) ? (localTheme as LoginTheme) : adminTheme;
    this.titleService.setTitle(this.appTitle);
    this.themeLoaded = true;
    this.applySkin(this.activeTheme);
    this.initializeThemeSpecifics();
  }

  /** Carga la hoja del tema (una vez) y oculta la pantalla hasta que llega. */
  private applySkin(theme: LoginTheme): void {
    if (!SKIN_FILES[theme]) {
      this.skinPending = false;
      return;
    }
    this.skinPending = true;
    void this.loadSkin(theme).then(() => {
      if (this.activeTheme !== theme) return;
      this.skinPending = false;
      this.render();
    });
  }

  private loadSkin(theme: LoginTheme): Promise<void> {
    const href = SKIN_FILES[theme] as string;
    const id = `login-skin-${theme}`;
    let link = this.document.getElementById(id) as HTMLLinkElement | null;
    if (link?.dataset['loaded'] === 'true') return Promise.resolve();
    if (!link) {
      link = this.document.createElement('link');
      link.id = id;
      link.rel = 'stylesheet';
      link.href = href;
      this.document.head.appendChild(link);
    }
    const sheet = link;
    return new Promise((resolve) => {
      const done = () => {
        sheet.dataset['loaded'] = 'true';
        resolve();
      };
      sheet.addEventListener('load', done, { once: true });
      sheet.addEventListener('error', () => resolve(), { once: true });
      // Si la red no responde, se muestra igual (mejor sin estilo que en blanco).
      setTimeout(resolve, 4000);
    });
  }

  // ── Gestión de Temas en Caliente ──────────────────────────
  toggleThemeMenu(): void {
    this.showThemeMenu = !this.showThemeMenu;
  }

  clearLoginForm(): void {
    this.loginForm.get('username')?.setValue('');
    this.loginForm.get('password')?.setValue('');
    this.loginForm.get('username')?.markAsUntouched();
    this.loginForm.get('password')?.markAsUntouched();
  }

  getMaskedPassword(): string {
    const pass = this.loginForm.get('password')?.value || '';
    return this.hidePassword ? '*'.repeat(pass.length) : pass;
  }

  selectLoginTheme(theme: LoginTheme): void {
    this.stopThemeSpecifics();
    this.activeTheme = theme;
    writeStorage(THEME_STORAGE_KEY, theme);
    this.showThemeMenu = false;
    this.applySkin(theme);
    this.initializeThemeSpecifics();
    this.render();
  }

  private initializeThemeSpecifics(): void {
    if (this.activeTheme === 'infoflow' || this.activeTheme === 'modern' || this.activeTheme === 'surrealism' || this.activeTheme === 'unix89') {
      this.startClock();
      if (this.activeTheme === 'infoflow') {
        this.startTyping();
      }
      if (this.activeTheme === 'infoflow' || this.activeTheme === 'modern') {
        setTimeout(() => this.initMatrixCanvas(), 100);
      }
    }
    if (this.activeTheme === 'crt' || this.activeTheme === 'unix89') {
      this.startRandomGlitches();
      setTimeout(() => this.triggerScreenTurnOn(), 100);
    }
  }

  private stopThemeSpecifics(): void {
    this.stopClock();
    this.stopMatrixCanvas();
    this.stopRandomGlitches();
    if (this.typingTimer) {
      clearTimeout(this.typingTimer);
      this.typingTimer = undefined;
    }
    this.typingTitle = '';
  }

  ngOnDestroy(): void {
    this.stopMatrixCanvas();
    this.stopClock();
    this.stopRandomGlitches();
    if (this.typingTimer) clearTimeout(this.typingTimer);
  }

  // ── Reloj digital ──────────────────────────────────────────
  private startClock(): void {
    const tick = () => {
      const now = new Date();
      const h = now.getHours().toString().padStart(2, '0');
      const m = now.getMinutes().toString().padStart(2, '0');
      const s = now.getSeconds().toString().padStart(2, '0');
      this.currentTime = `${h}:${m}:${s}`;
      this.unix89Time = this.getUnix89Time();
      this.render();
    };
    tick();
    this.clockInterval = setInterval(tick, 1000);
  }

  getUnix89Time(): string {
    const year1989Date = new Date();
    year1989Date.setFullYear(1989);
    const parts = new Intl.DateTimeFormat('en-US', {
      weekday: 'short',
      month: 'short',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hour12: false,
      timeZone: 'UTC',
    }).formatToParts(year1989Date);
    const part = (type: string, fallback = '') => parts.find((p) => p.type === type)?.value || fallback;
    return `${part('weekday')} ${part('month')} ${part('day')} ${part('hour', '00')}:${part('minute', '00')}:${part('second', '00')} UTC 1989`;
  }

  private stopClock(): void {
    if (this.clockInterval) {
      clearInterval(this.clockInterval);
      this.clockInterval = undefined;
    }
  }

  // ── Efecto Typing ──────────────────────────────────────────
  private startTyping(): void {
    this.typingTitle = '';
    let i = 0;
    const type = () => {
      if (i < this.fullSubtitle.length) {
        this.typingTitle += this.fullSubtitle.charAt(i);
        i++;
        this.typingTimer = setTimeout(type, 50);
        this.render();
      }
    };
    type();
  }

  // ── Matrix Canvas ──────────────────────────────────────────
  private initMatrixCanvas(): void {
    const canvas = document.getElementById('matrix-canvas') as HTMLCanvasElement | null;
    if (!canvas) return;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    this.matrixCtx = ctx;

    const resize = () => {
      canvas.width = window.innerWidth;
      canvas.height = window.innerHeight;
      this.matrixDrops = Array(Math.floor(canvas.width / 16)).fill(1);
    };
    resize();
    this.matrixResize = resize;
    window.addEventListener('resize', resize);

    const chars = 'アカサタナハマヤラワABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789@#$%^&*()';
    const draw = () => {
      if (!this.matrixCtx || !canvas.isConnected) return;
      this.matrixCtx.fillStyle = 'rgba(4, 10, 4, 0.05)';
      this.matrixCtx.fillRect(0, 0, canvas.width, canvas.height);
      this.matrixCtx.font = '14px "Courier New", monospace';
      for (let i = 0; i < this.matrixDrops.length; i++) {
        const char = chars[Math.floor(Math.random() * chars.length)];
        const brightness = Math.random();
        this.matrixCtx.fillStyle = brightness > 0.96 ? '#ffffff' : brightness > 0.8 ? '#00ff41' : '#00aa22';
        this.matrixCtx.fillText(char, i * 16, this.matrixDrops[i] * 16);
        if (this.matrixDrops[i] * 16 > canvas.height && Math.random() > 0.975) {
          this.matrixDrops[i] = 0;
        }
        this.matrixDrops[i]++;
      }
      this.matrixAnimFrame = requestAnimationFrame(draw);
    };
    this.ngZone.runOutsideAngular(() => {
      this.matrixAnimFrame = requestAnimationFrame(draw);
    });
  }

  private stopMatrixCanvas(): void {
    if (this.matrixAnimFrame) {
      cancelAnimationFrame(this.matrixAnimFrame);
      this.matrixAnimFrame = undefined;
    }
    if (this.matrixResize) {
      // El legacy nunca quitaba este listener — se acumulaba uno por cada
      // cambio de tema a Matrix/Moderno.
      window.removeEventListener('resize', this.matrixResize);
      this.matrixResize = undefined;
    }
  }

  // ── Formularios ────────────────────────────────────────────
  async onLoginSubmit(): Promise<void> {
    if (this.loginForm.invalid) {
      if (this.activeTheme === 'crt') this.triggerGlitch();
      return;
    }
    this.loading = true;
    const { username, password } = this.loginForm.value;
    try {
      const result = await this.authService.login(username, password, { version: PRIVACY_VERSION, accepted: this.showPrivacyConsent });
      this.loading = false;
      writeStorage(PRIVACY_STORAGE_KEY, PRIVACY_VERSION);
      if (isMfaPending(result)) {
        this.currentView = 'mfa';
        this.showBanner = false;
        this.mfaToken = result.tempToken;
        return;
      }
      this.showSuccessBanner(`ACCESO CONCEDIDO - BIENVENIDO ${String(username).toUpperCase()}`);
      setTimeout(() => void this.router.navigate(['/']), 1500);
    } catch (error) {
      if (this.activeTheme === 'crt') this.triggerGlitch();
      this.loading = false;
      if (error instanceof HttpErrorResponse && error.status === 428) {
        // La aceptó otra persona en este navegador: esta todavía no.
        this.showPrivacyConsent = true;
        this.loginForm.get('privacyConsent')?.reset(false);
      }
      this.showErrorBanner(this.buildLoginErrorGuidance(error));
    } finally {
      this.render();
    }
  }

  /** Mismos textos guía del legacy, decididos por status HTTP (RFC 7807) en vez de adivinar por el mensaje. */
  private buildLoginErrorGuidance(error: unknown): string {
    const status = error instanceof HttpErrorResponse ? error.status : 0;
    const detail = error instanceof HttpErrorResponse ? error.error?.detail : undefined;
    switch (status) {
      case 429:
        return `Demasiados intentos seguidos. Espera ${waitText(error)} y vuelve a intentar.`;
      case 401:
        return 'Credenciales incorrectas. Verifica usuario/clave o solicita recuperación de contraseña.';
      case 423:
        return 'Demasiados códigos malos. Espera 15 minutos o contacta a un administrador.';
      case 428:
        return 'Falta tu aceptación del aviso de privacidad. Marca la casilla y vuelve a ingresar.';
      case 426:
        return 'La sesión requiere HTTPS. Recarga la página con https:// y vuelve a iniciar sesión.';
      case 0:
        return 'Sin conexión con el servidor. Siguiente paso: verifica conectividad y reintenta.';
    }
    return `${detail || 'ACCESO DENEGADO'}. Siguiente paso: verifica conectividad y reintenta.`;
  }

  async onRecoverySubmit(): Promise<void> {
    if (this.recoveryForm.invalid) return;
    this.loading = true;
    try {
      await this.authService.forgotPassword(this.recoveryForm.get('email')?.value);
    } catch {
      // Protección contra enumeración de cuentas: siempre el mismo mensaje (legacy).
    }
    this.loading = false;
    this.showSuccessBanner('SOLICITUD RECIBIDA');
    this.render();
    setTimeout(() => {
      this.showBanner = false;
      this.recoveryForm.reset();
      this.render();
    }, 2500);
  }

  switchToRecovery(): void {
    this.currentView = 'recovery';
    this.showBanner = false;
    this.loginForm.get('username')?.setValue('');
    this.loginForm.get('username')?.markAsUntouched();
    this.loginForm.get('password')?.setValue('');
    this.loginForm.get('password')?.markAsUntouched();
    void this.loadDomainAccounts();
  }

  private async loadDomainAccounts(): Promise<void> {
    if (this.domainAccountsLoaded) return;
    this.domainAccountsLoaded = true;
    try {
      // Acá y no en AuthService: el login es lazy y el bundle inicial está al límite.
      const policy = await firstValueFrom(
        this.http.get<ApiEnvelope<{ domainAccounts?: boolean; passwordHelpUrl?: string }>>('/api/auth/password-policy'),
      );
      this.domainAccounts = policy.data.domainAccounts === true;
      const help = policy.data.passwordHelpUrl ?? '';
      this.passwordHelpUrl = help.startsWith('https://') ? help : '';
      this.render();
    } catch {
      // Sin respuesta no se muestra el aviso; se reintenta en la próxima apertura.
      this.domainAccountsLoaded = false;
    }
  }

  switchToLogin(): void {
    this.currentView = 'login';
    this.showBanner = false;
    this.recoveryForm.reset();
    this.loginForm.get('privacyConsent')?.setValue(readStorage(PRIVACY_STORAGE_KEY) === PRIVACY_VERSION);
  }

  private showSuccessBanner(message: string): void {
    this.bannerMessage = message;
    this.bannerType = 'success';
    this.showBanner = true;
  }

  private showErrorBanner(message: string): void {
    this.bannerMessage = message;
    this.bannerType = 'error';
    this.showBanner = true;
  }

  async onMfaSubmit(): Promise<void> {
    if (this.mfaForm.invalid) return;
    this.loading = true;
    try {
      await this.authService.mfaAuthenticate(this.mfaToken, this.mfaForm.value.code);
      this.loading = false;
      this.showSuccessBanner('CÓDIGO CORRECTO - BIENVENIDO');
      setTimeout(() => void this.router.navigate(['/']), 1500);
    } catch (error) {
      this.loading = false;
      const detail = error instanceof HttpErrorResponse ? error.error?.detail : undefined;
      this.showErrorBanner(detail || 'Código TOTP inválido o expirado');
    } finally {
      this.render();
    }
  }

  cancelMfa(): void {
    this.currentView = 'login';
    this.mfaToken = '';
    this.mfaForm.reset();
    this.showBanner = false;
  }

  // ── Animaciones CRT ───────────────────────────────────────────
  triggerScreenTurnOn(): void {
    document.querySelector('.crt-screen')?.animate?.(
      [
        { transform: 'scale(0, 0.002)', opacity: 0, filter: 'brightness(1) contrast(1)', easing: CRT_EASING },
        { transform: 'scale(1.05, 0.002)', opacity: 1, filter: 'brightness(30) contrast(4)', offset: 300 / 700 },
        { transform: 'scale(1.05, 0.002)', opacity: 1, filter: 'brightness(15) contrast(2)', offset: 300 / 700, easing: CRT_EASING },
        { transform: 'scale(1, 1)', opacity: 1, filter: 'brightness(1) contrast(1)' },
      ],
      700,
    );
  }

  /** Apaga la pantalla, cambia la vista con ella apagada y la vuelve a encender. */
  animateScreenTransition(action: () => void): void {
    const screen = document.querySelector('.crt-screen');
    if (!screen?.animate) {
      action();
      return;
    }
    this.loading = true;
    this.render();
    const off = screen.animate(
      [
        { transform: 'scale(1, 1)', filter: 'brightness(1) contrast(1)', easing: CRT_EASING },
        { transform: 'scale(1.05, 0.002)', filter: 'brightness(15) contrast(3)', offset: 250 / 430, easing: CRT_EASING },
        { transform: 'scale(0, 0.002)', filter: 'brightness(50) contrast(5)' },
      ],
      430,
    );
    off.onfinish = () => {
      action();
      this.render();
      const on = screen.animate(
        [
          { transform: 'scale(0, 0.002)', filter: 'brightness(50) contrast(5)', easing: CRT_EASING },
          { transform: 'scale(1.05, 0.002)', filter: 'brightness(20) contrast(4)', offset: 180 / 480 },
          { transform: 'scale(1.05, 0.002)', filter: 'brightness(10) contrast(2)', offset: 180 / 480, easing: CRT_EASING },
          { transform: 'scale(1, 1)', filter: 'brightness(1) contrast(1)' },
        ],
        480,
      );
      on.onfinish = () => {
        this.loading = false;
        this.render();
      };
    };
  }

  triggerGlitch(): void {
    const screen = document.querySelector('.crt-screen');
    const jolt = () => `translateX(${(Math.random() - 0.5) * 18}px) skewX(${(Math.random() - 0.5) * 12}deg)`;
    const still = 'translateX(0) skewX(0)';
    screen?.animate?.({ transform: [still, jolt(), jolt(), still] }, 180);
    screen?.animate?.(
      {
        filter: [
          'brightness(1) contrast(1) hue-rotate(0deg)',
          'brightness(1.6) contrast(1.3) hue-rotate(50deg)',
          'brightness(0.7) contrast(1.6) hue-rotate(-40deg)',
          'brightness(1) contrast(1) hue-rotate(0deg)',
        ],
      },
      230,
    );
  }

  private startRandomGlitches(): void {
    this.stopRandomGlitches();
    const scheduleNext = () => {
      this.glitchTimer = setTimeout(() => {
        this.triggerGlitch();
        scheduleNext();
      }, Math.random() * 8000 + 7000);
    };
    scheduleNext();
  }

  private stopRandomGlitches(): void {
    if (this.glitchTimer) {
      clearTimeout(this.glitchTimer);
      this.glitchTimer = undefined;
    }
  }

  animateToRecovery(): void {
    this.animateScreenTransition(() => this.switchToRecovery());
  }

  animateToLogin(): void {
    this.animateScreenTransition(() => this.switchToLogin());
  }

  animateCancelMfa(): void {
    this.animateScreenTransition(() => this.cancelMfa());
  }

  /** Zoneless: cambios hechos fuera de un evento del template no redibujan solos. */
  private render(): void {
    this.cdr.markForCheck();
  }
}

function readStorage(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function writeStorage(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
  } catch {
    // Storage bloqueado: la preferencia vale solo para esta carga.
  }
}
