---
id: addon-trust
title: Addon health, trust and permissions
section: Personalise
order: 121
summary: See where each addon was installed from, what its capabilities mean in plain language, what it may do, and whether its background checks are healthy.
keywords: addons, health, trust, permissions, capabilities, source, local, community, jobs, error, update
ui: st-addons
---
## Addon health and trust
**Settings → Addons** shows a compact **Addon health and trust** summary above the installed addons for administrators:

- **Counts and issues:** how many addons are OK, disabled, waiting for approval, in warning or in error. Addons that need attention are listed with a short reason: the last background-check error, the number of paused checks, or an update asking for more permissions.
- **Per addon card:** the source of the installation (**Local program offer**, **Community library** or **Uploaded archive**), a status pill (OK, Disabled, Needs approval, Warning, Error), its capabilities with plain-language explanations in the tooltip, the **Permissions** list in words, and the result of its background checks (how many pass, the last run and the last error, when it declares jobs).
- **Where the health data comes from:** the existing addon list and the addon's own `instances/{id}/jobs` endpoint, read only for administrators. No new endpoint or permission is added and no secret is shown.

## What stays the same
Installing, enabling, disabling and removing an addon keep the existing confirmation and permission sheet; an update that asks for more permissions still stays disabled until someone allowed to enable it approves the sheet. Health is a read-only overview: it never starts, pauses or resumes a check or a job. For the full update permission diff and the job history, open the addon's own panel or **Admin → Addons** details as before.
