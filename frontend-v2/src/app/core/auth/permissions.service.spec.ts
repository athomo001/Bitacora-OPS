import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { AuthService } from './auth.service';
import { PermissionsService } from './permissions.service';

describe('PermissionsService', () => {
  it('el auditor y el invitado no escriben, y al cambiar de cuenta se piden de nuevo', async () => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
    const httpMock = TestBed.inject(HttpTestingController);
    const perms = TestBed.inject(PermissionsService);
    const enterAs = async (role: string) => {
      TestBed.inject(AuthService).acceptToken(`token-${role}`);
      const loaded = perms.load();
      httpMock.expectOne('/api/users/me').flush({ data: { id: role, role } });
      httpMock.expectOne('/api/users/me/capabilities').flush({ data: { moduleScope: 'both', capabilities: [] } });
      await loaded;
      return perms.canWrite();
    };
    expect([await enterAs('admin'), await enterAs('auditor'), await enterAs('guest'), await enterAs('user')]).toEqual([true, false, false, true]);
    expect(perms.isAdmin()).toBe(false);
    localStorage.clear();
  });
});
