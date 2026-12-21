---
id: activity-center
title: Activity Center
section: Basics
order: 45
summary: One place for running, failed and recent background work: AI sessions, approvals, Git checks and file transfers.
keywords: activity, tasks, background, running, failed, history, ai, approval, git, check, transfer
ui: #btn-activity, #pnl-activity
---
## Activity Center
The **🧾 Activity** panel (tabs next to Sessions and AI activity) and the **🧾** top-bar button collect background work from several places in one view:

- **Running now:** active AI assistant sessions (mode, provider/model, working or waiting for approval), connected AI apps, a running Git check and a file transfer in progress.
- **Needs attention:** waiting approvals, failed AI sessions and Git checks that finished with errors. A badge on the top-bar button shows how many items need attention (or how many are running when nothing needs attention).
- **History:** recent ended AI sessions, finished Git checks and completed file transfers, newest first, with a filter by kind. Git checks are remembered per user in this browser; no secrets are stored.

**Open** jumps to the normal place: the live AI session or its transcript, the approval inbox, the Git workspace or the AI live view. The Activity Center never starts, cancels or retries work by itself; every action keeps its normal permissions and confirmations.
