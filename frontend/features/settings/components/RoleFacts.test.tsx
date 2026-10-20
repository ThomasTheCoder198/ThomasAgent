import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it } from "vitest";

import enMessages from "@/messages/en.json";
import messages from "@/messages/vi.json";
import { ErrorCode } from "@/lib/errors/codes.gen";

import { RoleFacts, type TestFailure } from "./RoleFacts";

function renderFacts(testFailure: TestFailure | null) {
  render(
    <NextIntlClientProvider locale="vi" messages={messages}>
      <RoleFacts role="chat.default" model={undefined} testedMs={null} testFailure={testFailure} />
    </NextIntlClientProvider>,
  );
}

describe("RoleFacts model Test failure", () => {
  it("says why the Test failed, in the page's language, with the request id", () => {
    renderFacts({ code: ErrorCode.PROVIDER_UNAVAILABLE, requestId: "req_abc" });
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("Test thất bại");
    expect(alert).toHaveTextContent("Dịch vụ bên ngoài đang không khả dụng.");
    expect(alert).toHaveTextContent("req_abc");
  });

  it("shows nothing when the Test did not fail", () => {
    renderFacts(null);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("translates an existing failure when the page language changes", () => {
    const failure = { code: ErrorCode.PROVIDER_UNAVAILABLE, requestId: "req_abc" };
    const { rerender } = render(
      <NextIntlClientProvider locale="en" messages={enMessages}>
        <RoleFacts role="chat.default" model={undefined} testedMs={null} testFailure={failure} />
      </NextIntlClientProvider>,
    );
    expect(screen.getByRole("alert")).toHaveTextContent("An upstream provider is unavailable.");

    rerender(
      <NextIntlClientProvider locale="vi" messages={messages}>
        <RoleFacts role="chat.default" model={undefined} testedMs={null} testFailure={failure} />
      </NextIntlClientProvider>,
    );
    expect(screen.getByRole("alert")).toHaveTextContent("Dịch vụ bên ngoài đang không khả dụng.");
    expect(screen.getByRole("alert")).not.toHaveTextContent("An upstream provider is unavailable.");
  });
});
