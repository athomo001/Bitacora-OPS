import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { AdminRetentionComponent } from './admin-retention';

describe('AdminRetentionComponent', () => {
  it('muestra los plazos guardados y manda el cambio en años, o null sin límite', async () => {
    TestBed.configureTestingModule({ imports: [AdminRetentionComponent], providers: [provideHttpClient(), provideHttpClientTesting()] });
    const http = TestBed.inject(HttpTestingController);
    const fixture = TestBed.createComponent(AdminRetentionComponent);
    const el = fixture.nativeElement as HTMLElement;
    const settle = async () => {
      fixture.detectChanges();
      await fixture.whenStable();
      fixture.detectChanges();
    };
    fixture.detectChanges();
    http.expectOne('/api/config/retention').flush({ data: { auditYears: 4, entriesYears: null, ticketsYears: null } });
    await settle();
    const [audit, entries] = [...el.querySelectorAll('select')];
    expect(audit.selectedOptions[0].textContent).toBe('4 años');
    expect(entries.selectedOptions[0].textContent).toBe('Sin límite');

    audit.selectedIndex = audit.options.length - 1;
    audit.dispatchEvent(new Event('change'));
    entries.selectedIndex = 0;
    entries.dispatchEvent(new Event('change'));
    await settle();
    el.querySelector<HTMLButtonElement>('button')!.click();
    const req = http.expectOne('/api/config/retention');
    expect(req.request.method).toBe('PUT');
    expect(req.request.body).toEqual({ auditYears: null, entriesYears: 3, ticketsYears: null });
    req.flush({ data: req.request.body });
    await settle();
    expect(el.querySelector('[role="status"]')).not.toBeNull();
  });
});
