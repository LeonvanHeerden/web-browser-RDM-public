---
id: device-trust
title: Device trust (managed devices only)
section: Administration
order: 162
summary: Let only managed, compliant devices sign in to WRM through Microsoft Entra Conditional Access and an authentication context, or through a zero-trust proxy with device posture rules.
keywords: device trust, compliant device, managed device, conditional access, authentication context, acrs, acr, claims, entra, azure ad, intune, zero trust, device posture, cloudflare access, trusted proxies, byod
ui: #modal-sso
open: admin:sso
admin: true
---
WRM does not inspect devices itself. The **identity provider** (or a **zero-trust proxy** in front of WRM) decides whether a device is trusted, and WRM refuses sign-ins that did not pass that decision.

## How WRM asks for it
In **Admin panel → Directory sign-in**, a provider with **Require MFA proven by the provider** and values in the field below it (for example `c1`) makes WRM:
- ask for those values at every sign-in: for Microsoft Entra ID as an **authentication context** in the `claims` request (`acrs`, essential), for other providers as `acr_values`;
- refuse an ID token that shows neither a second factor (`amr`) nor one of the values (`acr` or `acrs`).

**Accept only these values** makes the check strict: one of the values must be in the token, and a second factor alone is not enough. **Device trust needs this option.** The request goes through the user's browser, so somebody could take the values out of it and sign in from any device. If the provider then reports a second factor in the token, WRM would accept it without this option. (Microsoft Entra v2.0 tokens normally report none, but do not rely on that.)

Entra adds an authentication context to the token only after its Conditional Access policy for that context is satisfied. A policy that requires a **compliant device** therefore limits WRM sign-in to managed devices.

## Microsoft Entra: step by step
Needs Entra ID P1 (Conditional Access) and devices managed by Intune with a compliance policy.
1. **Entra admin center → Entra ID → Conditional Access → Authentication context → New authentication context.** Name it (for example "Managed device for WRM"), tick **Publish to apps**, note its ID (`c1` to `c99`) and save.
2. **Conditional Access → Policies → New policy.**
   - *Users:* the users or groups who use WRM. Exclude your emergency (break-glass) accounts.
   - *Target resources:* under *Select what this policy applies to* choose **Authentication context**, then the one you made.
   - *Grant:* **Grant access** with **Require device to be marked as compliant** (and, if you want, **Require multifactor authentication**, with **Require all the selected controls**).
   - Start in **Report-only**, check the sign-in logs, then switch the policy **On**.
3. In WRM, edit the Entra provider: tick **Require MFA proven by the provider**, enter `c1` and tick **Accept only these values**. With several contexts (comma separated) one of them is enough. Save and use **Test connection**.
4. Sign in from a managed and an unmanaged device: the unmanaged one is stopped by Entra, or refused by WRM if the token lacks `c1`.

Tips:
- The browser must pass the device identity to Entra: Microsoft Edge signed in with the work profile, or Chrome with Microsoft's single sign-on extension on Windows and the Company Portal on macOS.
- A Conditional Access policy that targets the WRM app registration directly also works and cannot be skipped from the browser. The authentication context adds a check in WRM itself. You can use both.
- Step-up re-authentication in WRM asks for the same context again.
- Every enabled provider needs the setting: a user could otherwise sign in through a provider without it. WRM passwords and LDAP passwords go around the provider and work from any device: set **Password sign-in** (`local_login`) to **Only break-glass administrators**, and put LDAP users behind a zero-trust proxy.

## Other identity providers
Okta, Keycloak, ADFS and others receive the values as `acr_values`. Configure the provider so that the requested `acr` is issued only after its device check (for example an authentication policy that needs a managed device) and enter that `acr` value in WRM.

## Zero-trust proxy instead
Put WRM behind an access proxy that checks device posture before any request reaches WRM (for example Cloudflare Access with device posture rules, or another identity-aware proxy):
- set **access mode** to `proxy` in **Admin panel → Security policies** and list the proxy's addresses in `WRM_TRUSTED_PROXIES`, so WRM accepts requests only from it;
- for Cloudflare Access also set `cf_access_team_domain` and `cf_access_aud`, so WRM verifies the `Cf-Access-Jwt-Assertion` on every request.

## Security posture
**Admin panel → Security** shows **Device trust at directory sign-in** on the Business and Enterprise levels, and on Home while a directory is enabled. It is OK in two cases:
- every enabled provider has **Accept only these values** on, password sign-in is limited to break-glass administrators and no LDAP directory is enabled;
- the access mode is `proxy` with a list of trusted proxies. WRM cannot see whether that proxy checks devices, so verify it there.

Otherwise it is a hint on Home and Business and a warning on Enterprise. *The directory sign-in is covered, but WRM or LDAP passwords work from any device* means that the providers are set correctly and only the passwords are left.
