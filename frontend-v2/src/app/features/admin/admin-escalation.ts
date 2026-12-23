import { ChangeDetectionStrategy, Component, OnInit, computed, inject, input, signal } from '@angular/core';
import { Area, AreasService } from '../../core/areas/areas.service';
import { FormsModule } from '@angular/forms';
import { MatIconModule } from '@angular/material/icon';
import {
  Asset,
  EscalationScope,
  EscalationService,
  Policy,
  EscalationPool,
  SocService,
} from '../../core/escalation/escalation.service';
import { Organization, OrganizationsService, TeamSummary } from '../../core/organizations/organizations.service';
import { TerritoryService } from '../../core/territory/territory.service';
import { TerritorialUnit } from '../../core/territory/territory.models';
import { ModuleAccessService } from '../../core/auth/module-access.service';
import { I18nService } from '../../core/i18n/i18n.service';
import { MessageKey } from '../../core/i18n/messages';
import { problemDetail } from '../../core/http-error';
import { MaintenanceWindowsComponent } from '../escalation/maintenance-windows';
import { AdminEscalationPoolsComponent } from './admin-escalation-pools';
import { EscalationStepsComponent } from './escalation-steps';
import { RowActionDirective } from '../../shared/row-action';

import '../../core/i18n/packs/admin';
type ScopeKind = 'asset' | 'unit' | 'service';

/**
 * Administración del motor de escalamiento (Fase 7), re-vestido con los
 * componentes del artboard "Administración": políticas a la izquierda y los
 * pasos de la elegida a la derecha, servicios SOC y ventanas de
 * mantenimiento. Portado en espíritu de "Flujo" y "Mantenimientos" del
 * legacy, pero sobre equipos en vez de contactos sueltos por paso. Solo
 * ofrece los destinos de los módulos que aplican (sin avisos de "apagado").
 */
