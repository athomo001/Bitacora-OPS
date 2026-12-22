import { ChangeDetectionStrategy, Component, HostListener, inject, signal } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { MatIconModule } from '@angular/material/icon';
import { firstValueFrom } from 'rxjs';
import { ApiEnvelope } from '../../core/auth/auth.models';
import { PermissionsService } from '../../core/auth/permissions.service';
import { I18nService } from '../../core/i18n/i18n.service';

import '../../core/i18n/packs/sponsor';

/**
 * Botón de patrocinio (el de Kudawiki): va hasta que el autor desbloquea esta
 * instalación por consola, y crece un nivel por cada token equivocado (hasta
 * 4). Si el estado no carga, no se muestra: nunca estorba.
 */
export interface SponsorStatus {
  visible: boolean;
  level: number;
  url: string;
}

async function loadStatus(http: HttpClient): Promise<SponsorStatus | null> {
  try {
    const res = await firstValueFrom(http.get<ApiEnvelope<SponsorStatus>>('/api/sponsor'));
    // Solo se enlaza a GitHub Sponsors.
    return res.data.url.startsWith('https://github.com/') ? res.data : null;
  } catch {
    return null;
  }
}

const HEART_BEAT = `
  @keyframes sp-beat { 0%, 20%, 100% { transform: scale(1); } 8% { transform: scale(1.25); } 14% { transform: scale(0.95); } }
`;

