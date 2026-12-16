/**
 * Contenido de un tooltip de Leaflet como texto: si se le pasa un string lo
 * interpreta como HTML, y un nombre con etiquetas se ejecutaría.
 */
export function textTip(text: string): () => HTMLElement {
  return () => {
    const tip = document.createElement('span');
    tip.textContent = text;
    return tip;
  };
}
