import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { AdminEscalationComponent } from './admin-escalation';
import { EscalationService, Policy } from '../../core/escalation/escalation.service';
import { OrganizationsService } from '../../core/organizations/organizations.service';
import { TerritoryService } from '../../core/territory/territory.service';
import { ModuleAccessService } from '../../core/auth/module-access.service';
import { AreasService } from '../../core/areas/areas.service';

/**
 * Políticas por departamento (spec/16 §3.7, fase 3): la ve su área dueña y
 * las que se marcan de su mismo departamento; las de otro no se ofrecen.
 */
const AREAS = [
  { id: 'a-soc', code: 'soc', name: 'SOC', active: true, departmentId: 'cdc' },
  { id: 'a-noc', code: 'noc', name: 'NOC', active: true, departmentId: 'cdc' },
  { id: 'a-ti', code: 'ti', name: 'TI', active: true, departmentId: 'dti' },
];
const POLICY = { id: 'p1', serviceId: 's1', active: true, steps: [], area: 'noc', areas: ['noc', 'soc'], editable: true } as Policy;

type Internals = {
  policies: ReturnType<typeof signal<Policy[]>>;
  sameDepartment(p: Policy): { code: string }[];
  toggleMark(p: Policy, code: string): Promise<void>;
};

describe('Administración → Escalamiento (áreas de la política)', () => {
  async function render(api: Record<string, unknown>) {
    TestBed.configureTestingModule({
      imports: [AdminEscalationComponent],
      providers: [
        { provide: EscalationService, useValue: { listPolicies: async () => [POLICY], listPools: async () => [], ...api } },
        { provide: OrganizationsService, useValue: { listTeams: async () => [], list: async () => [] } },
        { provide: TerritoryService, useValue: { list: async () => ({ units: [] }) } },
        { provide: ModuleAccessService, useValue: { load: async () => undefined, escSoc: signal(false), escNoc: signal(false) } },
        { provide: AreasService, useValue: { areas: async () => AREAS } },
      ],
    });
    // Solo la lógica: la plantilla arrastra ventanas, pools y llamados.
    TestBed.overrideComponent(AdminEscalationComponent, { set: { template: '', imports: [] } });
    const fixture = TestBed.createComponent(AdminEscalationComponent);
    fixture.detectChanges();
    await new Promise((resolve) => setTimeout(resolve));
    return fixture.componentInstance as unknown as Internals;
  }

  it('ofrece solo las otras áreas del departamento de la dueña', async () => {
    const c = await render({});
    expect(c.sameDepartment(POLICY).map((a) => a.code)).toEqual(['soc']);
    expect(c.sameDepartment({ ...POLICY, area: 'ti' }).map((a) => a.code)).toEqual([]);
  });

  it('desmarcar SOC la deja solo de NOC', async () => {
    const setPolicyAreas = vi.fn(async () => undefined);
    const c = await render({ setPolicyAreas });
    await c.toggleMark(POLICY, 'soc');
    expect(setPolicyAreas).toHaveBeenCalledWith('p1', []);
    expect(c.policies().find((p) => p.id === 'p1')?.areas).toEqual(['noc']);
  });
});
