---
id: access-requests
title: Just-in-time access (requests and approvals)
section: Access
order: 52
summary: Request time-limited access to protected connections, approve, shorten or deny requests, end the access of others, break-glass use.
keywords: jit, just-in-time, access request, approval, approver, grant, expiry, revoke, break-glass, protected connection, rule, folder, tag, env:prod
---
**Just-in-time access** (JIT) lets an administrator require an approved, time-limited request before a person may use certain connections. JIT is **off by default** (`jit_enabled=0`), so an upgrade changes nothing until an administrator turns it on.

## How access is decided
A connection is protected when an **access rule** matches it directly, through its folder subtree or through a tag (for example `env:prod`). Each rule chooses:
- **Approvers:** operators (`operators`, default), administrators (`admins`) or teams (`teams:netops,secops`).
- **Maximum and default duration** in minutes.
- **Require a reason** and whether the rule also applies to the connection's owner (`Applies to the owner`).

Without a matching rule nothing changes: the owner and share members keep their usual access.

**A rule protects the server, not only one line of the list.** The request is also needed for:
- another connection to the same address and port, for example a quick connection, also when the address is written another way, and the same server under another name once WRM knows its SSH host key;
- a connection that goes **through** a protected one (jump host, or the SOCKS tunnel of a connection used as proxy). Whoever connects through the tunnel needs the access, not the owner of the tunnel;
- a **tunnel** that leads to a protected server (local or remote forwarding), also over a server without a rule. Save the server as a connection to ask for access to it;
- a connection whose management controller (BMC) is a protected server;
- the saved password or key itself: showing it, duplicating the connection, rotating a credential that protected connections use, using that credential for a server its host list does not name, and an export with passwords (WRM leaves those passwords out and names the connections);
- a chain check that reads a configuration file on the server, when you add or test it. Saved chains keep running.

Tags and folders you set on your own connections do not lock other people out of the same server. What an administrator tags, or names in the rule, protects the server for everybody.

**When several rules match, all of them count:** the shortest duration, a reason when any rule wants one, and an approver whom every rule accepts (shown as `operators + admins`). Access you got for a tag or folder counts only for the rule with that tag or folder. When the server is covered by another rule too, ask for access through that connection as well.

**Changing a protected connection** (address, tags, folder) and deleting it needs active access too, because it would take the connection out of the rule. Its name, notes and login stay free. Administrators can always change connections; the audit log keeps the old and new tags and folder.

## Requesting access
1. A lock badge appears on protected connections in your tree.
2. Open the connection and choose **Request access**.
3. Enter the duration, why you need access and, optionally, a ticket or change number.
4. Your request appears in the approvers' inbox. When one of them approves it, the grant is active for the chosen time and the lock opens (a green key badge with the expiry).
5. The grant ends by itself at expiry. An approver (or you) can revoke it earlier. In both cases terminals, desktops, file sessions, tunnels, AI sessions and addon apps that were opened under that grant are closed; unrelated sessions stay open. A tunnel with the start mode *Always* waits until you have access and starts by itself.
6. A grant is for the address the connection had when you asked. After a change of address, ask again.
7. Your waiting requests are in the **account menu** (your name, top bar): ✕ cancels one. A request that nobody decides expires after 7 days; ask again if you still need it.

If a rule requires a reason, a request without one is refused. The maximum duration is limited by both the rule and the administrator's server-wide maximum.

## Approving, denying and revoking
Approvers see waiting requests with a badge on the top bar and the **🔐 Access approvals** inbox, or through the one-click link `/?access=<id>` (the same pattern as `/?approval=<id>` for AI approvals). Each card shows the requester, reason, reference, the minutes asked for, the rule's approvers and the requester's recent requests. Below the requests the inbox lists the **active access of other people** that you may end.

- **Approve** creates the grant. Change **Minutes** first to give a shorter time; the note reaches the requester with the decision.
- **Deny** rejects the request and tells the requester.
- **Revoke** ends active access at once and closes the sessions opened under it. The 🔐 button stays in the top bar while there is access that you may revoke.
- **Cancel** lets the requester withdraw a pending request.

**Nobody can approve their own request**, also not when they are an administrator. Approving and revoking use the administrator's step-up policy when `require_step_up` is on (password and 2FA confirmation). Every rule change, request, decision, first use, expiry, revocation and break-glass use is written to the audit log (`access.*`).

The **account menu** shows your own active access with a countdown and a button to give it back early. A link `/?access=<id>` opens the approvals inbox; if the request is already decided, WRM says so.

## Break-glass access
A **break-glass administrator** (`break_glass=1`) may open a protected connection without a grant after giving a reason. The reason is required, the use is audited as `access.break_glass`, raises a security alert and notifies administrators. If the policy is off, an administrator can still open the connection this way, but it never happens silently.

## Lockdown and access rules
While WRM is in **lockdown**, new access requests and approvals are refused. Existing grants stay until expiry but only break-glass administrators can sign in.

## For administrators
Open **Admin panel → Just-in-time access** to manage access rules. Choose the connection or folder by name (a long list can be searched), or type a tag; for a tag you can limit the rule to the connections of one owner. The form previews which connections the rule covers, and which others are protected with them because they lead to the same servers. In the list of rules, `2 + 1` under *Covered connections* means two covered and one more to the same servers. The **Security policies → Just-in-time access (JIT)** group holds the settings:

| Setting | Default | Meaning |
|---|---|---|
| `jit_enabled` | `0` | Turn just-in-time access on. Off leaves the previous behaviour unchanged. |
| `jit_max_minutes` | `480` | Longest grant any rule or request may use (15–1440). |
| `jit_default_minutes` | `60` | Suggested duration of a new request (1–1440). |
| `jit_require_reason` | `1` | Require a written reason on every request. |

Every setting can be forced with `WRM_JIT_ENABLED`, `WRM_JIT_MAX_MINUTES`, `WRM_JIT_DEFAULT_MINUTES` and `WRM_JIT_REQUIRE_REASON`.

On **Business** and **Enterprise**, the security posture page checks that connections tagged `env:prod` or `env:production` are covered by a rule (**JIT coverage of production connections**). A connection covered by a rule shows a lock badge to its users; background monitoring, status checks, chains and Git checks are not blocked by JIT.
