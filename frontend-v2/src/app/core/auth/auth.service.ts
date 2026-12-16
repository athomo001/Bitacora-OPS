import { Injectable, computed, inject, signal } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { Router } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import { ApiEnvelope, AuthUser, LoginResult, MfaEnrollment } from './auth.models';

const TOKEN_STORAGE_KEY = 'bitacorasoc.token';

/**
 * Estado de sesión con Signals nativos (spec/06-frontend-arquitectura-y-ui.md
 * sección 7, DIP): los componentes inyectan este servicio, nunca HttpClient
 * directo. El JWT se persiste en localStorage (sobrevive a un F5, se pierde
 * si el usuario limpia el sitio — aceptable para una sesión de trabajo, no
 * es un dato de negocio).
 */
@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly http = inject(HttpClient);
  private readonly router = inject(Router);

  private readonly _token = signal<string | null>(readStoredToken());
  private readonly _user = signal<AuthUser | null>(null);

  readonly token = this._token.asReadonly();
  readonly user = this._user.asReadonly();
  readonly isAuthenticated = computed(() => this._token() !== null);

  async login(username: string, password: string, privacy: { version: string; accepted: boolean }): Promise<LoginResult> {
    const response = await firstValueFrom(
      this.http.post<ApiEnvelope<LoginResult>>('/api/auth/login', { username, password, privacy }),
    );
    this.applyLoginResult(response.data);
    return response.data;
  }

  async mfaAuthenticate(tempToken: string, code: string): Promise<void> {
    const response = await firstValueFrom(
      this.http.post<ApiEnvelope<{ token: string }>>('/api/auth/mfa/authenticate', { tempToken, code }),
    );
    this.setToken(response.data.token);
  }

  /** POST /api/auth/forgot-password — responde igual exista o no la cuenta. */
  async forgotPassword(email: string): Promise<void> {
    await firstValueFrom(this.http.post('/api/auth/forgot-password', { email }));
  }

  async loadMe(): Promise<AuthUser> {
    const response = await firstValueFrom(this.http.get<ApiEnvelope<AuthUser>>('/api/users/me'));
    this._user.set(response.data);
    return response.data;
  }

  async changePassword(currentPassword: string, newPassword: string): Promise<void> {
    const response = await firstValueFrom(
      this.http.put<ApiEnvelope<{ token?: string }>>('/api/users/me/password', { currentPassword, newPassword }),
    );
    // Cambiarla cierra todas las sesiones: esta sigue con el token nuevo.
    if (response.data.token) this.setToken(response.data.token);
  }

  /** Largo mínimo de contraseña que fija el admin (público: también lo usa el reseteo por correo). */
  async passwordMinLength(): Promise<number> {
    const response = await firstValueFrom(this.http.get<ApiEnvelope<{ minLength: number }>>('/api/auth/password-policy'));
    return response.data.minLength;
  }

  /** Paso 1 de la verificación en dos pasos: genera el secreto y su QR (aún no queda activa). */
  async mfaSetup(): Promise<MfaEnrollment> {
    const response = await firstValueFrom(this.http.post<ApiEnvelope<MfaEnrollment>>('/api/auth/mfa/setup', {}));
    return response.data;
  }

  /** Paso 2: con el primer código correcto queda activa. */
  async mfaVerify(code: string): Promise<void> {
    await firstValueFrom(this.http.post('/api/auth/mfa/verify', { code }));
    await this.loadMe();
  }

  async mfaDisable(password: string): Promise<void> {
    await firstValueFrom(this.http.post('/api/auth/mfa/disable', { password }));
    await this.loadMe();
  }

  async updateProfile(profile: { fullName: string; phone: string; birthday: string; avatarUrl: string }): Promise<AuthUser> {
    const response = await firstValueFrom(this.http.patch<ApiEnvelope<AuthUser>>('/api/users/me', profile));
    this._user.set(response.data);
    return response.data;
  }

  /**
   * El servidor rechazó el token (vencido, revocado, inválido): se borra la
   * sesión local y se vuelve al login. Nunca se muestra la app con un token
   * que el backend no acepta.
   */
  expireSession(): void {
    if (this._token() === null) return;
    this.clearSession();
    void this.router.navigateByUrl('/login');
  }

  async logout(): Promise<void> {
    try {
      await firstValueFrom(this.http.post('/api/auth/logout', {}));
    } catch {
      // Si el logout en el backend falla (ej. token ya vencido), igual se
      // limpia la sesión local — el usuario ya está saliendo.
    }
    this.clearSession();
    clearDrafts();
    this.router.navigateByUrl('/login');
  }

  /**
   * Adopta un JWT emitido por otra vía que no es login — hoy solo
   * POST /api/setup/bootstrap, que ya devuelve la sesión del admin recién
   * creado (el wizard sigue con el paso de territorio sin pedir login).
   */
  acceptToken(token: string): void {
    this.setToken(token);
  }

  private applyLoginResult(result: LoginResult): void {
    if ('token' in result) {
      this.setToken(result.token);
    }
  }

  private setToken(token: string): void {
    this._token.set(token);
    try {
      localStorage.setItem(TOKEN_STORAGE_KEY, token);
    } catch {
      // Storage bloqueado (modo privado, etc.) — la sesión igual funciona en
      // memoria para esta pestaña.
    }
  }

  private clearSession(): void {
    this._token.set(null);
    this._user.set(null);
    try {
      localStorage.removeItem(TOKEN_STORAGE_KEY);
    } catch {
      // Ver setToken().
    }
  }
}

/**
 * Los borradores de reportes llevan datos de clientes: quien sale no los deja
 * en el equipo. Si la sesión solo venció se conservan, para no perder trabajo.
 */
function clearDrafts(): void {
  try {
    for (const key of Object.keys(localStorage)) {
      if (key === 'bitacora.reports.draft' || key.startsWith('bitacora.shiftReport.')) localStorage.removeItem(key);
    }
  } catch {
    // Sin almacenamiento no hay borradores.
  }
}

function readStoredToken(): string | null {
  try {
    return localStorage.getItem(TOKEN_STORAGE_KEY);
  } catch {
    return null;
  }
}
