import { Injectable, inject } from '@angular/core';
import { AuthService } from '../auth/auth.service';

export type SseEventCallback = (eventType: string, data: unknown, id?: string) => void;

/**
 * Consumo de `GET /api/stream/events` (hub SSE genérico de la Fase 2,
 * primer consumidor real en el frontend, Fase 9 HU-7d). El `EventSource`
 * nativo del navegador no sirve acá: no soporta headers custom, y la ruta
 * exige `Authorization: Bearer` (`internal/middleware/auth.go`, sin
 * *fallback* por query param — no se toca esa superficie de seguridad). Se
 * usa `fetch()` (sí soporta headers) leyendo el body como stream y
 * parseando a mano el formato `id:`/`event:`/`data:\n\n` que ya emite
 * `writeEvent` en `sse_handler.go`, con reconexión automática pasando
 * `Last-Event-ID` tras un corte — mismo contrato de resiliencia que el
 * backend ya prueba (spec/09-alta-disponibilidad-2-nodos.md sección 3.2).
 *
 * Genérico a propósito (no acoplado a `deployment_ready`): cualquier
 * feature futura que necesite eventos en vivo reusa `connect()`.
 */
@Injectable({ providedIn: 'root' })
export class SseService {
  private readonly auth = inject(AuthService);

  private readonly listeners = new Set<SseEventCallback>();
  private controller: AbortController | null = null;
  private runs = 0;

  constructor() {
    // El navegador puede guardar la página al salir (botón Atrás) con la
    // conexión abierta: se suelta, y si se vuelve, el bucle reconecta.
    addEventListener('pagehide', () => this.controller?.abort());
  }

  /**
   * Suscribe a los eventos en vivo; devuelve la función para soltarse
   * (llamarla en ngOnDestroy). Toda la pestaña comparte una sola conexión:
   * sin HTTPS el navegador abre 6 por sitio como máximo, y una por pantalla
   * dejaba sin ninguna a las demás solicitudes.
   */
  connect(onEvent: SseEventCallback): () => void {
    const listener: SseEventCallback = (...event) => onEvent(...event);
    this.listeners.add(listener);
    if (this.listeners.size === 1) void this.run();
    return () => {
      this.listeners.delete(listener);
      if (!this.listeners.size) this.controller?.abort();
    };
  }

  private async run(): Promise<void> {
    let lastEventId: string | undefined;
    // Si todos se sueltan y alguien vuelve a conectarse, esa es otra corrida.
    const run = ++this.runs;
    const active = (): boolean => run === this.runs && this.listeners.size > 0;
    while (active()) {
      const controller = (this.controller = new AbortController());
      try {
        const headers: Record<string, string> = {};
        const token = this.auth.token();
        if (token) headers['Authorization'] = `Bearer ${token}`;
        if (lastEventId) headers['Last-Event-ID'] = lastEventId;

        const response = await fetch('/api/stream/events', { headers, signal: controller.signal });
        if (!response.ok || !response.body) {
          throw new Error(`stream respondió ${response.status}`);
        }
        await readEventStream(response.body, ({ eventType, id, data }) => {
          lastEventId = id ?? lastEventId;
          // Bloque con solo `id:`: el servidor avisa desde dónde reponer.
          if (data !== undefined && active()) this.emit(eventType, data, id);
        });
      } catch {
        // Corte de red o del servidor: se reintenta abajo.
      }
      if (!active()) return;
      // Reconexión con backoff simple — el servidor repone lo perdido vía Last-Event-ID.
      await new Promise((resolve) => setTimeout(resolve, 3000));
    }
  }

  private emit(eventType: string, data: unknown, id?: string): void {
    for (const listener of [...this.listeners]) {
      try {
        listener(eventType, data, id);
      } catch (error) {
        console.error(error); // una pantalla con error no deja sin avisos a las demás
      }
    }
  }
}

/** Lee el stream por bloques `\n\n`, parsea id:/event:/data: y entrega cada uno. */
async function readEventStream(
  body: ReadableStream<Uint8Array>,
  onBlock: (block: EventBlock) => void,
): Promise<void> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';

  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });

    let boundary = buffer.indexOf('\n\n');
    while (boundary !== -1) {
      const block = buffer.slice(0, boundary);
      buffer = buffer.slice(boundary + 2);
      onBlock(parseEventBlock(block));
      boundary = buffer.indexOf('\n\n');
    }
  }
}

interface EventBlock {
  eventType: string;
  id?: string;
  /** undefined: bloque sin `data:` (latido o solo el id). */
  data: unknown;
}

function parseEventBlock(block: string): EventBlock {
  let eventType = 'message';
  let id: string | undefined;
  let rawData = '';
  for (const line of block.split('\n')) {
    if (line.startsWith('id:')) id = line.slice(3).trim();
    else if (line.startsWith('event:')) eventType = line.slice(6).trim();
    else if (line.startsWith('data:')) rawData += line.slice(5).trim();
  }
  if (!rawData) return { eventType, id, data: undefined };
  let data: unknown = rawData;
  try {
    data = JSON.parse(rawData);
  } catch {
    // payload no-JSON: se entrega tal cual
  }
  return { eventType, id, data };
}
