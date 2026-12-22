import { registerTexts } from '../registry';

/** Textos del botón de patrocinio (barra lateral y login). */
const ES = {
  'sponsor.button': 'Patrocinar',
  'sponsor.title': 'Apoya Bitácora Ops',
  'sponsor.body': 'Bitácora Ops es software libre y sin publicidad. Si le sirve a tu equipo, puedes apoyar su desarrollo.',
  'sponsor.go': 'Patrocinar en GitHub',
  'sponsor.close': 'Cerrar',
  'sponsor.adminHint': 'Después de patrocinar, envía al autor la identidad de esta instalación:',
  'sponsor.copy': 'Copiar',
  'sponsor.copied': 'Copiada',
};

export type SponsorKey = keyof typeof ES;

const EN: Record<SponsorKey, string> = {
  'sponsor.button': 'Sponsor',
  'sponsor.title': 'Support Bitácora Ops',
  'sponsor.body': 'Bitácora Ops is free software with no ads. If it helps your team, you can support its development.',
  'sponsor.go': 'Sponsor on GitHub',
  'sponsor.close': 'Close',
  'sponsor.adminHint': "After sponsoring, send the author this installation's identity:",
  'sponsor.copy': 'Copy',
  'sponsor.copied': 'Copied',
};

registerTexts(ES, EN);
