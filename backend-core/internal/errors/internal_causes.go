package errors

import stderrors "errors"

// These causes are internal control and storage failures. Public boundaries normalize them to catalog errors.
var (
	// ErrInviteEmailPayloadInvalid is a members.invite-email entry without a readable member id; it is never retried.
	ErrInviteEmailPayloadInvalid = stderrors.New("invite email job: payload has no valid member id")
	// ErrInviteChangedDuringSignIn is a core bug: an invitation was read as pending, then changed before sign-in activated it.
	ErrInviteChangedDuringSignIn = stderrors.New("sign-in: an invitation changed while the member was signing in")
	// ErrMailRejected is an SMTP 4xx reply; the job treats it as final (the plan makes 4xx non-retryable).
	ErrMailRejected = stderrors.New("smtp: the server refused the message")
	// ErrMailServerFailed is an SMTP 5xx reply; the job retries it.
	ErrMailServerFailed = stderrors.New("smtp: the server answered with an error")
	// ErrMailTLSRequired means the server offers no STARTTLS and its host is not a dev plaintext host: nothing is sent.
	ErrMailTLSRequired = stderrors.New("smtp: STARTTLS is required but the server does not offer it")
	// ErrMailMessageInvalid is a core bug: an address or subject carried a line break or the sender is missing.
	ErrMailMessageInvalid = stderrors.New("smtp: message has an invalid header value")
	// ErrMailProviderUnknown means CORE_MAIL_PROVIDER names a provider that is not registered.
	ErrMailProviderUnknown   = stderrors.New("mail: unknown CORE_MAIL_PROVIDER")
	ErrVaultInvalidMasterKey = stderrors.New("vault: master key must be base64 of exactly 32 bytes")
	ErrVaultDecrypt          = stderrors.New("vault: cannot decrypt secret")
	ErrVaultSecretNotFound   = stderrors.New("vault: secret not found")
	ErrMissingTenant         = stderrors.New("trusted tenant context is missing")
	ErrEventStreamClosed     = stderrors.New("event stream closed")
	ErrEventPayloadMultiLine = stderrors.New("event payload must be a single line")
	ErrEventHeartbeatInvalid = stderrors.New("event stream heartbeat must be positive")
	ErrEventWriteTimeout     = stderrors.New("event stream write timeout must be positive")
	ErrTrailingJSON          = stderrors.New("unexpected data after JSON value")
	ErrAppSigningKeyMissing  = stderrors.New("app signing key: set CORE_APP_SIGNING_KEY or CORE_APP_SIGNING_KEY_FILE")
	ErrAppSigningKeyInvalid  = stderrors.New("app signing key: expected one PKCS#8 PEM Ed25519 private key")
	// ErrAppPreviousPublicKeysInvalid is a startup misconfiguration of CORE_APP_PREVIOUS_PUBLIC_KEYS; its wrapped message names the entry, never a key.
	ErrAppPreviousPublicKeysInvalid = stderrors.New("CORE_APP_PREVIOUS_PUBLIC_KEYS: expected kid=base64 entries separated by commas, each a 32-byte Ed25519 public key")
	ErrAppTokenClaimsInvalid        = stderrors.New("app token: an org (not the platform), a scope and a valid request id are required")
	// ErrAppCallInvalid is a core bug in the caller of AppClient: nothing was sent.
	ErrAppCallInvalid       = stderrors.New("app call: a valid request id and Idempotency-Key, and an org equal to the context tenant, are required")
	ErrRagxResponseTooLarge = stderrors.New("ragx response exceeds CORE_RAGX_MAX_RESPONSE_BYTES")
	// ErrToolWithoutKB is a core bug (A2-7): the tool caller was given no KB, so there is nothing to sign into the token.
	ErrToolWithoutKB      = stderrors.New("ragx tool call without a knowledge base")
	ErrToolInputNotObject = stderrors.New("tool input is not a JSON object")
	// ErrToolWithoutConversation is a core bug: attachment_search was asked for without the run's conversation, so there is nothing to sign into cv.
	ErrToolWithoutConversation  = stderrors.New("attachment search without a conversation")
	ErrRagxResponseNoData       = stderrors.New("ragx tool response has no data member")
	ErrHealthcheckTargetInvalid = stderrors.New("healthcheck target must be api or worker")
	ErrPeriodicJobInvalid       = stderrors.New("periodic job needs a name, a run function, and a positive interval and timeout")
	// ErrRunParked is the loop's signal that the run waits for the owner's approval of an `ask` tool (3a.3-3); it is
	// never an outcome of its own.
	ErrRunParked               = stderrors.New("run parked awaiting tool approval")
	ErrRunLeaseLost            = stderrors.New("run lease lost: the token no longer holds a live lease on a running run")
	ErrRunLeaseHeld            = stderrors.New("run lease is still held; retry settlement after it expires")
	ErrRunEventUnknown         = stderrors.New("run stream event has an unknown type")
	ErrRunEventInvalid         = stderrors.New("run stream entry has no readable event")
	ErrRunStreamBlockInvalid   = stderrors.New("run stream block window must be positive")
	ErrRunControlInvalid       = stderrors.New("run control subscription failed")
	ErrRunExecutorMissing      = stderrors.New("chat run worker has no executor")
	ErrRunExecutorPanic        = stderrors.New("chat run executor panicked")
	ErrRunExecutorNoTerminal   = stderrors.New("chat run executor returned no terminal event")
	ErrConsumerGroupMissing    = stderrors.New("redis consumer group does not exist on the stream")
	ErrWidgetRequestIncomplete = stderrors.New("widget chat request without widget, agent or visitor")
	ErrMCPRequestIncomplete    = stderrors.New("mcp chat request without key or agent")
	ErrAttachmentGateMismatch  = stderrors.New("attachment gate returned a different number of files than the message names")
	ErrChatRunJobInvalid       = stderrors.New("chat run job payload is not a run id and a user id")
	ErrUIStreamUnknownToolCall = stderrors.New("ui stream: tool result for a call that has no input event")
	ErrUIStreamUnknownEvent    = stderrors.New("ui stream: unknown chat event type")
	ErrRunStopped              = stderrors.New("run stopped by the user")
	ErrToolRunsInCore          = stderrors.New("chat tools run in core's loop; Genkit only returns the requests")
	ErrToolSchemaMissing       = stderrors.New("ragx spec has no schema for a chat tool")
	ErrToolNameDuplicate       = stderrors.New("two tools of one chat run share a model-visible name")
	// ErrLedgerKeyOwnerMissing is a core bug: a ledgered LLM call must name the tenant of the provider whose key made it
	// (D6); a call that forgot would bypass the budget unnoticed.
	ErrLedgerKeyOwnerMissing = stderrors.New("ledger call names no key owner tenant: set it from the resolved provider")
	// The eval causes belong to `core eval` (M6): none is an HTTP catalog code, the subcommand prints them.
	ErrEvalJudgeNotConfigured  = stderrors.New("eval judge: set CORE_EVAL_JUDGE_MODEL_ID to a platform model id")
	ErrEvalJudgeNotIndependent = stderrors.New("eval judge: the model must not be a decision model or a model under test")
	ErrEvalBudgetRefused       = stderrors.New("eval refused: the estimate does not fit the configured or remaining budget")
	ErrEvalStreamTruncated     = stderrors.New("eval: the chat stream ended without a finish chunk")
	ErrEvalSetupIncomplete     = stderrors.New("eval setup: some files did not become ready; rerun setup to resume")
	ErrEvalUsage               = stderrors.New("eval: invalid arguments")
	ErrEvalNotSetUp            = stderrors.New("eval: the eval org or Agent does not exist; run core eval setup first")
	ErrEvalCredentialsMissing  = stderrors.New("eval: set CORE_EVAL_EMAIL and CORE_EVAL_PASSWORD to the eval user's login")
	ErrEvalSetChanged          = stderrors.New("eval: the set changed since it was frozen; M6 permits one frozen set")
	ErrEvalSweepNeedsSystemOne = stderrors.New("eval: sweep needs the systemone decider: role decision must be an assigned OpenRouter decision model, not the chat.fast fallback")
)
