# visitorctx

The widget visitor a request or run belongs to, carried in the context next to the tenant (R2, R6).

- `With` / `From`: the verified visitor (id and widget). Set by the public chat service for a request and by the chat
  worker from the job; never read from a request body.
- `Hash`: the `vidHash` written to audit rows instead of the visitor id (R13).

Conversation and run repositories treat the visitor as one of the two owners a conversation can have (a user or a
visitor), so a visitor only ever reaches their own rows.
