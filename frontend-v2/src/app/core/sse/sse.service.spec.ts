import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { provideHttpClientTesting } from '@angular/common/http/testing';
import { provideRouter } from '@angular/router';
import { SseService } from './sse.service';

function streamFrom(chunks: string[]): ReadableStream<Uint8Array> {
  const encoder = new TextEncoder();
  let i = 0;
  return new ReadableStream({
    pull(controller) {
      if (i < chunks.length) {
        controller.enqueue(encoder.encode(chunks[i++]));
      } else {
        controller.close();
      }
    },
  });
}

describe('SseService', () => {
  const tick = () => new Promise((resolve) => setTimeout(resolve));
  let originalFetch: typeof fetch;

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])] });
    originalFetch = globalThis.fetch;
  });

  afterEach(() => {
    globalThis.fetch = originalFetch;
  });

  it('parsea id/event/data del formato SSE real (id:\\nevent:\\ndata:\\n\\n)', async () => {
    const events: { type: string; data: unknown; id?: string }[] = [];
    globalThis.fetch = (async () =>
      new Response(streamFrom(['id: 7\nevent: deployment_ready\ndata: {"version":"1.0","message":"hola"}\n\n']), {
        status: 200,
      })) as typeof fetch;

    const service = TestBed.inject(SseService);
    const stop = service.connect((eventType, data, id) => events.push({ type: eventType, data, id }));
    await tick();
    await tick();
    stop();

    expect(events.length).toBeGreaterThanOrEqual(1);
    expect(events[0]).toEqual({ type: 'deployment_ready', data: { version: '1.0', message: 'hola' }, id: '7' });
  });

  it('un bloque con solo id no es un evento, pero sirve para reponer al reconectar', async () => {
    const seen: (string | undefined)[] = [];
    const events: string[] = [];
    globalThis.fetch = (async (_url: string, init?: RequestInit) => {
      seen.push((init?.headers as Record<string, string>)['Last-Event-ID']);
      return new Response(streamFrom(seen.length === 1 ? ['id: 41\n\n', ': ping\n\n'] : []), { status: 200 });
    }) as typeof fetch;
    const stop = TestBed.inject(SseService).connect((type) => events.push(type));
    await new Promise((resolve) => setTimeout(resolve, 3100));
    stop();
    expect(events).toEqual([]);
    expect(seen[1]).toBe('41');
  }, 8000);

  it('reconecta pasando Last-Event-ID tras un corte', async () => {
    const seenHeaders: (string | undefined)[] = [];
    let call = 0;
    globalThis.fetch = (async (_url: string, init?: RequestInit) => {
      const headers = init?.headers as Record<string, string> | undefined;
      seenHeaders.push(headers?.['Last-Event-ID']);
      call++;
      if (call === 1) {
        return new Response(streamFrom(['id: 3\nevent: message\ndata: "primero"\n\n']), { status: 200 });
      }
      return new Response(streamFrom([]), { status: 200 });
    }) as typeof fetch;

    const service = TestBed.inject(SseService);
    const stop = service.connect(() => {});
    await tick();
    await tick();
    await new Promise((resolve) => setTimeout(resolve, 3100)); // pasa el backoff de reconexión
    stop();

    expect(seenHeaders[0]).toBeUndefined();
    expect(seenHeaders[1]).toBe('3');
  }, 8000);

  it('todas las pantallas comparten una conexión, que se corta con la última', async () => {
    const signals: AbortSignal[] = [];
    let push!: (text: string) => void;
    globalThis.fetch = (async (_url: string, init?: RequestInit) => {
      signals.push(init!.signal!);
      return new Response(new ReadableStream<Uint8Array>({ start: (c) => (push = (t) => c.enqueue(new TextEncoder().encode(t))) }), { status: 200 });
    }) as typeof fetch;
    const service = TestBed.inject(SseService);
    const a: string[] = [];
    const b: string[] = [];
    const stopA = service.connect((type) => a.push(type));
    const stopB = service.connect((type) => b.push(type));
    await tick();
    push('id: 1\nevent: x\ndata: 1\n\n');
    await tick();
    stopA();
    push('id: 2\nevent: y\ndata: 1\n\n');
    await tick();
    expect([a, b]).toEqual([['x'], ['x', 'y']]);
    expect(signals.length).toBe(1);
    expect(signals[0].aborted).toBe(false);
    stopB();
    expect(signals[0].aborted).toBe(true);
  });
});
