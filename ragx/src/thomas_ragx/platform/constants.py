from typing import Final

HTTP_STATUS_CLIENT_ERROR: Final = 400
HTTP_STATUS_RATE_LIMITED: Final = 429
HTTP_STATUS_SERVER_ERROR: Final = 500

# The `outcome` value of provider-call logs, metrics and ledger rows.
OUTCOME_SUCCESS: Final = "success"
OUTCOME_ERROR: Final = "error"
