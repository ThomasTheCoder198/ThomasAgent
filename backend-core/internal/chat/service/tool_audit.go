package service

import (
	"context"
	"strings"
	"time"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/canonicaljson"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
)

const (
	// auditActionToolCall, auditTargetTool and auditActorAgent shape the audit row of one tool call (R20).
	auditActionToolCall = approvalmodel.AuditActionToolCall
	auditTargetTool     = approvalmodel.AuditTargetTool
	auditActorAgent     = approvalmodel.AuditActorAgentPrefix

	// maxAuditNameRunes bounds the model-chosen tool name that becomes the audit target and a log field: a valid name is
	// at most 64 characters, so anything longer is an unknown name worth recording only in part.
	maxAuditNameRunes = 128

	auditSourceKB  = "kb"
	auditSourceApp = approvalmodel.AuditSourceApp
	auditSourceMCP = approvalmodel.AuditSourceMCP

	auditSourceComposio = approvalmodel.AuditSourceComposio

	auditStatusSuccess   = approvalmodel.AuditStatusSuccess
	auditStatusError     = approvalmodel.AuditStatusError
	auditStatusRejected  = approvalmodel.AuditStatusRejected
	auditStatusCancelled = string(approvalmodel.StatusCancelled)

	// logToolAuditFailed is a warning: a failed audit write never fails the run (R20).
	logToolAuditFailed = "tool audit write failed"
	fieldTool          = "tool"
	fieldServer        = "server"

	metaSource      = approvalmodel.AuditMetaSource
	metaAppID       = approvalmodel.AuditMetaAppID
	metaAppVersion  = approvalmodel.AuditMetaAppVersion
	metaTool        = approvalmodel.AuditMetaTool
	metaInputSHA256 = approvalmodel.AuditMetaInputSHA256
	metaDurationMS  = "durationMs"
	metaStatus      = approvalmodel.AuditMetaStatus
	metaErrorCode   = approvalmodel.AuditMetaErrorCode
	metaApprovalID  = approvalmodel.AuditMetaApprovalID
	metaApproverID  = "approverUserId"
	metaChannel     = approvalmodel.AuditMetaChannel
	metaVisitorHash = approvalmodel.AuditMetaVisitorHash
	metaRunID       = approvalmodel.AuditMetaRunID
	metaToolCallID  = approvalmodel.AuditMetaToolCallID
	metaServerID    = approvalmodel.AuditMetaServerID
	metaServerSlug  = approvalmodel.AuditMetaServerSlug
	metaToolkits    = approvalmodel.AuditMetaToolkits
)

// toolAudit is the metadata of one audited tool call (R20). It never holds the input or the output: only the hash of
// the scrubbed input, so two calls can be told apart without keeping what they carried. Empty fields are left out of
// the stored row.
type toolAudit struct {
	// Source is auditSourceKB or auditSourceApp; empty for a name the toolset never offered.
	Source     string
	ModelName  string
	AppID      string
	AppVersion string
	// ServerID and ServerSlug name the MCP server of an MCP tool (R17).
	ServerID   string
	ServerSlug string
	// Toolkits are the org's enabled Composio toolkits (R17); a Composio call has no server.
	Toolkits []string
	// Tool is the tool's own name: the manifest name for an App, kb_search for the KB.
	Tool       string
	CallID     string
	InputSHA   string
	Duration   time.Duration
	Status     string
	ErrorCode  string
	ApprovalID string
	ApproverID string
}

// setTool fills the fields an offered tool decides.
func (a *toolAudit) setTool(tool OfferedTool) {
	if tool.Kind == ToolKindApp {
		a.Source, a.AppID, a.AppVersion, a.Tool = auditSourceApp, tool.App.AppID.String(), tool.App.AppVersion, tool.App.Tool.Name
		return
	}
	if tool.Kind == ToolKindMCP {
		a.Source, a.ServerID, a.ServerSlug, a.Tool = auditSourceMCP, tool.External.ServerID.String(), tool.External.ServerSlug, tool.External.Name
		return
	}
	if tool.Kind == ToolKindComposio {
		a.Source, a.Tool, a.Toolkits = auditSourceComposio, tool.External.Name, tool.External.Toolkits
		return
	}
	if tool.KB != nil {
		a.Source, a.Tool = auditSourceKB, string(tool.KB.Name)
	}
}

