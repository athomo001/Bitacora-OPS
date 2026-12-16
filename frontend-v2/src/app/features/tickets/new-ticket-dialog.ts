import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { DIALOG_DATA, DialogRef } from '@angular/cdk/dialog';
import { ModalComponent } from '../../shared/ui/modal/modal';
import { ButtonComponent } from '../../shared/ui/button/button';
import { I18nService } from '../../core/i18n/i18n.service';
import { MessageKey } from '../../core/i18n/messages';
import { problemDetail } from '../../core/http-error';
import { Organization, OrganizationsService, TeamSummary } from '../../core/organizations/organizations.service';
import { Impact, TicketPlace, TicketScope, TicketType, TicketsService, Urgency } from '../../core/tickets/tickets.service';
import { PRIORITY_SHORT, PRIORITY_TONE, priorityOf, resolverTeams } from '../../core/tickets/ticket-view';
import { ModuleAccessService } from '../../core/auth/module-access.service';
import { MatIconModule } from '@angular/material/icon';
import { PlacePickerComponent, placeLabel } from './place-picker';

import '../../core/i18n/packs/tickets';
const IMPACTS: readonly Impact[] = ['low', 'medium', 'high'];
const URGENCIES: readonly Urgency[] = ['low', 'medium', 'high', 'critical'];

/** "Crear hijo" (Ticketera: unir y padre/hijo): prellena cliente y ámbito del padre. */
export interface NewChildData {
  parentId: string;
  parentNumber: string;
  clientId: string;
  scope: 'soc' | 'noc' | 'general';
}

/**
 * Alta de ticket (diseño aprobado): cliente y equipo desde listas reales —
 * nunca un UUID escrito a mano — e impacto/urgencia con un clic, mostrando la
 * prioridad ITIL resultante antes de crear. Cierra devolviendo el id creado.
 */