/** En la barra lateral, sobre el perfil: abre una tarjeta al costado. */
@Component({
  selector: 'app-sponsor-button',
  standalone: true,
  imports: [MatIconModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (status(); as s) {
      @if (s.visible) {
        <button type="button" class="sp-btn sp-lvl-{{ s.level }}" [attr.aria-expanded]="open()" [attr.title]="i18n.t('sponsor.title')" (click)="toggle()">
          <mat-icon>favorite</mat-icon><span>{{ i18n.t('sponsor.button') }}</span>
        </button>
        @if (open()) {
          <section class="sp-panel" role="dialog" [attr.aria-label]="i18n.t('sponsor.title')">
            <header>
              <h2><mat-icon>favorite</mat-icon>{{ i18n.t('sponsor.title') }}</h2>
              <button type="button" class="sp-x" [attr.aria-label]="i18n.t('sponsor.close')" (click)="open.set(false)"><mat-icon>close</mat-icon></button>
            </header>
            <p>{{ i18n.t('sponsor.body') }}</p>
            <a class="sp-go" [href]="s.url" target="_blank" rel="noopener noreferrer">{{ i18n.t('sponsor.go') }}</a>
            @if (instanceId(); as id) {
              <p class="sp-hint">{{ i18n.t('sponsor.adminHint') }}</p>
              <code class="sp-id mono">{{ id }}</code>
              <button type="button" class="adm-btn sp-copy" (click)="copy(id)">{{ i18n.t(copied() ? 'sponsor.copied' : 'sponsor.copy') }}</button>
            }
          </section>
        }
      }
    }
  `,
  styles: `
    :host { display: block; padding: 8px 10px 0; }
    mat-icon { width: 16px; height: 16px; font-size: 16px; }
    /* Rosado lleno para que se note; #c8285e da 5:1 con el blanco (AA). */
    .sp-btn { display: flex; align-items: center; justify-content: center; gap: 6px; width: 100%; min-height: 30px; padding: 4px 10px; border: 0; border-radius: var(--radius-md); background: #c8285e; color: #fff; font: inherit; font-size: 12.5px; font-weight: 600; cursor: pointer; }
    .sp-btn:hover, .sp-btn[aria-expanded='true'] { background: #a81f4d; }
    .sp-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .sp-btn mat-icon { animation: sp-beat 2.4s ease-in-out infinite; }
    ${HEART_BEAT}
    /* Un nivel más por cada token equivocado (hasta 4): más grande y con un borde que brilla. */
    .sp-lvl-1 { min-height: 34px; font-size: 13.5px; }
    .sp-lvl-2 { min-height: 38px; font-size: 14.5px; box-shadow: 0 0 0 2px #e5487a55; }
    .sp-lvl-3 { min-height: 44px; font-size: 16px; box-shadow: 0 0 0 3px #e5487a88, 0 0 12px #e5487a66; }
    .sp-lvl-4 { min-height: 52px; font-size: 18px; box-shadow: 0 0 0 4px #e5487aaa, 0 0 20px #e5487a99; }
    .sp-lvl-3 mat-icon, .sp-lvl-4 mat-icon { width: 20px; height: 20px; font-size: 20px; }
    .sp-panel { position: fixed; bottom: 16px; left: 236px; z-index: 900; display: grid; gap: 10px; width: 320px; padding: 14px; border: 1px solid var(--border-subtle); border-radius: var(--radius-lg, 10px); background: var(--bg-surface); color: var(--text-primary); box-shadow: 0 8px 24px rgb(0 0 0 / 18%); }
    .sp-panel header { display: flex; align-items: center; gap: 6px; }
    .sp-panel h2 { display: inline-flex; flex: 1; align-items: center; gap: 6px; margin: 0; font-size: 14px; font-weight: 600; }
    .sp-panel h2 mat-icon { color: #c8285e; }
    .sp-panel p { margin: 0; font-size: 12.5px; line-height: 1.5; }
    .sp-x { display: inline-grid; place-items: center; width: 26px; height: 26px; padding: 0; border: none; border-radius: var(--radius-md); background: transparent; color: var(--text-secondary); cursor: pointer; }
    .sp-x:hover { background: var(--bg-surface-hover); }
    .sp-go { display: flex; justify-content: center; padding: 8px; border-radius: var(--radius-md); background: #c8285e; color: #fff; font-size: 13px; font-weight: 600; text-decoration: none; }
    .sp-go:hover { background: #a81f4d; }
    .sp-hint { color: var(--text-secondary); }
    .sp-id { display: block; padding: 6px 8px; border-radius: var(--radius-md); background: var(--bg-surface-hover); font-size: 11.5px; overflow-wrap: anywhere; user-select: all; }
    .sp-copy { justify-self: start; }
    @media (prefers-reduced-motion: reduce) { .sp-btn mat-icon { animation: none; } }
  `,
})
export class SponsorButtonComponent {
  protected readonly i18n = inject(I18nService);
  private readonly http = inject(HttpClient);
  private readonly perms = inject(PermissionsService);

  protected readonly status = signal<SponsorStatus | null>(null);
  protected readonly open = signal(false);
  protected readonly instanceId = signal('');
  protected readonly copied = signal(false);

  constructor() {
    void loadStatus(this.http).then((s) => this.status.set(s));
  }

  @HostListener('document:keydown.escape')
  protected onEscape(): void {
    this.open.set(false);
  }

  protected toggle(): void {
    this.open.set(!this.open());
    // La identidad que firma el autor: solo la ve el super admin.
    if (this.open() && !this.instanceId() && this.perms.user()?.ldapAccess) {
      firstValueFrom(this.http.get<ApiEnvelope<{ instanceId: string }>>('/api/sponsor/instance'))
        .then((r) => this.instanceId.set(r.data.instanceId))
        .catch(() => undefined);
    }
  }

  protected copy(id: string): void {
    void navigator.clipboard?.writeText(id).then(() => this.copied.set(true));
  }
}

/** En el login: una tarjeta animada en la esquina, fuera de cada tema. */
@Component({
  selector: 'app-sponsor-card',
  standalone: true,
  imports: [MatIconModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (status(); as s) {
      @if (s.visible) {
        <aside class="sp-card" [attr.aria-label]="i18n.t('sponsor.title')">
          <span class="sp-hearts" aria-hidden="true">
            @for (i of hearts; track i) {
              <mat-icon [style.--i]="i" [style.font-size.px]="14 + (i % 3) * 6" [style.width.px]="14 + (i % 3) * 6" [style.height.px]="14 + (i % 3) * 6">favorite</mat-icon>
            }
          </span>
          <p class="sp-title"><mat-icon>favorite</mat-icon>{{ i18n.t('sponsor.title') }}</p>
          <p>{{ i18n.t('sponsor.body') }}</p>
          <a [href]="s.url" target="_blank" rel="noopener noreferrer">{{ i18n.t('sponsor.go') }}</a>
        </aside>
      }
    }
  `,
  styles: `
    /* Degradado que se desplaza y corazones que suben. Blanco sobre #a81f4d y
       #5b2bb5 pasa AA en todo el degradado. Sin movimiento si el sistema lo pide. */
    .sp-card {
      position: fixed; bottom: 24px; left: 24px; z-index: 99999; overflow: hidden; display: grid; gap: 10px; width: 300px; padding: 18px;
      border-radius: 12px; color: #fff; background: linear-gradient(120deg, #a81f4d, #5b2bb5, #a81f4d); background-size: 300% 100%;
      font-family: 'Inter', system-ui, sans-serif; animation: sp-flow 8s ease-in-out infinite; box-shadow: 0 8px 24px rgb(168 31 77 / 35%);
    }
    .sp-card p { position: relative; margin: 0; font-size: 14px; line-height: 1.45; }
    .sp-title { display: flex; align-items: center; gap: 8px; font-size: 16px !important; font-weight: 700; }
    .sp-title mat-icon { width: 20px; height: 20px; font-size: 20px; animation: sp-beat 2.4s ease-in-out infinite; }
    .sp-card a { position: relative; display: flex; justify-content: center; padding: 9px; border-radius: 6px; background: #fff; color: #a81f4d; font-size: 14px; font-weight: 700; text-decoration: none; }
    .sp-card a:hover { background: #ffe4ee; }
    .sp-card a:focus-visible { outline: 2px solid #fff; outline-offset: 2px; }
    .sp-hearts > mat-icon { position: absolute; bottom: -2rem; left: calc(6% + var(--i) * 14%); color: rgb(255 255 255 / 60%); animation: sp-rise 6s linear infinite; animation-delay: calc(var(--i) * -0.9s); }
    @keyframes sp-flow { 50% { background-position: 100% 0; } }
    @keyframes sp-rise {
      0% { transform: translateY(0) rotate(-10deg); opacity: 0; }
      15% { opacity: 1; }
      100% { transform: translateY(-14rem) rotate(15deg); opacity: 0; }
    }
    ${HEART_BEAT}
    @media (prefers-reduced-motion: reduce) { .sp-card, .sp-title mat-icon, .sp-hearts > mat-icon { animation: none; } .sp-hearts { display: none; } }
  `,
})
export class SponsorCardComponent {
  protected readonly i18n = inject(I18nService);
  private readonly http = inject(HttpClient);
  protected readonly status = signal<SponsorStatus | null>(null);
  protected readonly hearts = [0, 1, 2, 3, 4, 5, 6];

  constructor() {
    void loadStatus(this.http).then((s) => this.status.set(s));
  }
}
