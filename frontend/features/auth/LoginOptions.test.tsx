import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { errorDefinitions } from "@/lib/errors/codes.gen";
import en from "@/messages/en.json";
import vi_ from "@/messages/vi.json";

import { LoginForm } from "./LoginForm";
import { LoginOptions } from "./LoginOptions";

vi.mock("next/navigation", () => ({ useRouter: () => ({ replace: vi.fn() }) }));

function renderOptions(props: { google: boolean; error?: string }, locale: "vi" | "en" = "vi") {
  render(
    <NextIntlClientProvider locale={locale} messages={locale === "vi" ? vi_ : en}>
      <LoginOptions {...props}>
        <LoginForm next="/chat" />
      </LoginOptions>
    </NextIntlClientProvider>,
  );
}

describe("LoginOptions", () => {
  it("offers Google as a plain link to the start route above the password form", () => {
    renderOptions({ google: true });
    const link = screen.getByRole("link", { name: "Tiếp tục với Google" });
    expect(link).toHaveAttribute("href", "/api/v1/auth/google/start");
    expect(screen.getByRole("separator")).toHaveTextContent("hoặc");
    expect(
      link.compareDocumentPosition(screen.getByLabelText("Email")) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("hides the Google button and divider when core has no Google", () => {
    renderOptions({ google: false });
    expect(screen.queryByRole("link", { name: /Google/ })).toBeNull();
    expect(screen.queryByRole("separator")).toBeNull();
    expect(screen.getByRole("button", { name: "Đăng nhập" })).toBeInTheDocument();
  });

  it("explains AUTH_NOT_INVITED with the catalog message in both languages", () => {
    renderOptions({ google: true, error: "AUTH_NOT_INVITED" });
    expect(screen.getByRole("alert")).toHaveTextContent("Email này chưa được mời vào tổ chức nào.");
  });

  it("shows the English message", () => {
    renderOptions({ google: true, error: "AUTH_NOT_INVITED" }, "en");
    expect(screen.getByRole("alert")).toHaveTextContent(
      "This email has not been invited to any organization.",
    );
  });

  it("shows the generic message for an unknown code and never echoes it", () => {
    renderOptions({ google: true, error: "<b>pwned</b>" }, "en");
    expect(screen.getByRole("alert")).toHaveTextContent(errorDefinitions.INTERNAL_ERROR.message.en);
    expect(screen.getByRole("alert")).not.toHaveTextContent("pwned");
  });

  it("shows no alert without an error", () => {
    renderOptions({ google: true });
    expect(screen.queryByRole("alert")).toBeNull();
  });
});
