import { vi } from "vitest";

/** jsdom has no IntersectionObserver: tests stub one and fire "the sentinel is in view" by hand. */
type Callback = (entries: { isIntersecting: boolean }[]) => void;

export function stubIntersectionObserver() {
  const callbacks = new Set<Callback>();
  class Stub {
    private readonly callback: Callback;
    constructor(callback: Callback) {
      this.callback = callback;
    }
    observe() {
      callbacks.add(this.callback);
    }
    unobserve() {}
    disconnect() {
      callbacks.delete(this.callback);
    }
  }
  vi.stubGlobal("IntersectionObserver", Stub);
  return {
    /** The sentinel scrolls into view for every live observer. */
    show: () => callbacks.forEach((callback) => callback([{ isIntersecting: true }])),
    count: () => callbacks.size,
  };
}
