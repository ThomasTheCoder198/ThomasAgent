import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { PRESETS } from "@/lib/permissions/catalog.gen";
import { normalize } from "@/lib/permissions/set";
import messages from "@/messages/en.json";

import { MemberDialog } from "./MemberDialog";

const inviteMember = vi.fn();
const updateMemberPermissions = vi.fn();
vi.mock("./api", () => ({
  inviteMember: (...a: unknown[]) => inviteMember(...a),
  updateMemberPermissions: (...a: unknown[]) => updateMemberPermissions(...a),
}));
const notify = { success: vi.fn(), error: vi.fn(), problem: vi.fn(), info: vi.fn() };
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));

const onSaved = vi.fn();
const onOpenChange = vi.fn();

const mount = (props: Partial<React.ComponentProps<typeof MemberDialog>> = {}) =>
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <MemberDialog orgId="org1" held={null} onOpenChange={onOpenChange} onSaved={onSaved} {...props} />
    </NextIntlClientProvider>,
  );

const emailField = () => screen.getByRole("textbox", { name: /Email/ });
const send = () => userEvent.click(screen.getByRole("button", { name: messages.members.sendInvite }));

describe("MemberDialog", () => {
  beforeEach(() => vi.clearAllMocks());

  it("validates the form before asking core", async () => {
    mount();
    await send();
    expect(screen.getByText(messages.members.emailProblem.required)).toBeInTheDocument();
    expect(screen.getByText(messages.members.permissionsRequired)).toBeInTheDocument();
    expect(emailField()).toHaveAttribute("aria-invalid", "true");
    await userEvent.type(emailField(), "nope");
    await send();
    expect(screen.getByText(messages.members.emailProblem.invalid)).toBeInTheDocument();
    expect(inviteMember).not.toHaveBeenCalled();
  });

  it("invites with the normalized preset, the lower-cased email and the UI locale", async () => {
    inviteMember.mockResolvedValue({ email: "new@example.test" });
    mount();
    await userEvent.type(emailField(), " New@Example.test ");
    await userEvent.click(screen.getByRole("button", { name: "Content editor" }));
    await send();
    expect(inviteMember).toHaveBeenCalledTimes(1);
    const [orgId, email, permissions, locale] = inviteMember.mock.calls[0] ?? [];
    expect([orgId, email, locale]).toEqual(["org1", "new@example.test", "en"]);
    const preset = PRESETS.find((p) => p.key === "content_editor");
    expect(permissions).toEqual(normalize(preset?.permissions ?? []));
    expect(notify.success).toHaveBeenCalledWith("Invited new@example.test.");
    expect(onSaved).toHaveBeenCalled();
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("turns MEMBER_ALREADY_EXISTS into an error on the email field, not a toast", async () => {
    inviteMember.mockRejectedValue(new ApiError(ErrorCode.MEMBER_ALREADY_EXISTS, "dup", 409));
    mount();
    await userEvent.type(emailField(), "dup@example.test");
    await userEvent.click(screen.getByRole("button", { name: "Chat only" }));
    await send();
    expect(await screen.findByText(messages.members.emailProblem.taken)).toBeInTheDocument();
    expect(emailField()).toHaveAttribute("aria-invalid", "true");
    expect(notify.error).not.toHaveBeenCalled();
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
  });

  it("turns MEMBER_IS_PLATFORM_ADMIN into an email field error too", async () => {
    inviteMember.mockRejectedValue(new ApiError(ErrorCode.MEMBER_IS_PLATFORM_ADMIN, "admin", 409));
    mount();
    await userEvent.type(emailField(), "owner@example.test");
    await userEvent.click(screen.getByRole("button", { name: "Chat only" }));
    await send();
    expect(await screen.findByText(messages.members.emailProblem.admin)).toBeInTheDocument();
  });

  it("toasts FORBIDDEN from core and stays open", async () => {
    const forbidden = new ApiError(ErrorCode.FORBIDDEN, "no", 403);
    inviteMember.mockRejectedValue(forbidden);
    mount();
    await userEvent.type(emailField(), "a@example.test");
    await userEvent.click(screen.getByRole("button", { name: "Chat only" }));
    await send();
    expect(notify.error).toHaveBeenCalledWith(forbidden);
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
  });

  it("edits a member's permissions with no email field", async () => {
    updateMemberPermissions.mockResolvedValue({ email: "a@example.test" });
    const member = {
      id: "m1",
      email: "a@example.test",
      permissions: normalize(["chat.use"]),
    } as React.ComponentProps<typeof MemberDialog>["member"];
    mount({ member });
    expect(screen.queryByRole("textbox", { name: /Email/ })).toBeNull();
    await userEvent.click(screen.getByRole("checkbox", { name: "Widget: Edit" }));
    await userEvent.click(screen.getByRole("button", { name: messages.members.save }));
    expect(updateMemberPermissions).toHaveBeenCalledWith(
      "org1",
      "m1",
      normalize(["chat.use", "widget.update"]),
      "en",
    );
    expect(notify.success).toHaveBeenCalledWith(messages.members.permissionsSaved);
  });
});
