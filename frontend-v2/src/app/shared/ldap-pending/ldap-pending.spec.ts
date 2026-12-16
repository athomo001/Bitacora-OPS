import { TestBed } from '@angular/core/testing';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideHttpClient } from '@angular/common/http';
import { LdapPendingComponent } from './ldap-pending';

describe('Por ubicar (spec/20)', () => {
  const settle = () => new Promise((resolve) => setTimeout(resolve));

  it('las áreas que comparten equipo se marcan juntas y ubica con el nivel elegido', async () => {
    TestBed.configureTestingModule({ imports: [LdapPendingComponent], providers: [provideHttpClient(), provideHttpClientTesting()] });
    const http = TestBed.inject(HttpTestingController);
    const fixture = TestBed.createComponent(LdapPendingComponent);
    const el = fixture.nativeElement as HTMLElement;
    const button = (text: string) => [...el.querySelectorAll('button')].find((b) => b.textContent?.trim() === text)!;
    const show = async () => {
      await settle();
      fixture.detectChanges();
    };
    fixture.detectChanges();
    const areas = [{ code: 'a1', name: 'Área 1', shared: true }, { code: 'a2', name: 'Área 2', shared: true }, { code: 'a3', name: 'Área 3', shared: false }];
    http.expectOne('/api/ldap/pending').flush({ data: { people: [{ id: 'p1', name: 'Camila', username: 'c', departmentName: 'Departamento A', areas, current: ['Área 9'] }], levels: [{ id: 'n1', name: 'N1' }, { id: 'n2', name: 'N2' }] } });
    await show();
    expect(el.textContent).toContain('Hoy está en Área 9');
    expect(button('Ubicar').disabled).toBe(true);
    button('Área 2').click();
    button('N2').click();
    await show();
    expect(button('Área 1').getAttribute('aria-pressed')).toBe('true');
    expect(button('Área 3').getAttribute('aria-pressed')).toBe('false');
    button('Ubicar').click();
    const req = http.expectOne('/api/ldap/pending/p1');
    expect(req.request.body).toEqual({ areas: ['a1', 'a2'], levelId: 'n2' });
    req.flush({ data: { people: [], levels: [] } });
    await show();
    expect(el.querySelector('section')).toBeNull();
  });
});