@Component({
  selector: 'app-new-ticket-dialog',
  standalone: true,
  imports: [FormsModule, ModalComponent, ButtonComponent, MatIconModule, PlacePickerComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <app-modal>
      <span app-modal-title>{{ parent ? i18n.tf('tkrel.newChildOf', parent.parentNumber) : i18n.t('tickets.newDialog.title') }}</span>
      <form class="nt" id="new-ticket-form" (submit)="$event.preventDefault(); create()">
        <div class="nt__row">
          <button type="button" class="seg" [attr.aria-pressed]="type() === 'incident'" (click)="type.set('incident')">{{ i18n.t('tickets.type.incident') }}</button>
          <button type="button" class="seg" [attr.aria-pressed]="type() === 'service_request'" (click)="type.set('service_request')">{{ i18n.t('tickets.type.service_request') }}</button>
          <span class="nt__hint">{{ i18n.t(type() === 'incident' ? 'tickets.newDialog.hintIncident' : 'tickets.newDialog.hintRequest') }}</span>
        </div>
        <!-- Tickets por área (9.1): parte en la del usuario; otra = pedirle algo a esa área. -->
        @if (resolving().length > 1) {
          <div class="field">
            <span>{{ i18n.t('tickets.area.resolves') }}</span>
            <div class="nt__row">
              @for (a of resolving(); track a.code) {
                <button type="button" class="seg" [attr.aria-pressed]="area() === a.code" (click)="setArea(a.code)">{{ a.name }}@if (isMine(a.code)) { {{ i18n.t('tickets.area.mine') }} }</button>
              }
            </div>
            @if (areaHint(); as h) { <span class="nt__hint">{{ h }}</span> }
          </div>
        }
        <div class="field-grid">
          <label class="field">
            <span>{{ i18n.t('tickets.newDialog.client') }}</span>
            <select name="clientId" [(ngModel)]="clientId" required>
              <option value="" disabled>{{ i18n.t('tickets.newDialog.choose') }}</option>
              @for (c of clients(); track c.id) { <option [value]="c.id">{{ c.name }}{{ c.viaName ? ' (' + i18n.tf('orgs.viaShort', c.viaName) + ')' : '' }}</option> }
            </select>
          </label>
          <label class="field">
            <span>{{ i18n.t('tickets.newDialog.team') }}</span>
            <select name="teamId" [(ngModel)]="teamId">
              <option value="">{{ i18n.t('tickets.newDialog.teamLater') }}</option>
              @for (tm of areaTeams(); track tm.id) { <option [value]="tm.id">{{ tm.name }}</option> }
            </select>
          </label>
          <label class="field">
            <span>{{ i18n.t('tickets.newDialog.scope') }}</span>
            <select name="scope" [(ngModel)]="scope">
              @if (modules.noc()) { <option value="noc">NOC</option> }
              @if (modules.soc()) { <option value="soc">SOC</option> }
              <option value="general">General</option>
            </select>
          </label>
        </div>
        <!-- Lugar (#24): localidad o activo; con NOC o un área propia que escala por zona. -->
        @if (modules.escNoc()) {
          <div class="field">
            <span>{{ i18n.t('tickets.place') }} <span class="nt__hint">{{ i18n.t('tickets.place.optional') }}</span></span>
            @if (place(); as p) {
              <span class="nt__place">
                <mat-icon>{{ p.place.assetId ? 'router' : 'place' }}</mat-icon>{{ label(p.place) }}
                <button type="button" class="adm-icon-btn" [attr.aria-label]="i18n.t('tickets.place.remove')" (click)="place.set(null)"><mat-icon>close</mat-icon></button>
              </span>
            } @else {
              <app-place-picker (picked)="place.set($event)" />
            }
            <span class="nt__hint">{{ i18n.t('tickets.place.hint') }}</span>
          </div>
        }
        <label class="field">
          <span>{{ i18n.t('tickets.newDialog.ticketTitle') }}</span>
          <input name="title" [(ngModel)]="title" required maxlength="200" />
        </label>
        <label class="field">
          <span>{{ i18n.t('tickets.newDialog.description') }}</span>
          <textarea name="description" class="nt__textarea" [(ngModel)]="description" required></textarea>
        </label>
        <div class="nt__levels">
          <div class="field">
            <span>{{ i18n.t('tickets.newDialog.impact') }}</span>
            <div class="nt__row">
              @for (v of impacts; track v) {
                <button type="button" class="seg" [attr.aria-pressed]="impact() === v" (click)="impact.set(v)">{{ i18n.t(levelKey(v)) }}</button>
              }
            </div>
          </div>
          <div class="field">
            <span>{{ i18n.t('tickets.newDialog.urgency') }}</span>
            <div class="nt__row">
              @for (v of urgencies; track v) {
                <button type="button" class="seg" [attr.aria-pressed]="urgency() === v" (click)="urgency.set(v)">{{ i18n.t(urgencyKey(v)) }}</button>
              }
            </div>
          </div>
        </div>
        <div class="nt__preview" role="status">
          <span class="pill mono" [class]="'tone-' + priorityTone[priority()]">{{ priorityShort[priority()] }}</span>
          <span>{{ i18n.t('tickets.newDialog.priority') }} {{ i18n.t(priorityKey()) }}</span>
          <span class="mono nt__sla">{{ i18n.tf('tickets.newDialog.slaPreview', type() === 'incident' ? '8 h' : '72 h') }}</span>
        </div>
        @if (error()) { <p class="msg msg--error" role="alert">{{ error() }}</p> }
      </form>
      <ng-container app-modal-actions>
        <app-button (pressed)="dialogRef.close()">{{ i18n.t('tickets.newDialog.cancel') }}</app-button>
        <app-button variant="primary" [disabled]="!valid() || busy()" (pressed)="create()">{{ i18n.t('tickets.newDialog.create') }}</app-button>
      </ng-container>
    </app-modal>
  `,
  styles: `
    .nt__place {
      display: flex;
      align-items: center;
      gap: 8px;
      padding: 4px 4px 4px 9px;
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
      background: var(--bg-app);
    }

    .nt__place mat-icon {
      width: 16px;
      height: 16px;
      font-size: 16px;
      color: var(--accent);
    }

    .nt__place .adm-icon-btn { margin-left: auto; }

    .nt {
      display: flex;
      flex-direction: column;
      gap: 12px;
      width: min(560px, calc(100vw - 64px));
    }

    .nt__row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 6px;
    }

    .nt__hint {
      margin-left: auto;
      color: var(--text-muted);
      font-size: 12px;
    }

    .nt__textarea {
      min-height: 72px;
      padding: 8px 10px;
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-sm);
      background: var(--bg-app);
      color: var(--text-primary);
      font: inherit;
      font-size: 13px;
      resize: vertical;
    }

    .nt__levels {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
      gap: 12px;
    }

    .nt__preview {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 10px;
      padding: 10px 12px;
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
      background: var(--bg-app);
      font-size: 12px;
    }

    .nt__sla {
      margin-left: auto;
      color: var(--text-muted);
      font-size: 12px;
    }
  `,
})
export class NewTicketDialogComponent implements OnInit {
  protected readonly i18n = inject(I18nService);
  protected readonly dialogRef = inject(DialogRef<string | undefined>);
  protected readonly parent = inject<NewChildData | null>(DIALOG_DATA, { optional: true });
  private readonly orgs = inject(OrganizationsService);
  private readonly api = inject(TicketsService);
  /** Sin NOC (o sin SOC) ese ámbito no se ofrece. */
  protected readonly modules = inject(ModuleAccessService);

  protected readonly impacts = IMPACTS;
  protected readonly urgencies = URGENCIES;
  protected readonly priorityShort = PRIORITY_SHORT;
  protected readonly priorityTone = PRIORITY_TONE;

  protected readonly clients = signal<Organization[]>([]);
  protected readonly teams = signal<TeamSummary[]>([]);
  protected readonly type = signal<TicketType>('incident');
  protected readonly impact = signal<Impact>('medium');
  protected readonly urgency = signal<Urgency>('medium');
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected clientId = this.parent?.clientId ?? '';
  protected teamId = '';
  protected scope: 'soc' | 'noc' | 'general' = 'general';
  protected title = '';
  protected description = '';
  protected readonly place = signal<{ territorialUnitId?: string; assetId?: string; place: TicketPlace } | null>(null);
  protected readonly label = placeLabel;
  protected readonly areaScope = signal<TicketScope | null>(null);
  protected readonly area = signal('');
  /** Las áreas que reciben tickets. */
  protected readonly resolving = computed(() => (this.areaScope()?.areas ?? []).filter((a) => a.resolves));
  protected readonly areaTeams = computed(() => {
    const id = this.resolving().find((a) => a.code === this.area())?.id;
    return this.teams().filter((tm) => !tm.areaId || !id || tm.areaId === id);
  });
  protected readonly areaHint = computed(() => {
    const a = this.resolving().find((x) => x.code === this.area());
    if (!a || !this.areaScope()?.myAreas.length) return null;
    return this.isMine(a.code) ? this.i18n.t('tickets.area.hintMine') : this.i18n.tf('tickets.area.hintOther', a.name);
  });

  protected isMine(code: string): boolean {
    return !!this.areaScope()?.myAreas.some((a) => a.code === code);
  }

  protected setArea(code: string): void {
    this.area.set(code);
    if (this.teamId && !this.areaTeams().some((tm) => tm.id === this.teamId)) this.teamId = '';
  }

  protected readonly priority = computed(() => priorityOf(this.impact(), this.urgency()));
  protected readonly priorityKey = computed(() => `tickets.priority.${this.priority()}` as MessageKey);

  async ngOnInit(): Promise<void> {
    try {
      const [clients, teams] = await Promise.all([this.orgs.list({ clients: true, active: true }), this.orgs.listTeams()]);
      this.clients.set(clients);
      await this.modules.load();
      this.scope = this.parent?.scope ?? (this.modules.soc() ? 'soc' : this.modules.noc() ? 'noc' : 'general');
      this.teams.set(resolverTeams(teams));
    } catch (error) {
      this.error.set(problemDetail(error, this.i18n.t('tickets.error.load')));
    }
    // Áreas (9.1): sin ellas el ticket queda en la del usuario (lo decide el servidor).
    try {
      const scope = await this.api.scope();
      this.areaScope.set(scope);
      this.area.set(scope.defaultArea);
    } catch {
      this.areaScope.set(null);
    }
  }

  protected levelKey(level: string): MessageKey {
    return `tickets.level.${level}` as MessageKey;
  }

  protected urgencyKey(level: string): MessageKey {
    return `tickets.urgency.${level}` as MessageKey;
  }

  protected valid(): boolean {
    return !!this.clientId && !!this.title.trim() && !!this.description.trim();
  }

  protected async create(): Promise<void> {
    if (!this.valid() || this.busy()) return;
    this.busy.set(true);
    this.error.set(null);
    try {
      const created = await this.api.create({
        ticketType: this.type(), scope: this.scope, clientId: this.clientId, teamId: this.teamId || undefined,
        impact: this.impact(), urgency: this.urgency(), title: this.title.trim(), description: this.description.trim(),
        parentId: this.parent?.parentId,
        territorialUnitId: this.place()?.territorialUnitId, assetId: this.place()?.assetId,
        area: this.area() || undefined,
      });
      this.dialogRef.close(created.id);
    } catch (error) {
      this.error.set(problemDetail(error, this.i18n.t('tickets.error.create')));
    } finally {
      this.busy.set(false);
    }
  }
}
