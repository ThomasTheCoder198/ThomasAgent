package outbound

// Exported only for the external guarded_client_test: it injects a fake resolver and dialer so the policy table
// runs without DNS or sockets.
var NewGuardedClientForTest = newGuardedClientWith
