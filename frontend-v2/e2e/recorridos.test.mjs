// Recorridos de punta a punta: ingresar, crear una entrada y cerrar el turno,
// en un Chrome real contra el servidor real (docs/desarrollo.md §2). Usa el
// Chrome instalado y su protocolo de depuración: no agrega dependencias.
// OJO: escribe en la base. Solo contra una base de prueba.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { after, before, test } from 'node:test';
import { setTimeout as sleep } from 'node:timers/promises';

const { E2E_URL = 'http://127.0.0.1:8090', E2E_USER, E2E_PASSWORD, E2E_SCREENSHOT } = process.env;
const CHROME = process.env.CHROME ?? (process.platform === 'win32' ? 'C:/Program Files/Google/Chrome/Application/chrome.exe' : 'google-chrome');
const run = Date.now().toString(36);

let chrome, profile, socket, send;
const pageErrors = [];

/** Evalúa en la página; `args` viaja como JSON. */
async function page(fn, ...args) {
  const { result, exceptionDetails } = await send('Runtime.evaluate', {
    expression: `(${fn})(...${JSON.stringify(args)})`, awaitPromise: true, returnByValue: true,
  });
  if (exceptionDetails) throw new Error(exceptionDetails.exception?.description ?? exceptionDetails.text);
  return result.value;
}

async function until(what, check, ms = 15_000) {
  const end = Date.now() + ms;
  for (;;) {
    const value = await check();
    if (value) return value;
    if (Date.now() > end) {
      if (E2E_SCREENSHOT) writeFileSync(E2E_SCREENSHOT, Buffer.from((await send('Page.captureScreenshot')).data, 'base64'));
      assert.fail(`No apareció: ${what}\nEn ${await page(() => location.pathname + '\n' + document.body.innerText.slice(0, 1500))}`);
    }
    await sleep(100);
  }
}

/** Espera un elemento visible y habilitado (por selector y texto) y le aplica `action`. */
const onElement = (action) => (selector, text = '') =>
  until(`${selector} ${text}`, () => page((css, label, act) => {
    const el = [...document.querySelectorAll(css)].find((e) => e.checkVisibility() && !e.disabled && e.textContent.includes(label));
    if (el && act) el[act]();
    return !!el;
  }, selector, text, action));
const see = onElement('');
const click = onElement('click');
const focus = onElement('focus');

async function type(selector, text) {
  await focus(selector);
  await send('Input.insertText', { text });
}

/** Prepara datos por la API con la sesión ya abierta en el navegador. */
const api = (path, body) => page(async (url, payload) => {
  const token = localStorage.getItem('bitacorasoc.token');
  const res = await fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }, body: JSON.stringify(payload) });
  if (!res.ok) throw new Error(`${url}: ${res.status} ${await res.text()}`);
  return (await res.json()).data;
}, path, body);

before(async () => {
  assert.ok(E2E_USER && E2E_PASSWORD, 'Faltan E2E_USER y E2E_PASSWORD');
  profile = mkdtempSync(join(tmpdir(), 'bitacora-e2e-'));
  chrome = spawn(CHROME, ['--headless=new', '--remote-debugging-port=0', `--user-data-dir=${profile}`, '--window-size=1440,1000', '--lang=es-CL', 'about:blank']);
  const browser = await new Promise((resolve, reject) => {
    let log = '';
    chrome.on('error', reject);
    chrome.on('exit', () => reject(new Error(`Chrome se cerró: ${log}`)));
    chrome.stderr.on('data', (chunk) => {
      log += chunk;
      const found = log.match(/ws:\/\/([^/]+)\//);
      if (found) resolve(found[1]);
    });
  });
  const target = await until('la pestaña de Chrome', async () => (await (await fetch(`http://${browser}/json`)).json()).find((t) => t.type === 'page'));
  socket = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => Object.assign(socket, { onopen: resolve, onerror: reject }));
  const pending = new Map();
  let id = 0;
  socket.onmessage = ({ data }) => {
    const message = JSON.parse(data);
    if (message.method === 'Runtime.exceptionThrown') pageErrors.push(message.params.exceptionDetails.exception?.description ?? message.params.exceptionDetails.text);
    if (!message.id) return;
    const { resolve, reject } = pending.get(message.id);
    pending.delete(message.id);
    if (message.error) reject(new Error(message.error.message));
    else resolve(message.result);
  };
  send = (method, params = {}) => new Promise((resolve, reject) => {
    pending.set(++id, { resolve, reject });
    socket.send(JSON.stringify({ id, method, params }));
  });
  await send('Page.enable');
  await send('Runtime.enable');
});

after(async () => {
  socket?.close();
  if (chrome && chrome.exitCode === null) {
    chrome.kill();
    await new Promise((resolve) => chrome.once('exit', resolve));
  }
  if (profile) rmSync(profile, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

test('ingresar', async () => {
  await send('Page.navigate', { url: `${E2E_URL}/entries` });
  await type('input[autocomplete=username]', E2E_USER);
  await type('input[autocomplete=current-password]', E2E_PASSWORD);
  await click('form input[type=checkbox]');
  await click('form button[type=submit]');
  await see('.en__composer');
});

test('crear una entrada', async () => {
  const content = `Entrada de punta a punta ${run}`;
  await type('.en__textarea', content);
  await click('.en__composer button[type=submit]');
  await see('.en-row', content);
  // Sigue ahí tras recargar: quedó en la base, no solo en la pantalla.
  await send('Page.reload');
  await see('.en-row', content);
});

test('cerrar el turno', async () => {
  const template = await api('/api/checklist-templates', {
    name: `Checklist ${run}`, isActive: true, items: [{ key: 'a', title: 'Monitoreo' }, { key: 'b', title: 'Correo' }],
  });
  const shift = await api('/api/work-shifts', {
    name: `Turno ${run}`, startTime: '00:00', endTime: '23:59', checklistTemplateEndId: template.id,
  });
  await send('Page.navigate', { url: `${E2E_URL}/shifts` });
  await click('.shifts__tab', 'Mi turno');
  await focus('.ms-check__controls select');
  await page((id) => {
    const select = document.querySelector('.ms-check__controls select');
    select.value = id;
    select.dispatchEvent(new Event('change'));
  }, shift.id);
  await click('.ms-check__moment button', 'Cierre');
  await see('.ms-item', 'Monitoreo');
  await page(() => document.querySelectorAll('.ms-sema--ok').forEach((button) => button.click()));
  await click('.ms-check__foot button', 'Enviar checklist');
  await see('.ms-check__saved');
  await click('.ms-btn', 'Cerrar turno');
  await type('.sr textarea[name=pending]', `- [ ] Pendiente ${run}`);
  await click('.sr__btn--primary', 'Cerrar turno');
  await see('.ms-report-bar__btn', 'Turno cerrado');
  // El turno que entra ve lo que quedó pendiente.
  await send('Page.reload');
  await click('.shifts__tab', 'Mi turno');
  await see('.ms-relay', `Pendiente ${run}`);
});

test('ninguna pantalla lanzó errores', () => assert.deepEqual(pageErrors, []));
