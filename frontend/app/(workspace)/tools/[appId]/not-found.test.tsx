import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import viMessages from "@/messages/vi.json";

import NotFound from "./not-found";

// Resolves against the real catalog, so a key the page asks for and no locale defines fails here.
vi.mock("next-intl/server", () => ({
  getTranslations: async (namespace: "tools") => (key: string) =>
    (viMessages[namespace] as unknown as Record<string, string>)[key],
}));

describe("App not found", () => {
  it("names the link back to the Tools list", async () => {
    render(await NotFound());
    expect(screen.getByRole("link", { name: "Tất cả Tools" })).toHaveAttribute("href", "/tools");
  });
});
