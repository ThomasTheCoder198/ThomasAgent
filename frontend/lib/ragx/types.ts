/** Ragx's API types, generated from contracts/openapi/ragx.v1.yaml by `task gen` (rule 3: never hand-written). */
import type { components } from "./api.gen";

type Schemas = components["schemas"];

export type KnowledgeBase = Schemas["KnowledgeBase"];
// The generator makes defaulted fields required; callers may omit the server's false default.
export type KnowledgeBaseWrite = Omit<Schemas["KnowledgeBaseWrite"], "describeImages"> &
  Partial<Pick<Schemas["KnowledgeBaseWrite"], "describeImages">>;
export type KnowledgeBaseRename = Schemas["KnowledgeBaseRename"];
export type KbFile = Schemas["KbFile"];
export type FileStatus = KbFile["status"];
export type UploadRequest = Schemas["UploadRequest"];
export type UploadTicket = Schemas["UploadTicket"];
export type DownloadUrl = Schemas["DownloadUrl"];
export type FilePage = Schemas["PageMeta"]["page"];
export type FilePreview = Schemas["FilePreview"];
export type PreviewBlock = Schemas["PreviewBlock"];
export type Locator = Schemas["Locator"];
export type SearchResult = Schemas["SearchResult"];
export type KbSearchInput = Schemas["KbSearchInput"];
export type KbSearchOutput = Schemas["KbSearchOutput"];
export type KbReadSectionInput = Schemas["KbReadSectionInput"];
export type KbReadSectionOutput = Schemas["KbReadSectionOutput"];
export type KbOutlineInput = Schemas["KbOutlineInput"];
export type KbOutlineOutput = Schemas["KbOutlineOutput"];
export type KbDocument = Schemas["KbDocument"];
