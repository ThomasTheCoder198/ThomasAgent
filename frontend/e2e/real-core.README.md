# Real-core e2e (`@real`)

Runs the M2 acceptance flows against the real stack. Nothing is mocked.

1. From the repository root, start `task up` and `task up:ragx`, run `task migrate`, then run `task core:serve` in Git Bash.
2. Owner setup (once): configure an OpenRouter provider and the `chat.default` and `chat.fast` roles (optionally `decision` = Jev); prepare org A with at least one Knowledge Base that holds an ingested PDF and DOCX; provision org B.
3. Start the frontend against core: `Set-Location T:\ThomasTheRagx\frontend; $env:WEB_CORE_URL='http://localhost:8080'; npm run dev`.
4. Run from `frontend`: `$env:REAL_CORE='1'; $env:E2E_ORG_ID='<org A>'; $env:E2E_SECOND_ORG_ID='<org B>'; $env:E2E_QUESTION='<a question the PDF answers>'; $env:CORE_AUTH_OWNER_EMAIL='…'; $env:CORE_AUTH_OWNER_PASSWORD='…'; npx playwright test e2e/real-core.spec.ts --project desktop`.

The suite creates an Agent named `e2e-<timestamp>` and deletes it at the end, or in an after-all step when a test fails. The Agent is created on the Knowledge Base the dialog preselects, the first one of org A, so that KB must hold the PDF that `E2E_QUESTION` asks about. Org A may have other Agents: the suite picks its own in the chat. A killed run can leave an `e2e-*` Agent behind; delete it on `/agents`. `E2E_SECOND_ORG_ID` is optional (the isolation test is skipped without it). `REAL_CORE=1` is required to include this suite in a Playwright run.

The M2 milestone captures (`m2-<screen>-<viewport>-<theme>.png` in `docs/superpowers/reports/`) come from `e2e/screens.spec.ts`: `SCREENS=1 REAL_CORE=1 npx playwright test e2e/screens.spec.ts --project desktop`. Org A needs at least two Agents (the empty-chat capture asserts the Agent picker) and an ingested KB; the capture asks `E2E_QUESTION` once.
