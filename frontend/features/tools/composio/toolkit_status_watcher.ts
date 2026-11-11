import { getToolkitStatus } from "./api";
import { COMPOSIO_CONNECTED_MESSAGE, COMPOSIO_CONNECT_WINDOW_MS, COMPOSIO_STATE_POLL_MS } from "./constants";
import type { ComposioToolkitStatus } from "./types";

type Options = {
  orgId: string;
  locale: "en" | "vi";
  slug: string;
  popup: Window | null;
  initial: ComposioToolkitStatus;
  onChanged: (slug: string, status: ComposioToolkitStatus) => void;
  onConnected: () => void;
  onFinished: () => void;
};

const isDone = (status: ComposioToolkitStatus) => status.state === "connected" || status.state === "enabled";

class ToolkitStatusWatcher {
  private readonly controller = new AbortController();
  private readonly started = Date.now();
  private timer: ReturnType<typeof setInterval> | undefined;
  private finished = false;
  private inFlight = false;

  constructor(private readonly options: Options) {}

  start() {
    this.timer = setInterval(this.tick, COMPOSIO_STATE_POLL_MS);
    window.addEventListener("focus", this.onFocus);
    window.addEventListener("message", this.onMessage);
    return () => this.finish();
  }

  private readonly tick = () => {
    if (Date.now() - this.started > COMPOSIO_CONNECT_WINDOW_MS) return void this.check(true);
    if (this.options.popup?.closed) return void this.check(true);
    void this.check();
  };

  private readonly onFocus = () => void this.check();

  private readonly onMessage = (event: MessageEvent) => {
    if (
      event.origin === window.location.origin &&
      event.source === this.options.popup &&
      event.data?.type === COMPOSIO_CONNECTED_MESSAGE
    ) {
      void this.check();
    }
  };

  private async check(final = false) {
    if (this.finished || this.inFlight) return;
    this.inFlight = true;
    try {
      const status = await getToolkitStatus(
        this.options.orgId,
        this.options.slug,
        this.options.locale,
        this.controller.signal,
      );
      if (this.finished) return;
      this.applyStatus(status, final);
    } catch {
      if (final && !this.finished) {
        this.finish();
        this.options.onChanged(this.options.slug, this.options.initial);
      }
    } finally {
      this.inFlight = false;
    }
  }

  private applyStatus(status: ComposioToolkitStatus, final: boolean) {
    if (isDone(status)) {
      this.finish();
      this.options.onChanged(this.options.slug, status);
      this.options.onConnected();
    } else if (this.changed(status) || final) {
      this.finish();
      this.options.onChanged(this.options.slug, status);
    }
  }

  private changed(status: ComposioToolkitStatus) {
    return (
      status.state !== this.options.initial.state || status.accountLabel !== this.options.initial.accountLabel
    );
  }

  private finish() {
    if (this.finished) return;
    this.finished = true;
    this.controller.abort();
    clearInterval(this.timer);
    window.removeEventListener("focus", this.onFocus);
    window.removeEventListener("message", this.onMessage);
    this.options.onFinished();
  }
}

export function watchToolkitStatus(options: Options) {
  return new ToolkitStatusWatcher(options).start();
}
