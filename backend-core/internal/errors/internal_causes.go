package errors

import stderrors "errors"

// These causes are internal control and storage failures. Public boundaries normalize them to catalog errors.
var (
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
	ErrAppTokenClaimsInvalid = stderrors.New("app token: an org (not the platform), a scope and a valid request id are required")
	ErrRagxResponseTooLarge  = stderrors.New("ragx response exceeds CORE_RAGX_MAX_RESPONSE_BYTES")
	// ErrToolWithoutKB is a core bug (A2-7): the tool caller was given no KB, so there is nothing to sign into the token.
	ErrToolWithoutKB            = stderrors.New("ragx tool call without a knowledge base")
	ErrToolInputNotObject       = stderrors.New("tool input is not a JSON object")
	ErrRagxResponseNoData       = stderrors.New("ragx tool response has no data member")
	ErrHealthcheckTargetInvalid = stderrors.New("healthcheck target must be api or worker")
	ErrPeriodicJobInvalid       = stderrors.New("periodic job needs a name, a run function, and a positive interval and timeout")
	ErrRunLeaseLost             = stderrors.New("run lease lost: the token no longer holds a live lease on a running run")
	ErrRunLeaseHeld             = stderrors.New("run lease is still held; retry settlement after it expires")
	ErrRunEventUnknown          = stderrors.New("run stream event has an unknown type")
	ErrRunEventInvalid          = stderrors.New("run stream entry has no readable event")
	ErrRunStreamBlockInvalid    = stderrors.New("run stream block window must be positive")
	ErrRunControlInvalid        = stderrors.New("run control subscription failed")
	ErrRunExecutorMissing       = stderrors.New("chat run worker has no executor")
	ErrRunExecutorPanic         = stderrors.New("chat run executor panicked")
	ErrRunExecutorNoTerminal    = stderrors.New("chat run executor returned no terminal event")
	ErrConsumerGroupMissing     = stderrors.New("redis consumer group does not exist on the stream")
	ErrChatRunJobInvalid        = stderrors.New("chat run job payload is not a run id and a user id")
	ErrUIStreamUnknownToolCall  = stderrors.New("ui stream: tool result for a call that has no input event")
	ErrUIStreamUnknownEvent     = stderrors.New("ui stream: unknown chat event type")
	ErrRunStopped               = stderrors.New("run stopped by the user")
	ErrToolRunsInCore           = stderrors.New("chat tools run in core's loop; Genkit only returns the requests")
	ErrToolSchemaMissing        = stderrors.New("ragx spec has no schema for a chat tool")
	// ErrLedgerKeyOwnerMissing is a core bug: a ledgered LLM call must name the tenant of the provider whose key made it
	// (D6); a call that forgot would bypass the budget unnoticed.
	ErrLedgerKeyOwnerMissing = stderrors.New("ledger call names no key owner tenant: set it from the resolved provider")
)
