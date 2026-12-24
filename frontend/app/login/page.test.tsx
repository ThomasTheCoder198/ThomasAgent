import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { HOME_ROUTE } from "@/features/auth/paths";

import LoginPage from "./page";

vi.mock("next-intl/server", () => ({ getTranslations: async () => (key: string) => key }));
vi.mock("@/features/auth/providers", () => ({ getAuthProviders: async () => ({ google: false }) }));
vi.mock("@/features/auth/LoginForm", () => ({
  LoginForm: ({ next }: { next: string }) => <p data-testid="next">{next}</p>,
}));
vi.mock("@/features/auth/LoginOptions", () => ({
  LoginOptions: ({ children }: { children: React.ReactNode }) => children,
}));
vi.mock("@/features/preferences/PreferencesMenu", () => ({ PreferencesMenu: () => null }));

async function renderPage(query: { next?: string | string[] }) {
  render(await LoginPage({ searchParams: Promise.resolve(query) }));
  return screen.getByTestId("next").textContent;
}

describe("LoginPage", () => {
  it("passes a same-origin next to the form", async () => {
    expect(await renderPage({ next: "/agents" })).toBe("/agents");
  });

  it("goes home when next is repeated instead of crashing", async () => {
    expect(await renderPage({ next: ["/agents", "/usage"] })).toBe(HOME_ROUTE);
  });
});
