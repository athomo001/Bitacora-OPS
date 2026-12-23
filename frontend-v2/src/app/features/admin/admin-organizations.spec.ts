import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { AdminOrganizationsComponent } from './admin-organizations';
import { OrganizationsService } from '../../core/organizations/organizations.service';
import { ModuleAccessService } from '../../core/auth/module-access.service';

const KINDS = [
  { code: 'client', name: 'Cliente', description: null, isClient: true, system: true, organizations: 0 },
  { code: 'mandante', name: 'Mandante', description: null, isClient: true, system: true, organizations: 0 },
  { code: 'internal', name: 'Interna', description: null, isClient: false, system: true, organizations: 0 },
  { code: 'carrier', name: 'Carrier', description: null, isClient: false, system: true, organizations: 0 },
];
const org = (id: string, name: string, type: string, viaOrganizationId: string | null = null, active = true) =>
  ({ id, name, code: id, type, active, viaOrganizationId });
const ORGS = [
  org('us', 'Acme', 'internal'),
  org('m1', 'Nexo', 'mandante'),
  org('c1', 'Globex', 'client', 'm1'),
  org('c2', 'Initech', 'client', 'm1'),
  org('c3', 'Umbrella', 'client'),
  org('c4', 'Apagado', 'client', null, false),
  org('k1', 'EnlaceNet', 'carrier'),
];

describe('AdminOrganizationsComponent (quién atiende a quién)', () => {
  async function render() {
    TestBed.configureTestingModule({
      imports: [AdminOrganizationsComponent],
      providers: [
        { provide: OrganizationsService, useValue: { list: async () => ORGS, listTypes: async () => KINDS, listLogSources: async () => [] } },
        { provide: ModuleAccessService, useValue: { load: async () => undefined, soc: signal(true), noc: signal(true) } },
      ],
    });
    const fixture = TestBed.createComponent(AdminOrganizationsComponent);
    fixture.detectChanges();
    await new Promise((resolve) => setTimeout(resolve));
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }

  it('separa quién nos contrata, a quién atendemos directo y a quién contratamos', async () => {
    const el = await render();
    const rows = [...el.querySelectorAll('.org__map > li')].map((li) => li.textContent?.replace(/\s+/g, ' ') ?? '');
    expect(rows.length).toBe(3);
    // Nexo contrata a Acme para atender a Globex e Initech; Nexo no aparece como cliente directo.
    expect(rows[0]).toContain('Nexo contrata a Acme para atender a sus clientes: Globex, Initech');
    // Directo: solo los activos sin mandante.
    expect(rows[1]).toContain('Umbrella');
    expect(rows[1]).not.toContain('Nexo');
    expect(rows[1]).not.toContain('Apagado');
    // Al revés: Acme contrata al carrier.
    expect(rows[2]).toContain('EnlaceNet');
    expect(rows[2]).toContain('la flecha va al revés');
    expect(el.textContent).not.toContain('crea tu empresa con el tipo Interna');
  });
});
