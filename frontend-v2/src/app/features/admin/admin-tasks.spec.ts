import { TestBed } from '@angular/core/testing';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideHttpClient } from '@angular/common/http';
import { AdminTasksComponent } from './admin-tasks';

const NOW = new Date().toISOString();
const TASKS = [
  { name: 'agendaHandler.Generate', intervalSeconds: 600, runs: 4, failures: 0, lastRunAt: NOW, lastOkAt: NOW, lastDurationMs: 12 },
  { name: 'backupService.RunScheduled', intervalSeconds: 60, runs: 9, failures: 2, lastRunAt: NOW, lastOkAt: null, lastDurationMs: 40, lastError: 'sin espacio en disco' },
  { name: 'tarea.sin.texto', intervalSeconds: 3600, runs: 0, failures: 0, lastRunAt: null, lastOkAt: null, lastDurationMs: 0 },
];

describe('AdminTasksComponent', () => {
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({ imports: [AdminTasksComponent], providers: [provideHttpClient(), provideHttpClientTesting()] });
    httpMock = TestBed.inject(HttpTestingController);
  });

  it('muestra primero la tarea que falla, con su error y el resumen', async () => {
    const fixture = TestBed.createComponent(AdminTasksComponent);
    fixture.detectChanges();
    httpMock.expectOne('/api/config/tasks').flush({ data: TASKS });
    await fixture.whenStable();
    fixture.detectChanges();

    const rows = Array.from<HTMLElement>(fixture.nativeElement.querySelectorAll('tbody tr'));
    expect(rows.length).toBe(3);
    expect(rows[0].textContent).toContain('Respaldos automáticos');
    expect(rows[0].textContent).toContain('sin espacio en disco');
    expect(rows[0].textContent).toContain('Falló');
    expect(rows[1].textContent).toContain('Bien');
    expect(rows[2].textContent).toContain('tarea.sin.texto'); // sin texto propio: el nombre técnico
    expect(rows[2].textContent).toContain('Aún no corre');
    expect(fixture.nativeElement.querySelector('.tk__summary').textContent).toContain('1 con falla');
  });

  it('si el servidor no responde, avisa en vez de quedar vacío', async () => {
    const fixture = TestBed.createComponent(AdminTasksComponent);
    fixture.detectChanges();
    httpMock.expectOne('/api/config/tasks').flush('x', { status: 500, statusText: 'Error' });
    await fixture.whenStable();
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('[role=alert]')?.textContent).toContain('No se pudo leer');
  });
});
