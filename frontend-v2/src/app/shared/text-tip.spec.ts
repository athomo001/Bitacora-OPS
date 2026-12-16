import { textTip } from './text-tip';

describe('textTip', () => {
  it('muestra las etiquetas como texto, no las crea', () => {
    const name = '<img src=x onerror=alert(1)>';
    const tip = textTip(name)();
    expect(tip.childElementCount).toBe(0);
    expect(tip.textContent).toBe(name);
  });
});
