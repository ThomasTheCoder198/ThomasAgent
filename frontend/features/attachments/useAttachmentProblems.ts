"use client";

import { useLocale, useTranslations } from "next-intl";
import { createElement } from "react";

import { formatBytes } from "@/lib/format";
import { useNotify } from "@/lib/useNotify";

import { typesList } from "./components/AttachmentChip";
import {
  ATTACHMENT_MAX_FILE_BYTES,
  ATTACHMENT_MAX_PER_CONVERSATION,
  ATTACHMENT_MAX_PER_MESSAGE,
  type AttachmentProblem,
} from "./upload-rules";

/** One toast per refused batch: "{k} files were not attached", one line per reason. */
export function useAttachmentProblems() {
  const t = useTranslations("attachments.problems");
  const locale = useLocale();
  const notify = useNotify();
  return (problems: readonly AttachmentProblem[], refused: number) => {
    const lines = problems.map((problem) => {
      switch (problem.reason) {
        case "type":
          return t("type", { name: problem.name, types: typesList() });
        case "size":
          return t("size", { name: problem.name, size: formatBytes(ATTACHMENT_MAX_FILE_BYTES, locale) });
        case "empty":
          return t("empty", { name: problem.name });
        case "perMessage":
          return t("perMessage", { max: ATTACHMENT_MAX_PER_MESSAGE });
        case "perConversation":
          return t("perConversation", { max: ATTACHMENT_MAX_PER_CONVERSATION });
      }
    });
    const detail = createElement(
      "span",
      { className: "flex flex-col" },
      ...lines.map((line, index) => createElement("span", { key: index }, line)),
    );
    notify.problem(t("title", { count: refused }), detail);
  };
}
