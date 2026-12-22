import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { signal } from '@angular/core';
import { PermissionsService } from '../../core/auth/permissions.service';
import { SponsorButtonComponent, SponsorCardComponent } from './sponsor';

describe('Patrocinio', () => {
  let httpMock: HttpTestingController;
  const user = signal<{ ldapAccess?: boolean } | null>(null);

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting(), { provide: PermissionsService, useValue: { user } }],
    });
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => httpMock.verify());

  async function flush(fixture: { whenStable(): Promise<unknown>; detectChanges(): void }, data: object): Promise<void> {
    httpMock.expectOne('/api/sponsor').flush({ data });
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
    fixture.detectChanges();
  }

  it('el botón de la barra crece con los fallos y al super admin le muestra la identidad', async () => {
    user.set({ ldapAccess: true });
    const fixture = TestBed.createComponent(SponsorButtonComponent);
    const el: HTMLElement = fixture.nativeElement;
    fixture.detectChanges();
    await flush(fixture, { visible: true, level: 3, url: 'https://github.com/sponsors/autor' });
    const btn = el.querySelector<HTMLButtonElement>('.sp-btn');
    expect(btn?.classList).toContain('sp-lvl-3');

    btn?.click();
    fixture.detectChanges();
    httpMock.expectOne('/api/sponsor/instance').flush({ data: { instanceId: 'a'.repeat(64) } });
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
    fixture.detectChanges();
    expect(el.querySelector('.sp-go')?.getAttribute('href')).toBe('https://github.com/sponsors/autor');
    expect(el.querySelector('.sp-id')?.textContent).toBe('a'.repeat(64));
  });

  it('desbloqueado, o con un enlace que no es de GitHub, no aparece', async () => {
    user.set(null);
    for (const data of [{ visible: false, level: 0, url: 'https://github.com/sponsors/autor' }, { visible: true, level: 0, url: 'https://otro.ejemplo' }]) {
      const fixture = TestBed.createComponent(SponsorCardComponent);
      fixture.detectChanges();
      await flush(fixture, data);
      expect((fixture.nativeElement as HTMLElement).querySelector('.sp-card')).toBeNull();
    }
  });

  it('la tarjeta del login lleva a GitHub Sponsors', async () => {
    const fixture = TestBed.createComponent(SponsorCardComponent);
    fixture.detectChanges();
    await flush(fixture, { visible: true, level: 0, url: 'https://github.com/sponsors/autor' });
    const link = (fixture.nativeElement as HTMLElement).querySelector<HTMLAnchorElement>('.sp-card a');
    expect(link?.href).toBe('https://github.com/sponsors/autor');
    expect(link?.rel).toBe('noopener noreferrer');
  });
});
