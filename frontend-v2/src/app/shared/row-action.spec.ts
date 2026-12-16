import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { RowActionDirective } from './row-action';

@Component({
  imports: [RowActionDirective],
  template: `<table><tr appRowAction (click)="opened.set(opened() + 1)"><td><button type="button">x</button></td></tr></table>`,
})
class HostComponent {
  readonly opened = signal(0);
}

describe('RowActionDirective', () => {
  it('abre con Enter y Espacio, no con las teclas de un botón interior', () => {
    const fixture = TestBed.createComponent(HostComponent);
    fixture.detectChanges();
    const row = (fixture.nativeElement as HTMLElement).querySelector('tr')!;
    const press = (el: Element, key: string) => el.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
    expect(row.tabIndex).toBe(0);
    press(row, 'Enter');
    press(row, ' ');
    expect(fixture.componentInstance.opened()).toBe(2);
    press(row.querySelector('button')!, 'Enter');
    expect(fixture.componentInstance.opened()).toBe(2);
  });
});
