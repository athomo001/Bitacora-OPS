import { TestBed } from '@angular/core/testing';
import { CsmAllComponent } from './csm-all';
import { AreasService } from '../../core/areas/areas.service';

describe('CsmAllComponent (CSM que ven todo)', () => {
  it('marca y desmarca a una CSM sin tocar a las demás', async () => {
    const people = [{ id: 'c1', name: 'María Pérez', all: true }, { id: 'c2', name: 'Ana Silva', all: false }];
    const setCSMAll = vi.fn(async (ids: string[]) => people.map((p) => ({ ...p, all: ids.includes(p.id) })));
    TestBed.configureTestingModule({
      imports: [CsmAllComponent],
      providers: [{ provide: AreasService, useValue: { csmPeople: async () => people, setCSMAll } }],
    });
    const fixture = TestBed.createComponent(CsmAllComponent);
    fixture.detectChanges();
    await new Promise((resolve) => setTimeout(resolve));
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    const chips = () => [...el.querySelectorAll<HTMLButtonElement>('.ca__chips button')];
    expect(chips().map((b) => b.getAttribute('aria-pressed'))).toEqual(['true', 'false']);

    chips()[1].click();
    await new Promise((resolve) => setTimeout(resolve));
    fixture.detectChanges();
    expect(setCSMAll).toHaveBeenCalledWith(['c1', 'c2']);
    expect(chips().map((b) => b.getAttribute('aria-pressed'))).toEqual(['true', 'true']);

    chips()[0].click();
    await new Promise((resolve) => setTimeout(resolve));
    expect(setCSMAll).toHaveBeenLastCalledWith(['c2']);
  });
});