@Component({
  selector: 'app-admin-escalation',
  standalone: true,
  imports: [RowActionDirective, FormsModule, MatIconModule, MaintenanceWindowsComponent, AdminEscalationPoolsComponent, EscalationStepsComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './admin-escalation.html',
  styles: `
    :host { display: flex; flex-direction: column; gap: 16px; }
    mat-icon { width: 16px; height: 16px; font-size: 16px; }
    .ea__lead { padding-bottom: 0; }
    .ea__svc-actions { white-space: nowrap; text-align: right; }
    .ea__svc-actions .adm-btn + .adm-btn { margin-left: 6px; }
    .ea__svc--off td { color: var(--text-muted); }
    .ea__svc--off .pill { margin-left: 6px; }
    .ea__form { padding: 12px 14px; border-bottom: 1px solid var(--border-subtle); }
    .ea__name { margin-top: 3px; }
    .ea__confirm { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 8px; font-size: 12px; }
    .ea__reminder { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 8px; padding: 10px 14px; border-bottom: 1px solid var(--border-subtle); }
    .ea__reminder .adm-field { flex: 1 1 260px; }
    .ea__owner { display: flex; flex-wrap: wrap; gap: 6px; }
  `,
})
export class AdminEscalationComponent implements OnInit {
  protected readonly i18n = inject(I18nService);
  private readonly api = inject(EscalationService);
  private readonly orgs = inject(OrganizationsService);
  private readonly territory = inject(TerritoryService);
  private readonly modules = inject(ModuleAccessService);

  protected readonly socEnabled = this.modules.escSoc;
  protected readonly nocEnabled = this.modules.escNoc;
  private readonly areasApi = inject(AreasService);

  /**
   * area: solo las políticas de esa área y las nuevas nacen ahí (Mi equipo de
   * la jefatura, 9e). Sin área es Administración: todas, con su área dueña.
   */
  readonly area = input<string | null>(null);
  protected readonly areaList = signal<Area[]>([]);
  protected areaName(code: string): string {
    return this.areaList().find((a) => a.code === code)?.name ?? code.toUpperCase();
  }
  /** Área dueña de las nuevas políticas en Administración. */
  protected readonly newArea = signal('soc');

  protected async setArea(p: Policy, area: string): Promise<void> {
    if (area === p.area) return;
    await this.run(async () => {
      await this.api.setPolicyArea(p.id, area);
      // Las marcadas de otro departamento se caen: se releen del servidor.
      await this.refreshPolicies();
    });
  }

  /** Las otras áreas del departamento de su área dueña (las que se pueden marcar). */
  protected sameDepartment(p: Policy): Area[] {
    const owner = this.areaList().find((a) => a.code === p.area);
    if (!owner?.departmentId) return [];
    return this.areaList().filter((a) => a.code !== p.area && a.departmentId === owner.departmentId);
  }

  protected async toggleMark(p: Policy, code: string): Promise<void> {
    const marks = (p.areas ?? []).filter((c) => c !== p.area);
    const next = marks.includes(code) ? marks.filter((c) => c !== code) : [...marks, code];
    await this.run(async () => {
      await this.api.setPolicyAreas(p.id, next);
      this.policies.update((list) => list.map((x) => (x.id === p.id ? { ...x, areas: [p.area, ...next] } : x)));
    });
  }
  protected readonly error = signal<string | null>(null);
  protected readonly busy = signal(false);
  protected readonly confirmDelete = signal(false);

  /** Destinos posibles según los módulos que aplican. */
  protected readonly kinds = computed<ScopeKind[]>(() => [...(this.nocEnabled() ? (['asset', 'unit'] as const) : []), ...(this.socEnabled() ? (['service'] as const) : [])]);

  protected readonly policies = signal<Policy[]>([]);
  protected readonly teams = signal<TeamSummary[]>([]);
  protected readonly services = signal<SocService[]>([]);
  protected readonly clients = signal<Organization[]>([]);
  private readonly assets = signal<Asset[]>([]);
  private readonly units = signal<TerritorialUnit[]>([]);

  protected readonly selectedId = signal<string | null>(null);
  protected readonly selected = computed(() => this.policies().find((p) => p.id === this.selectedId()) ?? null);

  protected readonly policyKind = signal<ScopeKind>('asset');
  protected readonly policyTarget = signal('');
  /** Pools con nombre (POOL de Nexo…): se agregan a un llamado como una persona. */
  protected readonly pools = signal<EscalationPool[]>([]);
  protected readonly svcOrg = signal('');
  protected readonly svcName = signal('');
  protected readonly svcCode = signal('');
  /** Servicio en edición (nombre y código en la misma fila). */
  protected readonly svcEdit = signal<{ id: string; name: string; code: string } | null>(null);
  /** El servicio que se está por borrar, y el error junto a la tabla (no arriba de la página). */
  protected readonly svcDeleting = signal<string | null>(null);
  protected readonly svcError = signal<string | null>(null);

  protected readonly targetOptions = computed(() => this.optionsFor(this.policyKind()));

  async ngOnInit(): Promise<void> {
    await this.modules.load();
    if (!this.nocEnabled()) {
      this.policyKind.set('service');
    }
    await this.run(async () => {
      await Promise.all([
        this.refreshPolicies(),
        this.area() ? null : this.areasApi.areas().then((a) => this.areaList.set(a.filter((x) => x.active))),
        this.orgs.listTeams().then((t) => this.teams.set(t.filter((x) => x.active))),
        this.api.listPools().then((p) => this.pools.set(p)),
        this.nocEnabled() ? this.api.listAssets().then((a) => this.assets.set(a)) : null,
        this.nocEnabled() ? this.territory.list(1, 5000).then((r) => this.units.set(r.units)) : null,
        this.socEnabled() ? this.refreshServices() : null,
        this.socEnabled() ? this.orgs.list({ clients: true, active: true }).then((o) => this.clients.set(o)) : null,
      ]);
    });
  }

  private optionsFor(kind: ScopeKind): { id: string; label: string }[] {
    switch (kind) {
      case 'asset':
        return this.assets().map((a) => ({ id: a.id, label: `${a.name} (${a.code})` }));
      case 'unit':
        return this.units().filter((u) => u.active).map((u) => ({ id: u.id, label: `${'— '.repeat(u.depth)}${u.name}` }));
      default:
        return this.services()
          .map((s) => ({ id: s.id, label: serviceLabel(s) }))
          .sort((a, b) => a.label.localeCompare(b.label));
    }
  }

  private scopeOf(kind: ScopeKind, id: string): EscalationScope {
    if (kind === 'asset') return { assetId: id };
    if (kind === 'unit') return { territorialUnitId: id };
    return { serviceId: id };
  }

  protected kindOf(s: EscalationScope): ScopeKind {
    if (s.assetId) return 'asset';
    if (s.territorialUnitId) return 'unit';
    return 'service';
  }

  protected kindKey(kind: ScopeKind): MessageKey {
    return `escAdmin.kind.${kind}` as MessageKey;
  }

  /** El nombre del activo, zona o servicio al que apunta. */
  protected targetName(s: EscalationScope): string {
    if (s.assetId) {
      const a = this.assets().find((x) => x.id === s.assetId);
      return a ? a.name : s.assetId;
    }
    if (s.territorialUnitId) {
      const u = this.units().find((x) => x.id === s.territorialUnitId);
      return u ? `${u.name} (${u.code})` : s.territorialUnitId;
    }
    const svc = this.services().find((x) => x.id === s.serviceId);
    return svc ? serviceLabel(svc) : (s.serviceId ?? '');
  }

  protected stepsSummary(p: Policy): string {
    if (p.steps.length === 0) return this.i18n.t('escAdmin.noStepsShort');
    return p.steps.map((s) => `${s.stepOrder}. ${s.title}`).join(' → ');
  }

  /** Recordatorio del cliente bajo el flujo de llamados ("Llamar 3 veces y 1 minuto por cada llamada"). */
  protected readonly reminder = signal('');

  protected async saveReminder(p: Policy): Promise<void> {
    await this.run(async () => {
      await this.api.setPolicyReminder(p.id, this.reminder().trim());
      this.policies.update((list) => list.map((x) => (x.id === p.id ? { ...x, reminder: this.reminder().trim() || undefined } : x)));
    });
  }

  protected select(p: Policy): void {
    this.selectedId.set(p.id);
    this.reminder.set(p.reminder ?? '');
    this.confirmDelete.set(false);
  }

  /** El editor de llamados devuelve la política ya guardada. */
  protected replacePolicy(policy: Policy): void {
    this.policies.update((list) => list.map((x) => (x.id === policy.id ? { ...x, steps: policy.steps } : x)));
  }

  protected async createPolicy(): Promise<void> {
    await this.run(async () => {
      const p = await this.api.createPolicy(this.scopeOf(this.policyKind(), this.policyTarget()), this.area() ?? this.newArea());
      this.policyTarget.set('');
      await this.refreshPolicies();
      this.selectedId.set(p.id);
    });
  }

  protected async deletePolicy(p: Policy): Promise<void> {
    this.confirmDelete.set(false);
    await this.run(async () => {
      await this.api.deletePolicy(p.id);
      if (this.selectedId() === p.id) this.selectedId.set(null);
      await this.refreshPolicies();
    });
  }

  protected async createService(): Promise<void> {
    await this.run(async () => {
      await this.api.createService({ organizationId: this.svcOrg(), name: this.svcName().trim(), code: this.svcCode().trim() });
      this.svcName.set('');
      this.svcCode.set('');
      await this.refreshServices();
    });
  }

  protected editService(s: SocService): void {
    this.svcEdit.set({ id: s.id, name: s.name, code: s.code });
  }

  protected async saveService(): Promise<void> {
    const e = this.svcEdit();
    if (!e) return;
    await this.run(async () => {
      await this.api.updateService(e.id, { name: e.name.trim(), code: e.code.trim() });
      this.svcEdit.set(null);
      await this.refreshServices();
    });
  }

  /** Desactivar no borra: deja de ofrecerse, lo ya registrado lo conserva. */
  protected async toggleService(s: SocService): Promise<void> {
    await this.run(async () => {
      await this.api.updateService(s.id, { active: !s.active });
      await this.refreshServices();
    });
  }

  /** Borrar es para lo creado por error: con registros el servidor responde 409 y se desactiva. */
  protected async deleteService(s: SocService): Promise<void> {
    this.svcError.set(null);
    this.busy.set(true);
    try {
      await this.api.deleteService(s.id);
      this.svcDeleting.set(null);
      await this.refreshServices();
    } catch (error) {
      this.svcError.set(problemDetail(error, this.i18n.t('escAdmin.error')));
    } finally {
      this.busy.set(false);
    }
  }

  private async refreshPolicies(): Promise<void> {
    this.policies.set(await this.api.listPolicies(this.area()));
  }

  private async refreshServices(): Promise<void> {
    this.services.set(await this.api.listServices());
  }

  private async run(action: () => Promise<unknown>): Promise<void> {
    this.error.set(null);
    this.busy.set(true);
    try {
      await action();
    } catch (error) {
      this.error.set(problemDetail(error, this.i18n.t('escAdmin.error')));
    } finally {
      this.busy.set(false);
    }
  }
}

/** "Cliente · Servicio": varios clientes tienen un servicio con el mismo nombre. */
function serviceLabel(s: { name: string; organizationName?: string | null }): string {
  return [s.organizationName, s.name].filter(Boolean).join(' · ');
}
