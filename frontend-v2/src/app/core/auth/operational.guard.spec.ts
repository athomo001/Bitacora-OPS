import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ActivatedRouteSnapshot, RouterStateSnapshot, UrlTree, provideRouter } from '@angular/router';
import { AuthService } from './auth.service';
import { operationalGuard } from './operational.guard';

describe('operationalGuard (Bitácora)', () => {
  afterEach(() => localStorage.clear());

  async function enterAs(role: string, moduleScope: string): Promise<boolean | UrlTree> {
    TestBed.resetTestingModule();
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])] });
    const httpMock = TestBed.inject(HttpTestingController);
    TestBed.inject(AuthService).acceptToken(`token-${role}-${moduleScope}`);
    const result = TestBed.runInInjectionContext(() => operationalGuard({} as ActivatedRouteSnapshot, {} as RouterStateSnapshot)) as Promise<boolean | UrlTree>;
    httpMock.expectOne('/api/users/me').flush({ data: { id: role, role } });
    httpMock.expectOne('/api/users/me/capabilities').flush({ data: { moduleScope, capabilities: [] } });
    return result;
  }

  it('deja entrar al Operativo de SOC o NOC, al admin y al auditor; a TI lo lleva a la Ticketera', async () => {
    expect(await enterAs('user', 'soc')).toBe(true);
    expect(await enterAs('user', 'noc')).toBe(true);
    expect(await enterAs('admin', 'none')).toBe(true);
    expect(await enterAs('auditor', 'none')).toBe(true);
    const ti = await enterAs('user', 'none');
    expect(ti instanceof UrlTree && ti.toString()).toBe('/tickets');
  });
});
