import { ChangeDetectionStrategy, Component, OnInit, inject, signal } from '@angular/core';
import { MatIconModule } from '@angular/material/icon';
import { AreasService, CsmPerson } from '../../core/areas/areas.service';
import { problemDetail } from '../../core/http-error';
import { I18nService } from '../../core/i18n/i18n.service';

import '../../core/i18n/packs/departments';

/**
 * Administración → Departamentos y áreas → «CSM que ven todo» (spec/16
 * §3.7.3): el alcance de la CSM es explícito; quien no ve todo ve solo lo que
 * se le asigna en cada departamento, y sin nada asignado no ve nada.
 */
@Component({
  selector: 'app-csm-all',
  standalone: true,
  imports: [MatIconModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="adm-card">
      <div class="adm-card__head">
        <h3 class="adm-card__title"><mat-icon>support_agent</mat-icon>{{ i18n.t('dep.csmAll.title') }}</h3>
      </div>
      <p class="adm-card__note">{{ i18n.t('dep.csmAll.hint') }}</p>
      @if (error(); as e) { <p class="adm-error ca__pad" role="alert">{{ e }}</p> }
      <div class="ca__chips ca__pad" role="group" [attr.aria-label]="i18n.t('dep.csmAll.title')">
        @for (p of people(); track p.id) {
          <button type="button" class="seg" [disabled]="busy()" [attr.aria-pressed]="!!p.all" (click)="toggle(p)"><mat-icon>{{ p.all ? 'check_box' : 'check_box_outline_blank' }}</mat-icon>{{ p.name }}</button>
        } @empty {
          <span class="adm-small adm-muted">{{ i18n.t('dep.noCsmPeople') }}</span>
        }
      </div>
    </section>
  `,
  styles: `
    mat-icon { width: 16px; height: 16px; font-size: 16px; margin-right: 4px; }
    .ca__pad { margin: 0; padding: 12px 14px; }
    .ca__chips { display: flex; flex-wrap: wrap; gap: 6px; }
  `,
})
export class CsmAllComponent implements OnInit {
  protected readonly i18n = inject(I18nService);
  private readonly api = inject(AreasService);

  protected readonly people = signal<CsmPerson[]>([]);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);

  async ngOnInit(): Promise<void> {
    try {
      this.people.set(await this.api.csmPeople());
    } catch (e) {
      this.error.set(problemDetail(e, this.i18n.t('dep.error')));
    }
  }

  protected async toggle(p: CsmPerson): Promise<void> {
    const ids = this.people().filter((x) => (x.id === p.id ? !x.all : x.all)).map((x) => x.id);
    this.busy.set(true);
    this.error.set(null);
    try {
      this.people.set(await this.api.setCSMAll(ids));
    } catch (e) {
      this.error.set(problemDetail(e, this.i18n.t('dep.error')));
    } finally {
      this.busy.set(false);
    }
  }
}
