/** Core's M2 API types, generated from contracts/openapi/core.v1.yaml by `task gen` (rule 3: never hand-written). */
import type { components } from "./api.gen";

type Schemas = components["schemas"];

export type AppSummary = Schemas["AppSummary"];
export type AppDetailMetadata = Schemas["AppDetail"];
/** Existing detail-screen view, assembled from the metadata and paged generated collection types. */
export type AppDetail = AppDetailMetadata & { tools: Schemas["Tool"][]; versions: Schemas["AppVersion"][] };
export type AppVersion = Schemas["AppVersion"];
export type AppTool = Schemas["Tool"];
export type UpdateToolRequest = Schemas["UpdateToolRequest"];
export type SigningKeys = Schemas["SigningKeys"];
export type ToolCall = Schemas["ToolCall"];
export type AgentToolSources = Schemas["AgentToolSources"];
export type UploadAppRequest = Schemas["UploadAppRequest"];

export type UserKind = Schemas["UserKind"];
export type Membership = Schemas["Membership"];
export type Member = Schemas["Member"];
export type MemberInvite = Schemas["MemberInvite"];
export type MemberPermissionsUpdate = Schemas["MemberPermissionsUpdate"];
export type MemberResend = Schemas["MemberResend"];

export type Agent = Schemas["Agent"];
export type AgentCreate = Schemas["AgentCreate"];
export type AgentPatch = Schemas["AgentPatch"];
export type ConversationSummary = Schemas["ConversationSummary"];
export type ConversationDetail = Schemas["ConversationDetail"];
export type RunSummary = Schemas["RunSummary"];
export type ChatScope = Schemas["ChatScope"];
export type OrgModelRole = Schemas["OrgModelRole"];
export type ModelTestResult = Schemas["ModelTestResult"];

export type ChatRequest = Schemas["ChatRequest"];
export type SteerRequest = Schemas["SteerRequest"];
export type SteerAccepted = Schemas["SteerAccepted"];
export type RunStopAccepted = Schemas["RunStopAccepted"];
export type RunUsage = Schemas["RunUsage"];
export type CitationLocator = Schemas["CitationLocator"];
export type CitationRegenerated = Schemas["CitationRegenerated"];

export type BudgetStatus = Schemas["BudgetStatus"];
export type BudgetLimits = Schemas["BudgetLimits"];
export type BudgetRaise = Schemas["BudgetRaise"];
export type OrgBudgetStatus = Schemas["OrgBudgetStatus"];
export type OrgBudgetLimits = Schemas["OrgBudgetLimits"];
export type UsageTotals = Schemas["UsageSummary"];
export type UsageSummary = UsageTotals & {
  byDay: Schemas["UsageDay"][];
  byModel: Schemas["UsageModel"][];
  byRole: Schemas["UsageRole"][];
  toolErrorRate: Schemas["UsageTool"][];
};

export type RunInspection = Schemas["RunInspection"];
export type InspectedRun = Schemas["InspectedRun"];
export type InspectedStep = Schemas["InspectedStep"];
export type AddEvalCandidateRequest = Schemas["AddEvalCandidateRequest"];
export type EvalCandidate = Schemas["EvalCandidate"];

export type DeadLetter = Schemas["DeadLetter"];
export type DeadLetterSource = Schemas["DeadLetterSource"];
export type DeadLetterSourceList = Schemas["DeadLetterSourceList"];
export type DeadLetterReplay = Schemas["DeadLetterReplay"];
export type DeadLetterReplayed = Schemas["DeadLetterReplayed"];
export type IngestSummary = Schemas["IngestSummary"];

export type Widget = Schemas["Widget"];
export type WidgetInput = Schemas["WidgetInput"];
export type WidgetVisitor = Schemas["WidgetVisitor"];
export type WidgetConversation = Schemas["WidgetConversation"];

export type ChatAttachment = Schemas["ChatAttachment"];
export type ChatAttachmentUpload = Schemas["ChatAttachmentUpload"];
export type ChatAttachmentInput = Schemas["ChatAttachmentInput"];
export type SavedToKb = Schemas["SavedToKb"];

export type GoogleConnection = Schemas["GoogleConnection"];
export type GoogleAuthStart = Schemas["GoogleAuthStart"];
export type GooglePickerConfig = Schemas["GooglePickerConfig"];
export type KbSource = Schemas["KbSource"];
export type KbSourceInput = Schemas["KbSourceInput"];

export type McpKey = Schemas["McpKey"];
export type McpKeyInput = Schemas["McpKeyInput"];
export type McpKeyPatch = Schemas["McpKeyPatch"];
export type McpKeyCreated = Schemas["McpKeyCreated"];
export type McpKeyList = Schemas["McpKeyList"];
