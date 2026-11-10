import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";
import messages from "@/messages/en.json";
import { ApiError } from "@/lib/api/client";
import { MANIFEST_MAX_BYTES } from "../contract";
import { UploadAppDialog } from "./UploadAppDialog";
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: vi.fn(), error: vi.fn() }) }));
const show = (upload = vi.fn()) =>
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <UploadAppDialog orgId="o1" upload={upload} onOpenChange={vi.fn()} />
    </NextIntlClientProvider>,
  );
describe("UploadAppDialog", () => {
  it("marks the manifest required and shows the legend", () => {
    show();
    expect(screen.getByLabelText("Manifest (YAML)")).toBeRequired();
    expect(screen.getByText(messages.common.requiredLegend)).toBeInTheDocument();
  });
  it("refuses empty and oversized UTF-8 manifests before calling core", async () => {
    const upload = vi.fn();
    show(upload);
    await userEvent.click(screen.getByRole("button", { name: "Upload" }));
    expect(screen.getByText("Paste or choose a manifest.")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Manifest (YAML)"), {
      target: { value: "é".repeat(MANIFEST_MAX_BYTES / 2 + 1) },
    });
    await userEvent.click(screen.getByRole("button", { name: "Upload" }));
    expect(screen.getByText("The manifest is larger than 256 KB.")).toBeInTheDocument();
    expect(upload).not.toHaveBeenCalled();
  });
  it("shows every core field error and retains text", async () => {
    show(
      vi.fn().mockRejectedValue(
        new ApiError(
          "VALIDATION_FAILED",
          "Invalid",
          400,
          {
            fields: [
              { field: "tools/0/timeoutMs", code: "INVALID" },
              { field: "tools/0/inputSchema", code: "NOT_CLOSED" },
            ],
          },
          "req_12345678",
        ),
      ),
    );
    await userEvent.type(screen.getByLabelText("Manifest (YAML)"), "schemaVersion: 1");
    await userEvent.click(screen.getByRole("button", { name: "Upload" }));
    expect(await screen.findByText("tools/0/timeoutMs")).toBeInTheDocument();
    expect(screen.getByText("Value is not allowed here.")).toBeInTheDocument();
    expect(
      screen.getByText("Every object in the schema must set additionalProperties: false."),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Manifest (YAML)")).toHaveValue("schemaVersion: 1");
  });
  it("explains a version conflict", async () => {
    show(vi.fn().mockRejectedValue(new ApiError("APP_VERSION_EXISTS", "x", 409)));
    await userEvent.type(screen.getByLabelText("Manifest (YAML)"), "x");
    await userEvent.click(screen.getByRole("button", { name: "Upload" }));
    expect(
      await screen.findByText("This version already exists with different content. Bump the version."),
    ).toBeInTheDocument();
  });
  it("reads YAML files and rejects other extensions", async () => {
    show();
    const user = userEvent.setup({ applyAccept: false });
    await user.upload(
      screen.getByLabelText("Choose file"),
      new File(["id: sample"], "manifest.yaml", { type: "application/yaml" }),
    );
    expect(await screen.findByDisplayValue("id: sample")).toBeInTheDocument();
    await user.upload(screen.getByLabelText("Choose file"), new File(["x"], "a.exe"));
    expect(screen.getByText("Choose a .yaml or .yml file.")).toBeInTheDocument();
  });
});
