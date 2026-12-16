import '@testing-library/jest-dom/vitest';

class MockEventSource {
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  addEventListener() {}
  removeEventListener() {}
  close() {}
}

if (typeof globalThis.EventSource === 'undefined') {
  // @ts-expect-error jsdom does not ship EventSource
  globalThis.EventSource = MockEventSource;
}
