---
id: ai-profiles
title: AI profiles and approvals
section: AI
order: 112
summary: Give each user one AI profile (AI observer, AI rookie, AI operator, AI god) instead of typing scopes and modes, and see where each kind of approval is answered.
keywords: ai profile, role, ai god, ai rookie, observer, operator, permissions, scopes, modes, approve, approval, elicitation, full access, delete, find -delete, blocked, mode rules
ui: #ai-profiles, #mcp-my-profile
---
An **AI profile** is one choice that sets everything the AI may do for a user, on the built-in assistant and on AI apps such as Claude connected over MCP. Administrators pick it in *Admin → AI assistant → Usage per user → Profile*; **Default AI profile** applies to everyone without their own.

| Profile | Modes | Changes | Deletes | Full access | Approve in the AI app |
|---|---|---|---|---|---|
| **By the AI policies** | as set in the policies | as set | as set | as set | as set |
| **AI observer** | read-only | never | never | no | yes |
| **AI rookie** | read-only, ask | every change with an approval | never (deleting commands and storage deletes are refused) | no | yes |
| **AI operator** | read-only, ask, automatic | with approval, or automatic within limits | with approval | no | yes |
| **AI god** | read-only, ask, automatic | with approval | with approval | yes, on AI connections that choose it | yes |

"By the AI policies" is the default, so upgrading changes nothing until an administrator picks a profile. A profile replaces the lists in *Allowed modes*, *Allowed scopes*, *Approvals in the AI app* and the full access switch for that user. **Mode rules** (per tag, folder, connection or host) still narrow every profile, so for example a `prod` tag can stay read-only even for AI god. The security level wins too: at Business and Enterprise level no profile gets full access, automatic mode or approvals in the AI app.

When an administrator narrows a user's profile, the user's AI connections that ask for more than the new profile allows are revoked and the app connects again.

## Where approvals are answered
- **Ordinary changes** (commands, file edits, transfers, deleting files with an approval): in the AI app itself when the profile allows it and the app supports MCP questions (elicitation), otherwise in WRM.
- **Destructive commands** (the core class such as `rm -rf /` or `mkfs`, which only full access can turn into an approval) and addon changes: only in WRM. The AI shows a link that opens just that request in WRM with Approve / Deny, so you don't have to look for it.
- The core destructive class (`rm -rf /`, `mkfs`, `dd` to a disk …) is never run by any profile. The AI is told so and suggests a bounded command instead or asks you to run it yourself.

## Deleting files directly in /
A service that wrote stray files into `/` can be cleaned up with a bounded command such as `find / -maxdepth 1 -type f \( -name '*.m4s' -o -name '*_init.mp4' \) -delete` or `rm -f /p1.m3u8 /p2.m3u8`. WRM no longer refuses the `find` form outright: it always asks for an approval (never automatic) when the command only deletes named files (`-type f`, explicit `-name` patterns, `-maxdepth 1`) in one directory that is not a system tree such as `/etc`, `/usr` or `/boot`. Recursive deletes of `/` or system directories stay refused.

## Checkboxes instead of typing
*Allowed modes*, *Allowed scopes* and *Allowed provider kinds* are ticked from a list, and **Mode rules** are added row by row (where, value, allowed modes) instead of writing JSON.
