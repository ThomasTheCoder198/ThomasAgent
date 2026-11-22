import { render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { PwaProvider } from "./PwaProvider";

const original = Object.getOwnPropertyDescriptor(navigator, "serviceWorker");

afterEach(() => {
  if (original) Object.defineProperty(navigator, "serviceWorker", original);
  else delete (navigator as { serviceWorker?: unknown }).serviceWorker;
});

describe("PwaProvider outside a production build", () => {
  it("removes a worker a production build left on this origin, so next dev never runs on its caches", async () => {
    const unregister = vi.fn().mockResolvedValue(true);
    Object.defineProperty(navigator, "serviceWorker", {
      configurable: true,
      value: { getRegistrations: vi.fn().mockResolvedValue([{ unregister }, { unregister }]) },
    });
    render(
      <PwaProvider>
        <p>app</p>
      </PwaProvider>,
    );
    expect(screen.getByText("app")).toBeInTheDocument();
    await waitFor(() => expect(unregister).toHaveBeenCalledTimes(2));
  });

  it("renders the app where service workers do not exist", () => {
    render(
      <PwaProvider>
        <p>app</p>
      </PwaProvider>,
    );
    expect(screen.getByText("app")).toBeInTheDocument();
  });
});
