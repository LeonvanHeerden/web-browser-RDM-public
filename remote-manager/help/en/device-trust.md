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

Because Entra adds an authentication context to the token only after its Conditional Access policy for that context is satisfied, a policy that requires a **compliant device** limits WRM sign-in to managed devices.

## Microsoft Entra: step by step
Needs Entra ID P1 (Conditional Access) and devices managed by Intune with a compliance policy.
1. **Entra admin center → Conditional Access → Authentication contexts → New authentication context.** Name it (for example "Managed device for WRM"), pick an ID such as `c1`, tick **Publish to apps** and save.
2. **Conditional Access → Policies → New policy.**
   - *Users:* the users or groups who use WRM. Exclude your emergency (break-glass) accounts.
   - *Target resources:* choose **Authentication context** and select `c1`.
   - *Grant:* **Grant access** with **Require device to be marked as compliant** (and, if you want, **Require multifactor authentication**, with **Require all the selected controls**).
   - Start in **Report-only**, check the sign-in logs, then switch the policy **On**.
3. In WRM, edit the Entra provider: tick **Require MFA proven by the provider** and enter `c1` (several contexts: comma separated). Save and use **Test connection**.
4. Sign in from a managed and an unmanaged device: the unmanaged one is stopped by Entra, or refused by WRM if the token lacks `c1`.

Tips:
- The browser must pass the device identity to Entra: Microsoft Edge signed in with the work profile, or Chrome with Microsoft's single sign-on extension on Windows and the Company Portal on macOS.
- A Conditional Access policy that targets the WRM app registration directly also works; the authentication context adds a check in WRM itself, so a token from a sign-in that skipped the policy is refused.
- Step-up re-authentication in WRM asks for the same context again.
- Every enabled provider needs the setting: a user could otherwise sign in through a provider without it. Local password sign-in stays possible for accounts that are allowed it; limit it with `local_login` (break-glass only).

## Other identity providers
Okta, Keycloak, ADFS and others receive the values as `acr_values`. Configure the provider so that the requested `acr` is issued only after its device check (for example an authentication policy that needs a managed device) and enter that `acr` value in WRM.

## Zero-trust proxy instead
Put WRM behind an access proxy that checks device posture before any request reaches WRM (for example Cloudflare Access with device posture rules, or another identity-aware proxy):
- set **access mode** to `proxy` in **Settings → Policies** and list the proxy's addresses in `WRM_TRUSTED_PROXIES`, so WRM accepts requests only from it;
- for Cloudflare Access also set `cf_access_team_domain` and `cf_access_aud`, so WRM verifies the `Cf-Access-Jwt-Assertion` on every request.

## Security posture
**Admin panel → Security** shows **Device trust at directory sign-in** while an OpenID Connect provider is enabled. It is OK when every enabled provider requires an authentication context or a trusted proxy is configured; otherwise it is a hint on Home and Business and a warning on Enterprise.
