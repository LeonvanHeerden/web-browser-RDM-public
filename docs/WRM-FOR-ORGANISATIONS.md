# WRM Pro for organisations

**Why a central, browser-based access platform is a safer way to reach servers, how WRM Pro is secured, what it does not do yet, and how you can help make it a trustworthy tool for everyone.**

> **No warranty, shared responsibility.** WRM Pro is provided **as is, without any warranty**, and its author is **not liable for any damage** that arises from its use or from a flaw in it, including attacks, ransomware or data loss, as far as the law allows (see the *No Liability* section of the [LICENSE](../LICENSE)). The security of an installation depends on the organisation that runs it: its own review and audits, its configuration, and the security layers around WRM (firewalls, segmentation, endpoint protection, backups, monitoring). Read [Responsibility](#responsibility-no-warranty-shared-security) before you put WRM into production.

I develop WRM Pro so that system administrators, and everyone else who has to reach servers, get one tool that is powerful, secure and free to use. This page is for the people who decide whether such a tool may be used in a company: security teams, IT managers and auditors. It explains the idea, the security model and the open points honestly, and it asks for your help.

- [In short](#in-short)
- [The problem with remote access today](#the-problem-with-remote-access-today)
- [What a central WRM changes](#what-a-central-wrm-changes)
- [One network entry point](#one-network-entry-point)
- [Where WRM can run](#where-wrm-can-run)
- [AI with guardrails](#ai-with-guardrails)
- [Internal web apps behind WRM](#internal-web-apps-behind-wrm)
- [How WRM is secured](#how-wrm-is-secured)
- [How WRM is built and released](#how-wrm-is-built-and-released)
- [Honest status: what is not there yet](#honest-status-what-is-not-there-yet)
- [Standards and regulations](#standards-and-regulations)
- [Security is a community effort](#security-is-a-community-effort)
- [Help wanted: contributors, auditors and companies](#help-wanted-contributors-auditors-and-companies)
- [Responsibility: no warranty, shared security](#responsibility-no-warranty-shared-security)
- [Licence for organisations](#licence-for-organisations)
- [Adopting WRM: a suggested pilot](#adopting-wrm-a-suggested-pilot)

![WRM Pro main window with a demo connection tree](images/organisations/main.jpg)

<sub>All screenshots on this page come from a demo installation with invented servers.</sub>

## In short

- **One program on one server, used from a browser.** Nothing is installed on workstations. SSH, SFTP, RDP, VNC, Telnet, web consoles, Redfish/IPMI and serial consoles are all reached through WRM.
- **Credentials stay on the server.** Passwords and keys are encrypted at rest and never sent to the browser. A workstation gets a terminal stream or a picture of the remote screen, not the secret.
- **Directory sign-in.** LDAP / Active Directory, OpenID Connect (Microsoft Entra ID, Okta, Keycloak, Google and others), SCIM, two-factor authentication, roles, teams and per-feature policies. A disabled directory account loses access to everything at once.
- **One network entry point.** Servers accept management traffic only from the WRM server, not from every workstation.
- **Everything is recorded.** A hash-chained audit log, terminal and desktop session recording, export to a SIEM, a security auditor role and a one-click lockdown.
- **AI under control.** The built-in assistant and external AI agents (over MCP) work only through WRM's policy engine, with approvals, redaction and audit. The AI can run on your own model servers so that nothing leaves your network.
- **Open about its limits.** No independent penetration test or certification yet, no commercial SLA, a single node. Details below.
- **Free for companies** to use as a work tool, including work for their own customers (see [Licence](#licence-for-organisations)).

## The problem with remote access today

Most teams reach servers with desktop tools installed on every workstation: connection managers, SSH clients, RDP clients, terminal suites. These are good tools. The risk is in the model:

- **Credentials are spread over many computers.** Each workstation holds its own copy of connections, and often passwords and private keys. A stolen laptop or a ransomware infection on one workstation carries the keys to many servers.
- **Every workstation has a network path to the servers.** Firewalls must allow SSH, RDP, WinRM and BMC ports from user networks. This is exactly the path that ransomware uses to move laterally.
- **There is no central record.** Who connected where, and what they did, is scattered across local logs, if it exists at all.
- **Offboarding is slow.** A leaver's copies of credentials stay on their devices until every shared password is rotated.
- **AI agents connect directly.** An AI coding agent on a laptop runs SSH with the user's own keys. The company cannot see what it does, and the rules are whatever the agent's settings say.
- **Internal web apps sit on open ports.** Small internal tools are often reachable on their own address and port, with weak or no sign-in.

## What a central WRM changes

| | Desktop tools on every workstation | One central WRM server |
|---|---|---|
| **Where credentials live** | On every workstation, often unencrypted or protected by one master password | Encrypted on one hardened server, never sent to the browser |
| **Sign-in** | Local profile or per-tool vault | Directory account (LDAP/AD, OIDC), 2FA, step-up for dangerous actions |
| **Network path to servers** | From every workstation | Only from the WRM server |
| **Audit** | Local, scattered, easy to lose | Central, hash-chained, recorded sessions, SIEM export |
| **Offboarding** | Rotate every secret the person could have copied | Disable the directory account; shared secrets were never seen |
| **Policies** | Per tool, per workstation | Per role, team and connection, enforced on the server |
| **Incident response** | Find and clean every workstation | Lockdown ends every session at once; one place to investigate |
| **AI agents** | Use the user's own keys directly | Go through WRM's policy engine, approvals and audit |

A central WRM also brings a new risk: **the WRM server becomes a valuable target** and a single point of access. Treat it as a critical system (see [Adopting WRM](#adopting-wrm-a-suggested-pilot)).

## One network entry point

| Firewall rule | Today | With WRM |
|---|---|---|
| Users → servers (SSH 22, RDP 3389, WinRM 5985/5986, VNC, BMC web and IPMI) | Allowed from user networks | **Closed** |
| Users → WRM server (HTTPS 443) | n/a | Allowed, ideally only from the VPN or admin networks |
| WRM server → servers (management ports) | n/a | Allowed, only to the servers WRM manages |

What this gives you:

- **A smaller attack surface.** An infected workstation has no direct path to server management ports.
- **Harder lateral movement.** Ransomware and attackers can no longer use stolen credentials from a workstation to reach servers directly.
- **Simpler, auditable firewall rules**, and one place to cut all administrative access during an incident.

Plan for it: a protected backup of the WRM server, a documented emergency path (break-glass) if WRM is unavailable, and closing the old rules step by step, segment by segment.

## Where WRM can run

WRM is a single binary for Linux, Windows, macOS, FreeBSD, OpenBSD and Android (Termux), or a Docker image. It can run as a service on Windows, Linux (systemd) and macOS (launchd).

**Inside your network.** The usual choice: a dedicated, hardened VM next to your other management systems.

**Outside your network.** WRM can also run on a separate VM at a cloud provider (for example in an EU region), behind the provider's firewall. It is then not a member of your domain and not on your hypervisors, storage or backup systems, so ransomware that spreads through the directory and the infrastructure does not reach it; its audit log and recordings survive for forensics. In that setup, keep the two directions apart:

- **Into WRM:** users come through your existing VPN and, optionally, a Zero Trust access proxy (for example Cloudflare Access with your identity provider and MFA). WRM can listen only on loopback behind an outbound-only tunnel, so it has no public port. WRM accepts proxy headers only from the proxies you list (`WRM_TRUSTED_PROXIES`).
- **From WRM to your servers:** a narrow site-to-site tunnel that **your side** opens, allowing only the management ports of the servers WRM manages, with alerts on your firewall. Never make WRM an ordinary VPN client with access to your whole network.
- **Directory sign-in keeps working:** OIDC (for example Entra ID with Conditional Access) works directly; on-premises Active Directory works over LDAPS through the tunnel to one or two domain controllers.

External layers lower the chance that an attacker reaches WRM, but they do not change what an attacker can do after breaking into it. That is decided by the narrow tunnel, which you can cut at any time.

**On a laptop, for field work.** The same program runs on an administrator's laptop, listening only on `127.0.0.1`. On site, the administrator connects directly to servers, web consoles, BMCs and serial or USB consoles, with the same interface, even without a connection to the central WRM. Credentials for those servers are then on the laptop, so an organisation should set conditions: full-disk encryption, a security level, only the connections needed on site, and SIEM export.

## AI with guardrails

![Set up AI: the assistant is off until an administrator turns it on and adds a provider](images/organisations/ai-setup.jpg)

### The built-in assistant

The assistant sits next to the terminal, the file manager and the logs, on Linux (SSH) and Windows (WinRM). It reads logs, services and system state and explains what is wrong.

- **The model never gets a shell or a password.** It can only call WRM's fixed tools. A permission engine on the WRM server decides each call.
- **Modes:** read-only, ask before every change, or automatic within explicit limits. Mode rules per tag, folder or host make production read-only.
- **Always blocked**, in every mode and even after an approval: wiping disks and system directories, stopping SSH, flushing the firewall, `curl … | sh` and similar.
- **Approvals** show the exact command or a diff. Sensitive files are not read without the user. Secrets in output are redacted before they reach the model.
- **Everything is audited**: each request (provider, model, tokens), each tool call, each approval, and the session transcript is recorded like a terminal session.
- **Off by default.** An administrator turns it on, chooses the providers and the policies. A kill switch stops every AI session at once.

### Your own AI servers

AI providers are defined centrally by an administrator. Users choose only among them.

| Provider type | Examples | Where the data goes |
|---|---|---|
| **Your own AI server** | Ollama, vLLM, LM Studio or any server with an OpenAI-compatible API, in your network or on the WRM host | Stays in your network |
| **Corporate cloud under your contract** | Azure OpenAI, AWS Bedrock, Google Vertex AI, in the region you choose | To that provider, under your agreement |
| **Public AI APIs** | Anthropic, OpenAI, OpenCode | To that provider; only if you allow it |

To keep everything internal: define only your own AI server as the organisation's provider, restrict the allowed provider types (`ai_provider_kinds`), turn personal API keys off (`ai_personal_keys`) and limit the models (`ai_models`). WRM can install Ollama on its own host and download a model, with an administrator's confirmation and an audit record. Most other AI platforms and gateways (for example LiteLLM or a corporate AI proxy) speak the OpenAI-compatible API and usually work already; if you need a platform WRM does not support, ask for it or contribute it.

Honest note: models that fit on one GPU server are weaker than the strongest cloud models. For reading logs, explaining errors and simple analyses they are usually enough.

### AI agents through WRM instead of direct access

WRM is also an **MCP server**. AI apps and agents (Claude, ChatGPT, Claude Code, Codex, Cursor, OpenCode and other MCP clients) can work on servers **through WRM** instead of with the user's own SSH keys.

| | Agent connects directly | Agent works through WRM (MCP) |
|---|---|---|
| **Credentials** | The user's keys and passwords on the laptop; the agent can read or use them | Stay encrypted on the WRM server; the agent holds only a scoped, expiring token |
| **Which servers** | Every server the user has a key and a route to | Only the servers the user picked, within their WRM rights |
| **What it may do** | Whatever the agent's own settings allow; the user can switch them to "allow everything" | Decided by WRM's policy engine; limits set by administrators cannot be bypassed |
| **Approvals** | In the agent app, if enabled | In WRM, with the exact command; dangerous actions only in WRM |
| **Visibility and audit** | Only in the app window on that computer | Every call in the audit log and SIEM, live view, transcripts |
| **Stopping it** | Close the app, remove keys from every computer | Revoke in one click, token expiry, AI kill switch, lockdown, disabling the directory account |
| **Prompt injection** (hostile text in a log or file) | The agent can run anything the key allows | The agent can only ask; no tool changes its rights, and changes still need approval |

MCP is **off by default**. Tokens are stored only as hashes, are bound to one user, chosen servers, a mode, scopes and an expiry, and have no refresh tokens. Prefer the local bridge (the plugin or setup script that runs on the user's computer) so that WRM need not be reachable from the internet. If nothing may leave your network, use the built-in assistant with your own model server, or an MCP client that runs a local model.

## Internal web apps behind WRM

Internal web applications can be wrapped as **WRM addons** (app proxy). WRM then becomes the single sign-in portal in front of them:

- The app listens only on its own server's loopback address and is no longer reachable on an open port.
- Users sign in once to WRM with their directory account and 2FA. WRM passes their identity, role and team to the app, so the app needs no password store of its own. Viewers cannot change data.
- Access is granted per user and team in one place, changes can require step-up, and everything is in the audit log. Disabling an account, signing out or a lockdown closes access to every app at once.
- An addon is installed disabled, pinned by checksum, and gets only the permissions an administrator approves. It never sees stored secrets.

**Private addons stay private.** An organisation can develop its own addons, keep them in its own Git server and install them only in its own WRM. Addons marked `"distribution": "private"` are refused by the public community catalogue. Generic improvements are welcome back in this repository, but sharing is always the organisation's own choice.

## How WRM is secured

![Security levels and the security posture report](images/organisations/security.jpg)

**Identity and access**
- Local accounts with 2FA (TOTP), LDAP / Active Directory with group-based rules, OIDC single sign-on, SCIM provisioning. Linked accounts are revalidated, and a disabled account ends every session, tunnel and AI connection.
- Roles (administrator, security auditor, operator, user), teams, per-feature policies (clipboard, file transfer, tunnels, AI…), step-up re-authentication for dangerous actions, break-glass accounts.
- Sharing access without revealing the password, with roles and expiry.

**Secrets**
- Passwords, private keys and tokens are encrypted at rest with a key kept outside the database file. They are never sent to the browser.
- Host keys are verified; jump hosts and tunnels follow the same rules as terminals.

**Visibility**
- A hash-chained audit log with a verification button, recordings of terminal and desktop sessions, export to syslog (TLS), Splunk and Microsoft Sentinel, alerts, and a read-only **security auditor** role.
- **Lockdown**: one action signs out everyone except break-glass administrators, ends their terminals, shared sessions and tunnels, ends every AI session and AI connection, and refuses shares.

![Audit log with integrity verification](images/organisations/audit-siem.jpg)

**Secure defaults**
- WRM listens on `127.0.0.1` by default. In a new installation the desktop clipboard, desktop file transfer, the AI assistant and AI connections (MCP) are off until an administrator turns them on.
- **Security levels** (Home, Business, Enterprise) set minimums: for example, Business and Enterprise require 2FA for everyone, step-up for dangerous actions, HTTPS from non-loopback addresses and verified WinRM TLS, turn on the audit log and session recording, and refuse unsigned self-updates.
- A **security posture report** grades the installation against its level and gives the fix for every finding.

The full threat models are in [SECURITY.md](../SECURITY.md), and the architecture in [ARCHITECTURE.md](../ARCHITECTURE.md).

## How WRM is built and released

- **Every change** runs through CodeQL, govulncheck, gosec (against a reviewed baseline), staticcheck, gitleaks, actionlint and zizmor, dependency review, Trivy (container image), an automated security review of each pull request, the full race-detector test suite, nightly fuzzing and a nightly OWASP ZAP scan. The list is in [SECURITY.md](../SECURITY.md#continuous-security-checks).
- **Releases** are built by CI, signed with ed25519, and come with a CycloneDX SBOM and SLSA build provenance. Self-update refuses a release whose signature does not verify.
- **Reviews:** an external security review (65 findings) and an internal audit took place in December 2026. Findings were fixed in order of severity, and the remaining work is public in [docs/SECURITY-PLAN-2026-12.md](SECURITY-PLAN-2026-12.md).
- **Speed:** I develop WRM with the help of AI, in public. Reported problems can usually be fixed within days, and every fix still goes through the same checks and a signed release. Organisations decide themselves when to upgrade.
- **Reporting a vulnerability:** privately, through GitHub's private vulnerability reporting, as described in [SECURITY.md](../SECURITY.md#reporting-a-vulnerability).

## Honest status: what is not there yet

- **No independent penetration test and no certification** (for example ISO/IEC 27001 or Common Criteria) of WRM itself.
- **No commercial support or SLA.** WRM is developed by one maintainer, with the community.
- **A single node.** There is no built-in high availability yet. Plan backups and a restore procedure.
- **Open items of the security plan** ([status table](SECURITY-PLAN-2026-12.md)), for example the data-directory permissions of the Windows service and the access model for personal and server installations.
- **Planned** ([access platform plan](ACCESS-PLATFORM-PLAN-2026-12.md)): just-in-time access requests with approval and expiry for people, WRM as an SSH certificate authority with short-lived certificates, protected backups with an external key store, device trust through the identity provider, and several WRM nodes with optional PostgreSQL.
- **WRM is source-available, not open source in the OSI sense** (see [Licence](#licence-for-organisations)). The code is public and can be audited by anyone.

## Standards and regulations

WRM is **not certified** against any standard, and using it does not make an organisation compliant. Compliance is always the result of an organisation's own processes and controls. WRM can, however, implement or support many of the technical controls that these frameworks ask for, and produce evidence for them:

| Framework | Requirement (summary) | How WRM helps |
|---|---|---|
| **NIS2** (EU 2022/2555), Art. 21 | Access control, MFA, cryptography, incident handling, business continuity, supply chain and secure development | Directory sign-in with 2FA, roles and policies, encrypted secrets, audit and SIEM, lockdown, signed releases with SBOM |
| **DORA** (EU 2022/2554) | ICT risk management, logging, access control, incident management for financial entities | Central access with audit, recording and SIEM export; least-privilege policies |
| **GDPR** (EU 2016/679) | Security of processing, data minimisation, accountability | Self-hosted; AI on your own model servers; redaction of secrets; retention settings for transcripts and recordings |
| **Cyber Resilience Act** (EU 2024/2847) | Secure by default, vulnerability handling and disclosure, SBOM, security updates; reporting since September 2026, main obligations from December 2027 | Secure defaults, a public security policy, SBOM and signed updates. Help is welcome to formalise support periods and advisories |
| **ISO/IEC 27001:2022**, Annex A | 5.15–5.18 access control and identity, 8.2 privileged access, 8.5 secure authentication, 8.15–8.16 logging and monitoring, 8.20–8.22 network security and segregation, 8.24 cryptography | Central privileged access, directory identity, 2FA, audit and recording, one network entry point, encryption at rest |
| **NIST CSF 2.0** | PR.AA identity and access, PR.DS data security, DE.CM continuous monitoring, RS incident response | As above, plus monitoring, alerts and lockdown |
| **CIS Controls v8** | 5 account management, 6 access control, 8 audit logs, 12–13 network management and monitoring | Accounts from the directory, per-feature policies, audit and SIEM, one entry point |
| **NIST SP 800-207** (Zero Trust) | Per-session access through a policy decision point, no implicit trust from the network | Every session goes through WRM's sign-in and policies; servers trust only WRM |

The goal of the project is that WRM meets the expectations of EU and international security standards. Help from people who know them well is very welcome (see below).

## Security is a community effort

No single developer can make software secure alone. How secure and reliable WRM becomes depends on the people and companies who use it:

- **Audits.** Every security review, penetration test or code audit that an organisation runs on WRM, and shares, makes WRM safer for everyone who uses it.
- **Responsible disclosure.** Researchers who report problems privately give everyone a fix before attackers know about the problem.
- **Real-world requirements.** Companies that use WRM in regulated environments know which controls and evidence auditors ask for.
- **Code and reviews.** Every reviewed pull request is one more pair of eyes on the code.

Because the code is public, anyone can check what WRM does, rather than having to trust a vendor's claims. Because I develop it with the help of AI, verified findings can usually be turned into tested fixes within days.

## Help wanted: contributors, auditors and companies

I am looking for people and organisations who want to help build a secure, reliable remote access platform that is available to everyone:

- **Security researchers and penetration testers:** test WRM and report findings privately ([SECURITY.md](../SECURITY.md#reporting-a-vulnerability)). You are credited in the release notes if you want.
- **Companies using WRM:** share the results of your audits and penetration tests (privately first if they contain vulnerabilities), tell me which controls your auditors need, and sponsor or commission features that you need.
- **Compliance and standards experts:** help map WRM to NIS2, DORA, the CRA, ISO/IEC 27001 and other frameworks, and help prepare the documentation they expect.
- **Developers (Go, JavaScript):** see [CONTRIBUTING.md](../CONTRIBUTING.md) and the open plans in [ROADMAP.md](../ROADMAP.md), [docs/SECURITY-PLAN-2026-12.md](SECURITY-PLAN-2026-12.md) and [docs/ACCESS-PLATFORM-PLAN-2026-12.md](ACCESS-PLATFORM-PLAN-2026-12.md).
- **Translators and technical writers:** the interface and the help are in English and Croatian today; more languages and better documentation are welcome.
- **Addon authors:** build addons for your needs; publish the generic ones in the [community catalogue](https://github.com/vedranius/wrm-pro-community-addons).

Please read the contributor terms in [CONTRIBUTING.md](../CONTRIBUTING.md#contributor-terms) before you send code.

## Responsibility: no warranty, shared security

- WRM Pro is provided **as is, without any warranty or condition**. As far as the law allows, **the author and maintainer is not liable for any damage** arising from its use or from a flaw in it, under any kind of legal claim. This includes, for example, attacks, ransomware, data loss or downtime in which WRM played a part. The binding text is the *No Liability* section of the [LICENSE](../LICENSE).
- **The organisation that installs WRM is responsible for its installation**: the decision to use it, the configuration, the hosting, access rights, the security layers around it (firewalls, segmentation, endpoint protection, backups, monitoring) and regular audits.
- **What I offer** is public code, a public security policy, fast fixes for reported problems, signed releases and an honest list of known limits.
- WRM is as secure as its code, its configuration and the environment it runs in. The code is shared work; the configuration and the environment are the responsibility of each organisation.

## Licence for organisations

WRM Pro is **source-available** under the [PolyForm Noncommercial 1.0.0 and PolyForm Internal Use 1.0.0](../LICENSE) licences:

- **Free for companies of any size as a work tool:** install it on your own servers, computers or cloud accounts for any number of users, adapt it for your own needs, and use it for paid work for your own customers, as long as customers pay for your work and not for WRM.
- **Needs a commercial licence:** offering WRM to others as a hosted service, charging for access to it, reselling, white-labelling or bundling it. See [COMMERCIAL-LICENSE.md](../COMMERCIAL-LICENSE.md).

## Adopting WRM: a suggested pilot

1. **Review** this page, [SECURITY.md](../SECURITY.md) and [ARCHITECTURE.md](../ARCHITECTURE.md). Test WRM on an isolated installation (penetration test, scanning, code review).
2. **Install** WRM on a dedicated VM with HTTPS, the **Enterprise** security level, directory sign-in with 2FA, and SIEM export. Reach it only from the VPN or admin networks.
3. **Start small:** a few administrators and less critical servers. Keep AI off, or allow only your own model server, read-only on production.
4. **Change the firewall** for the pilot segment so that its management ports accept only the WRM server.
5. **Protect WRM itself:** encrypted disk, the encryption key outside the database, protected backups, a tested restore, and a break-glass procedure.
6. **Decide after the pilot** whether to widen the use, and share what you learned.

Questions, findings and ideas are welcome in the [issues](https://github.com/vedranius/web-browser-RDM-public/issues), or privately for security problems.
