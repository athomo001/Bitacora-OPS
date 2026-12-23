import { TestBed } from '@angular/core/testing';
import { AdminEscalationPoolsComponent } from './admin-escalation-pools';
import { EscalationService } from '../../core/escalation/escalation.service';
import { OrganizationsService } from '../../core/organizations/organizations.service';
import { DirectoryService } from '../../core/directory/directory.service';
import { AreasService } from '../../core/areas/areas.service';

/** Pools con área dueña: se ven dentro de su departamento (spec/16 §3.7, fase 3). */
const AREAS = [
  { id: 'a-soc', code: 'soc', name: 'SOC', active: true },
  { id: 'a-ti', code: 'ti', name: 'TI', active: true },
];
const POOL = { id: 'p1', name: 'Redes', active: true, members: 0, usedIn: 0, area: 'soc' };
const settle = () => new Promise((resolve) => setTimeout(resolve));

describe('Administración → Pools (área dueña)', () => {
  async function render(api: Record<string, unknown>) {
    TestBed.configureTestingModule({
      imports: [AdminEscalationPoolsComponent],
      providers: [
        { provide: EscalationService, useValue: { listPools: async () => [POOL], listPoolMembers: async () => [], setPoolMembers: async () => undefined, ...api } },
        { provide: OrganizationsService, useValue: { list: async () => [] } },
        { provide: DirectoryService, useValue: { search: async () => [] } },
        { provide: AreasService, useValue: { areas: async () => AREAS } },
      ],
    });
    const fixture = TestBed.createComponent(AdminEscalationPoolsComponent);
    fixture.detectChanges();
    await settle();
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    const choose = async (name: string, value: string) => {
      const select = el.querySelector(`[name="${name}"]`) as HTMLSelectElement;
      select.value = value;
      select.dispatchEvent(new Event('change'));
      fixture.detectChanges();
      await settle();
    };
    return { fixture, el, choose };
  }

  it('crea el pool en el área elegida y muestra el área de cada uno', async () => {
    const createPool = vi.fn(async (p: { name: string; area?: string }) => ({ ...POOL, id: 'p2', name: p.name, area: p.area }));
    const { fixture, el, choose } = await render({ createPool });
    expect(el.querySelector('tbody tr')?.textContent).toContain('SOC');
    const name = el.querySelector('[name="poolName"]') as HTMLInputElement;
    name.value = 'Mesa';
    name.dispatchEvent(new Event('input'));
    await choose('poolArea', 'ti');
    (el.querySelector('form button[type="submit"]') as HTMLButtonElement).click();
    await settle();
    fixture.detectChanges();
    expect(createPool).toHaveBeenCalledWith({ name: 'Mesa', organizationId: undefined, area: 'ti' });
  });

  it('cambia el área dueña de un pool al guardar', async () => {
    const patchPool = vi.fn(async () => POOL);
    const { fixture, el, choose } = await render({ patchPool });
    (el.querySelector('tbody tr') as HTMLElement).click();
    await settle();
    fixture.detectChanges();
    await choose('editArea', 'ti');
    (el.querySelector('.ep__actions .adm-btn--primary') as HTMLButtonElement).click();
    await settle();
    expect(patchPool).toHaveBeenCalledWith('p1', { area: 'ti' });
  });
});
