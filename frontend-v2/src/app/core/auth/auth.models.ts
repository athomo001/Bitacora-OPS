export interface AuthUser {
  id: string;
  username: string;
  email: string;
  fullName?: string;
  phone?: string;
  birthday?: string;
  avatarUrl?: string;
  role: string;
  cargoLabel?: string;
  mfaEnabled: boolean;
  mustChangePassword: boolean;
  active: boolean;
  /** De dónde sale su contraseña (spec/20): ldap = la del dominio. */
  authSource?: 'auto' | 'ldap' | 'local' | 'both';
  /** Admin que además administra el directorio (LDAP). */
  isSuperAdmin?: boolean;
  /** Puede ver el LDAP: super admin, o admin mientras no haya ninguno. */
  ldapAccess?: boolean;
  createdAt: string;
  lastLoginAt?: string;
}

export interface LoginSuccess {
  token: string;
  mustChangePassword: boolean;
}

export interface LoginMfaPending {
  tempToken: string;
  mfaPending: true;
}

export type LoginResult = LoginSuccess | LoginMfaPending;

export function isMfaPending(result: LoginResult): result is LoginMfaPending {
  return 'mfaPending' in result && result.mfaPending === true;
}

/** Envoltorio {data, meta?} — spec/04-contratos-api.md convención global. */
export interface ApiEnvelope<T> {
  data: T;
  meta?: unknown;
}

/** POST /api/auth/mfa/setup — el QR ya viene armado por el servidor. */
export interface MfaEnrollment {
  qrCodeDataUrl: string;
  secret: string;
}