// auditTool writes the call's audit row under the run's tenant, and survives the run's cancellation (a Stop or a
// deadline still leaves the record) within the finish timeout. It is not lease-fenced; a failed write is one warning.
func (r *run) auditTool(a toolAudit) {
	auditor := r.svc.deps.Audit
	if auditor == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.ctx), r.svc.deps.Config.FinishTimeout)
	defer cancel()
	a.ModelName = boundedToolName(a.ModelName)
	event := audit.Event{
		Actor: auditActorAgent + r.agent.ID.String(), Action: auditActionToolCall, TargetType: auditTargetTool, TargetID: a.ModelName,
		Metadata: a.metadata(r),
	}
	if err := auditor.Record(ctx, r.svc.deps.AuditDB, event); err != nil {
		r.svc.deps.Log.WarnContext(ctx, logToolAuditFailed, logging.FieldRunID, r.in.Run.ID, fieldTool, a.ModelName, logging.FieldErrorCode, codeOf(err))
	}
}

// auditCancelledApprovals writes the audit row of every approval the run closed cancelled (a cap, a Stop or an abort
// before it could park): the call never ran, and R20 audits it when its approval closes. It runs after the run's end is
// stored, so a lost lease writes nothing.
func (r *run) auditCancelledApprovals() {
	for _, approval := range r.cancelledApprovals() {
		audited := toolAudit{ModelName: approval.ToolName, CallID: approval.ToolCallID, InputSHA: approval.InputSHA256,
			Status: auditStatusCancelled, ApprovalID: approval.ID}
		if tool, ok := r.toolset.Lookup(approval.ToolName); ok {
			audited.setTool(tool)
		}
		r.auditTool(audited)
	}
}

// boundedToolName makes a model-chosen name safe to store: valid UTF-8, no NUL (Postgres text refuses it), capped.
func boundedToolName(name string) string {
	name = strings.ReplaceAll(strings.ToValidUTF8(name, "_"), "\x00", "_")
	if runes := []rune(name); len(runes) > maxAuditNameRunes {
		return string(runes[:maxAuditNameRunes])
	}
	return name
}

func (a toolAudit) metadata(r *run) map[string]any {
	meta := map[string]any{
		metaStatus: a.Status, metaDurationMS: a.Duration.Milliseconds(), metaChannel: string(r.channel),
		metaRunID: r.in.Run.ID.String(), metaToolCallID: a.CallID,
	}
	if r.visitor != "" {
		meta[metaVisitorHash] = visitorctx.Hash(r.visitor) // R13: never the visitor id
	}
	for key, value := range map[string]string{
		metaSource: a.Source, metaAppID: a.AppID, metaAppVersion: a.AppVersion, metaTool: a.Tool, metaInputSHA256: a.InputSHA,
		metaErrorCode: a.ErrorCode, metaApprovalID: a.ApprovalID, metaApproverID: a.ApproverID,
		metaServerID: a.ServerID, metaServerSlug: a.ServerSlug,
	} {
		if value != "" {
			meta[key] = value
		}
	}
	if len(a.Toolkits) > 0 {
		meta[metaToolkits] = a.Toolkits
	}
	return meta
}

// InputSHA256 is the hex sha256 of the canonical JSON of a tool input: object keys sorted, no insignificant space,
// numbers kept exactly as sent. It is the only hash of a tool input in core: the audit row records it here, and a run
// that parks on an approval stores the same value and checks it again on resume (R3), so a changed input never passes
// for the one the owner approved.
func InputSHA256(input any) (string, error) {
	return canonicaljson.SHA256(input)
}
