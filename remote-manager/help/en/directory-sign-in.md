---
id: directory-sign-in
title: Directory sign-in (Entra ID, AD, LDAP, SCIM)
section: Administration
order: 160
summary: Let people sign in with Microsoft Entra ID, Okta, Google or any OpenID Connect provider, or LDAP/Active Directory, and provision with SCIM.
keywords: sso, single sign-on, oidc, openid, entra, azure ad, active directory, ad, ldap, adfs, okta, keycloak, google workspace, scim, groups, domain, provisioning
ui: #modal-sso, #modal-ldap, #modal-scim, #modal-sso-test
open: admin:sso
admin: true
---
**Admin panel → Directory sign-in**.

## OpenID Connect (Entra ID, ADFS, Okta, Keycloak, Google)
1. **Add a provider** and choose its kind; the editor says where to create the client there.
2. Register the **redirect address** shown (`https://<WRM>/api/auth/oidc/callback`).
3. Enter the issuer, client ID and secret; **Test connection** checks every step.
4. **Rules** map a claim (`roles`, `groups`, `hd`…) to a WRM role and teams. Without rules only linked accounts may sign in.

### Confirming sensitive actions
Before a sensitive action (for example showing a saved password) a user without a WRM password signs in to the directory again. WRM accepts that only when the token says when the user signed in: the `auth_time` claim. *Test sign-in* shows whether your provider sends it.

**Microsoft Entra ID sends it only when you turn it on:** in the Entra admin center open **App registrations → your application → Token configuration → Add optional claim → ID → auth_time → Add**. Then run *Test sign-in* again.

If the provider cannot send the claim, turn on **Accept a confirmation without a sign-in time** for it. WRM then cannot tell whether the user signed in again, so whoever sits at an open browser can confirm. The switch is on for providers added before WRM 14.54, so that nobody is locked out: turn the claim on, check it, then turn the switch off. **Admin panel → Security** lists what is still open.

## LDAP / Active Directory
**Add directory:** kind (Active Directory or other LDAP), `ldaps://` server (or `ldap://` with StartTLS), a service account that may read users and groups, the user and group base, and rules from groups to roles. With a group base only the groups under it count; in Active Directory the primary group (*Domain Users*) counts too. *Test* signs in a user of your choice. An existing account can be linked to the directory (**Settings → Security**); WRM refuses that when the rules would shut the account out or take its administrator role. `wrm -reset-password USER` on the server removes the link, so the new password works. A directory that does not answer is not a wrong password: WRM says so and asks the other directories. Reasons such as an expired password are shown only to somebody who typed the right one.

## SCIM
Entra ID or Okta can create, change and disable WRM accounts automatically: **SCIM → Add provisioning client**, pick the sign-in provider its people use, then give the address and token to the directory. The first sign-in at that provider links the account; at another one WRM refuses it instead of making a second account. When you change to another provider, choose the new one here.

Directory users cannot sign in with a local password unless you allow it; the break-glass administrator always can.
