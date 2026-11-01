import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { expect, it, vi } from "vitest";
import messages from "@/messages/en.json";
import { ConnectionFacts } from "./ConnectionFacts";
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: vi.fn(), problem: vi.fn() }) }));
it("shows audience, JWKS and current key with exactly three copy buttons", () => {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ConnectionFacts
        audience="app-uuid"
        jwksUrl="/.well-known/jwks.json"
        keys={[
          { kid: "dev-2", publicKey: "AAAA", current: true },
          { kid: "old-1", publicKey: "BBBB", current: false },
        ]}
      />
    </NextIntlClientProvider>,
  );
  expect(screen.getByText("app-uuid")).toBeInTheDocument();
  expect(screen.getAllByRole("button", { name: /Copy/ })).toHaveLength(3);
  expect(screen.getByText("old-1")).toBeInTheDocument();
});
