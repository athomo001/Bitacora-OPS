import { ChangeDetectionStrategy, Component, OnInit, computed, inject, input, output, signal } from '@angular/core';
import { MatIconModule } from '@angular/material/icon';
import { LdapConfig, LdapGroup, LdapRule, LdapService } from '../../core/ldap/ldap.service';
import { Area, AreasService, Department, Level } from '../../core/areas/areas.service';
import { I18nService } from '../../core/i18n/i18n.service';
import { problemDetail } from '../../core/http-error';
import { LdapPendingComponent } from '../../shared/ldap-pending/ldap-pending';

import '../../core/i18n/packs/ldap';

/** La carpeta de un grupo: su DN sin el nombre. */
export function parentDn(dn: string): string {
  return dn.replace(/^(?:\\.|[^,\\])*,/, '');
}

/** LDAP → Reglas: se busca un grupo del dominio por su nombre y se le pone un departamento. */
@Component({
  selector: 'app-admin-ldap-rules',
  standalone: true,
  imports: [MatIconModule, LdapPendingComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (error(); as e) { <p class="adm-error" role="alert">{{ e }}</p> }
    <section class="adm-card">
      <div class="adm-card__head">
        <h3 class="adm-card__title">{{ i18n.t('ldap.rules.title') }}</h3>
        <button type="button" class="adm-btn adm-btn--primary adm-push" [disabled]="adding()" (click)="open()"><mat-icon>add</mat-icon>{{ i18n.t('ldap.rules.new') }}</button>
      </div>

      @if (adding()) {
        <div class="adm-card__body ld__cols lr__form">
          <form class="adm-field" (submit)="$event.preventDefault(); search()">
            <label class="adm-label" for="ldapGroupSearch">1. {{ i18n.t('ldap.rules.search') }}</label>
            <span class="ld__line">
              <input id="ldapGroupSearch" class="adm-input ld__grow" name="ldapGroupSearch" autocomplete="off" [value]="query()" (input)="query.set($any($event.target).value)" />
              <button type="submit" class="adm-btn" [disabled]="busy()">{{ i18n.t('ldap.rules.find') }}</button>
            </span>
            <span class="adm-hint">{{ i18n.t('ldap.rules.searchHint') }}</span>
            @if (found(); as f) {
              @if (f.groups.length) {
                <div class="ld__groups">
                  @for (g of f.groups; track g.id) {
                    <button type="button" class="ld__group" [attr.aria-pressed]="group()?.id === g.id" (click)="pick(g)">{{ g.name }} <span class="ld__dn">· {{ parentDn(g.dn) }}</span></button>
                  }
                </div>
                @if (f.more) { <span class="adm-hint">{{ i18n.tf('ldap.rules.more', f.groups.length) }}</span> }
              } @else {
                <span class="adm-hint" role="status">{{ i18n.t('ldap.rules.none') }}</span>
              }
            }
          </form>

          <div class="ld__body">
            <div class="adm-field">
              <span class="adm-label">2. {{ i18n.t('ldap.rules.department') }}</span>
              <div class="ld__line" role="group" [attr.aria-label]="i18n.t('ldap.rules.department')">
                @for (d of departments(); track d.id) {
                  <button type="button" class="seg" [attr.aria-pressed]="departmentId() === d.id" (click)="setDepartment(d.id)">{{ d.name }}</button>
                }
                @if (newDepartment() === null) {
                  <button type="button" class="seg" (click)="newDepartment.set('')"><mat-icon>add</mat-icon>{{ i18n.t('ldap.rules.newDepartment') }}</button>
                }
              </div>
              @if (newDepartment() !== null) {
                <form class="ld__line" (submit)="$event.preventDefault(); createDepartment()">
                  <input class="adm-input ld__grow" name="ldapNewDepartment" maxlength="80" autocomplete="off" [attr.aria-label]="i18n.t('ldap.rules.departmentName')" [placeholder]="i18n.t('ldap.rules.departmentName')"
                    [value]="newDepartment()" (input)="newDepartment.set($any($event.target).value)" />
                  <button type="submit" class="adm-btn" [disabled]="busy() || !newDepartment()!.trim()">{{ i18n.t('ldap.rules.createDepartment') }}</button>
                  <button type="button" class="adm-btn" (click)="newDepartment.set(null)">{{ i18n.t('ldap.cancel') }}</button>
                </form>
              }
            </div>
            @if (department(); as d) {
              <div class="adm-field">
                <span class="adm-label">3. {{ i18n.t('ldap.rules.lands') }}</span>
                <div class="ld__line" role="group" [attr.aria-label]="i18n.t('ldap.rules.lands')">
                  <button type="button" class="seg" [attr.aria-pressed]="!areaCode()" (click)="areaCode.set('')">{{ i18n.t('ldap.pending') }}</button>
                  @for (a of departmentAreas(); track a.code) {
                    <button type="button" class="seg" [attr.aria-pressed]="areaCode() === a.code" (click)="areaCode.set(a.code)">{{ a.name }}</button>
                  }
                </div>
                @if (areaCode()) {
                  <div class="ld__line" role="group" [attr.aria-label]="i18n.t('ldap.level')">
                    <span class="adm-hint">{{ i18n.t('ldap.level') }}</span>
                    @for (l of levels(); track l.id) {
                      <button type="button" class="seg" [attr.aria-pressed]="levelId() === l.id" (click)="levelId.set(l.id)">{{ l.name }}</button>
                    }
                  </div>
                }
              </div>
              @if (group()) {
                <div class="adm-field" aria-live="polite">
                  <span class="adm-label">4. {{ i18n.t('ldap.rules.effect') }}</span>
                  @if (preview(); as p) {
                    <p class="lr__effect">{{ i18n.tf('ldap.rules.people', (p.more ? '+' : '') + p.members).replace('{d}', d.name) }}
                      {{ areaCode() ? i18n.tf('ldap.rules.effectArea', areaText()) : i18n.t('ldap.rules.effectPending') }}
                      @if (p.accounts) { {{ i18n.tf('ldap.rules.accounts', p.accounts) }} }</p>
                  } @else { <span class="adm-hint">{{ i18n.t('ldap.reading') }}</span> }
                </div>
              }
            }
            <div class="ld__line">
              <button type="button" class="adm-btn adm-btn--primary" [disabled]="busy() || !group() || !department()" (click)="create()">{{ i18n.t('ldap.rules.create') }}</button>
              <button type="button" class="adm-btn" (click)="adding.set(false)">{{ i18n.t('ldap.cancel') }}</button>
            </div>
          </div>
        </div>
      }

      @if (rules(); as list) {
        @if (list.length) {
          <div class="adm-table-wrap">
            <table class="adm-table">
              <thead><tr><th>{{ i18n.t('ldap.rules.group') }}</th><th>{{ i18n.t('ldap.rules.departmentCol') }}</th><th>{{ i18n.t('ldap.rules.lands') }}</th><th class="adm-num">{{ i18n.t('ldap.rules.peopleCol') }}</th><th></th></tr></thead>
              <tbody>
                @for (r of list; track r.id) {
                  <tr>
                    <td><strong>{{ r.groupName }}</strong>&ngsp;<span class="ld__dn">· {{ parentDn(r.groupDn) }}</span></td>
                    <td>{{ r.departmentName }}</td>
                    <td>{{ r.areaName ? r.areaName + (r.levelName ? ', ' + r.levelName : '') : i18n.t('ldap.pending') }}</td>
                    <td class="adm-num">{{ r.members }}</td>
                    <td class="lr__act">
                      @if (removing() === r.id) {
                        <span class="adm-hint">{{ i18n.t('ldap.rules.removeAsk') }}</span>
                        <button type="button" class="adm-btn" (click)="removing.set(null)">{{ i18n.t('ldap.cancel') }}</button>
                        <button type="button" class="adm-btn adm-btn--danger" [disabled]="busy()" (click)="remove(r)">{{ i18n.t('ldap.rules.remove') }}</button>
                      } @else {
                        <button type="button" class="adm-btn" [attr.aria-label]="i18n.t('ldap.rules.remove') + ' ' + r.groupName" (click)="removing.set(r.id)">{{ i18n.t('ldap.rules.remove') }}</button>
                      }
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
        } @else if (!adding()) {
          <p class="adm-empty">{{ i18n.t('ldap.rules.empty') }}</p>
        }
      }
    </section>

    <app-ldap-pending />

    <div class="ld__cols">
      <section class="adm-card adm-card__body ld__body">
        <h3 class="adm-card__title">{{ i18n.t('ldap.noGroup') }}</h3>
        <div class="ld__line" role="group" [attr.aria-label]="i18n.t('ldap.noGroup')">
          <button type="button" class="seg" [attr.aria-pressed]="!config().requireRule" [disabled]="busy()" (click)="requireRule(false)">{{ i18n.t('ldap.noGroup.enters') }}</button>
          <button type="button" class="seg" [attr.aria-pressed]="config().requireRule" [disabled]="busy() || (!config().requireRule && !rules()?.length)" (click)="requireRule(true)">{{ i18n.t('ldap.noGroup.blocked') }}</button>
        </div>
        <p class="adm-muted">{{ i18n.t(config().requireRule ? 'ldap.noGroup.blockedHint' : 'ldap.noGroup.entersHint') }}</p>
      </section>
      <section class="adm-card adm-card__body ld__body lr__who">
        <h3 class="adm-card__title">{{ i18n.t('ldap.who') }}</h3>
        <p><strong>{{ i18n.t('ldap.who.domain') }}</strong> {{ i18n.t('ldap.who.domainText') }}</p>
        <p><strong>{{ i18n.t('ldap.who.app') }}</strong> {{ i18n.t('ldap.who.appText') }}</p>
        <p class="adm-muted">{{ i18n.t('ldap.who.local') }}</p>
      </section>
    </div>
  `,
  styleUrl: './admin-ldap.css',
  styles: `
    .lr__form { border-bottom: 1px solid var(--border-subtle); }
    .lr__act { text-align: right; white-space: nowrap; }
    .lr__act > * { margin-left: 6px; }
    .lr__effect, .lr__who p { margin: 0; font-size: 12.5px; line-height: 1.5; }
  `,
})
export class AdminLdapRulesComponent implements OnInit {
  protected readonly i18n = inject(I18nService);
  private readonly api = inject(LdapService);
  private readonly areasApi = inject(AreasService);

  readonly config = input.required<LdapConfig>();
  readonly configChange = output<LdapConfig>();

  protected readonly parentDn = parentDn;
  protected readonly rules = signal<LdapRule[] | null>(null);
  protected readonly departments = signal<Department[]>([]);
  private readonly areas = signal<Area[]>([]);
  protected readonly levels = signal<Level[]>([]);
  protected readonly removing = signal<string | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);

  protected readonly adding = signal(false);
  protected readonly query = signal('');
  protected readonly found = signal<{ groups: LdapGroup[]; more: boolean } | null>(null);
  protected readonly group = signal<LdapGroup | null>(null);
  protected readonly preview = signal<{ members: number; more: boolean; accounts: number } | null>(null);
  protected readonly departmentId = signal('');
  protected readonly newDepartment = signal<string | null>(null);
  protected readonly areaCode = signal('');
  protected readonly levelId = signal('');

  protected readonly department = computed(() => this.departments().find((d) => d.id === this.departmentId()) ?? null);
  protected readonly departmentAreas = computed(() => this.areas().filter((a) => a.active && a.departmentId === this.departmentId()));
  protected readonly areaText = computed(() => {
    const level = this.levels().find((l) => l.id === this.levelId());
    return (this.areas().find((a) => a.code === this.areaCode())?.name ?? '') + (level ? ', ' + level.name : '');
  });

  async ngOnInit(): Promise<void> {
    await this.run(async () => {
      const [rules, departments, areas, levels] = await Promise.all([this.api.rules(), this.areasApi.departments(), this.areasApi.areas(), this.areasApi.levels()]);
      this.rules.set(rules);
      this.departments.set(departments);
      this.areas.set(areas);
      this.levels.set(levels);
    });
  }

  protected open(): void {
    this.query.set('');
    this.found.set(null);
    this.group.set(null);
    this.newDepartment.set(null);
    this.setDepartment('');
    this.adding.set(true);
  }

  protected search(): Promise<void> {
    return this.run(async () => {
      this.group.set(null);
      this.found.set(await this.api.groups(this.query().trim()));
    });
  }

  protected pick(g: LdapGroup): Promise<void> {
    this.group.set(g);
    this.preview.set(null);
    return this.run(async () => {
      const p = await this.api.previewRule(g.id);
      // Si entretanto eligió otro, esta respuesta ya no vale.
      if (this.group() === g) this.preview.set(p);
    });
  }

  protected setDepartment(id: string): void {
    this.departmentId.set(id);
    this.areaCode.set('');
    this.levelId.set(this.levels()[0]?.id ?? '');
  }

  protected createDepartment(): Promise<void> {
    return this.run(async () => {
      const d = await this.areasApi.createDepartment(this.newDepartment()!.trim());
      this.departments.update((all) => [...all, d]);
      this.newDepartment.set(null);
      this.setDepartment(d.id);
    });
  }

  protected create(): Promise<void> {
    return this.run(async () => {
      const areaCode = this.areaCode();
      this.rules.set(await this.api.createRule({ groupId: this.group()!.id, departmentId: this.departmentId(), areaCode, levelId: areaCode ? this.levelId() : '' }));
      this.adding.set(false);
    });
  }

  protected remove(r: LdapRule): Promise<void> {
    return this.run(async () => {
      this.rules.set(await this.api.deleteRule(r.id));
      this.removing.set(null);
    });
  }

  protected requireRule(requireRule: boolean): Promise<void> {
    return this.run(async () => this.configChange.emit(await this.api.options({ requireRule, syncEnabled: this.config().syncEnabled })));
  }

  private async run(fn: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    this.error.set(null);
    try {
      await fn();
    } catch (e) {
      this.error.set(problemDetail(e, this.i18n.t('ldap.actionError')));
    } finally {
      this.busy.set(false);
    }
  }
}
