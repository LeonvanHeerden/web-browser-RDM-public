---
id: git-confidence
title: Deployment confidence
section: Operations
order: 86
summary: A one-screen summary of what runs where, which environments are up to date, need review or are locked, and a risk summary before every deploy.
keywords: git, deploy, confidence, overview, matrix, environment, drift, lock, rollback, risk, review
ui: #git-ws
---
## Deployment confidence
In the Git workspace **Simple** mode (also the default when the global interface is Simple), the top of the page shows a **Deployment confidence** card above the environment cards:

- **Summary chips** count environments by state: **Up to date**, **Update available**, **Needs review** (drift or mixed files), **Not installed**, **Error**, **Unknown** and **Locked**, next to the number of services and the time of the last check.
- **What runs where** is a matrix with one row per service environment: status badge, deployed version(s), the target version and commit, lock owner (`Locked by …`) and drift (`Servers differ`). **Show** scrolls to that environment's card and highlights it.
- The matrix and chips update as each environment is read from its servers; **Refresh** re-reads all of them.

## Risk summary before a deploy or rollback
The deploy review shows a **Risk summary** at the top that follows your choices live: files added, changed and removed across the selected destinations, files you excluded, warnings or errors, whether typed confirmation is required, and enabled options (post-deploy command, service restart). The existing server-side checks stay in force: compare, typed confirmation for protected environments, lock, backup and post-checks. Rollback still shows what is current and what will be restored; no secret is shown.

The confidence card and risk summary are read-only views of the existing environment, plan and history endpoints; they add no permission and never start a deploy, rollback or check on their own.
