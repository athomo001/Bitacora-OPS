import { Directive, ElementRef, inject } from '@angular/core';
import { I18nService } from '../core/i18n/i18n.service';

/**
 * Fila que se abre con un clic, también con teclado: entra en el orden de Tab,
 * responde a Enter y Espacio y el lector de pantalla lo dice. Sigue siendo una
 * fila (no un botón) para no romper la tabla. Las teclas de los botones que
 * lleva adentro no abren la fila.
 */
@Directive({
  selector: '[appRowAction]',
  host: {
    tabindex: '0',
    '[attr.aria-description]': "i18n.t('common.rowAction')",
    '(keydown.enter)': 'run($event)',
    '(keydown.space)': 'run($event)',
  },
})
export class RowActionDirective {
  protected readonly i18n = inject(I18nService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  protected run(event: Event): void {
    if (event.target !== this.host.nativeElement) return;
    event.preventDefault(); // Espacio bajaría la página
    this.host.nativeElement.click();
  }
}
