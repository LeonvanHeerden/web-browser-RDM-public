---
id: directory-sign-in
title: Prijava preko imenika (Entra ID, AD, LDAP, SCIM)
section: Administracija
order: 160
summary: Neka se ljudi prijavljuju s Microsoft Entra ID, Okta, Google ili bilo kojim OpenID Connect pružateljem, ili LDAP/Active Directoryjem, i dodjeljujte račune preko SCIM-a.
keywords: sso, jedinstvena prijava, oidc, openid, entra, azure ad, active directory, ad, ldap, adfs, okta, keycloak, google workspace, scim, grupe, domena, dodjela računa, single sign-on, groups, domain, provisioning
ui: #modal-sso, #modal-ldap, #modal-scim, #modal-sso-test
open: admin:sso
admin: true
---
**Administracija → Prijava preko imenika**.

## OpenID Connect (Entra ID, ADFS, Okta, Keycloak, Google)
1. **Dodajte pružatelja** i odaberite vrstu; uređivač kaže gdje tamo napraviti klijenta.
2. Registrirajte prikazanu **adresu za preusmjeravanje** (`https://<WRM>/api/auth/oidc/callback`).
3. Upišite issuer, client ID i tajnu; **Testiraj vezu** provjerava svaki korak.
4. **Pravila** povezuju claim (`roles`, `groups`, `hd`…) s WRM ulogom i timovima. Bez pravila se mogu prijaviti samo povezani računi.

### Potvrda osjetljivih radnji
Prije osjetljive radnje (npr. prikaza spremljene lozinke) korisnik bez WRM lozinke ponovno se prijavljuje u imenik. WRM to prihvaća samo kad token kaže kad se korisnik prijavio: to je claim `auth_time`. *Probna prijava* pokazuje šalje li ga vaš pružatelj.

**Microsoft Entra ID šalje ga samo ako ga uključite:** u Entra admin centru otvorite **App registrations → vaša aplikacija → Token configuration → Add optional claim → ID → auth_time → Add**. Zatim ponovite *Probnu prijavu*.

Ako pružatelj ne može slati taj claim, za njega uključite **Prihvati potvrdu bez vremena prijave**. WRM tada ne može znati je li se korisnik ponovno prijavio, pa potvrditi može svatko tko sjedi za otvorenim preglednikom. Prekidač je uključen za pružatelje dodane prije WRM-a 14.54, da nitko ne ostane bez pristupa: uključite claim, provjerite ga pa isključite prekidač. **Administracija → Sigurnost** pokazuje što je još otvoreno.

## LDAP / Active Directory
**Dodaj imenik:** vrsta (Active Directory ili drugi LDAP), `ldaps://` server (ili `ldap://` sa StartTLS-om), servisni račun koji smije čitati korisnike i grupe, baza korisnika i grupa te pravila od grupa do uloga. Kad je zadana baza grupa, broje se samo grupe ispod nje; u Active Directoryju broji se i primarna grupa (*Domain Users*). *Testiraj* prijavljuje korisnika po vašem izboru. Postojeći račun može se povezati s imenikom (**Postavke → Sigurnost**); WRM to odbija kad bi pravila računu oduzela pristup ili ulogu administratora. `wrm -reset-password KORISNIK` na serveru uklanja povezanost, pa nova lozinka radi. Imenik koji ne odgovara ne broji se kao pogrešna lozinka: WRM to kaže i pita ostale imenike. Razlozi kao što je istekla lozinka prikazuju se samo onome tko je upisao ispravnu.

## SCIM
Entra ID ili Okta mogu automatski stvarati, mijenjati i onemogućavati WRM račune: **SCIM → Dodaj klijenta za provisioning**, odaberite pružatelja kod kojeg se ti ljudi prijavljuju, pa adresu i token dajte imeniku. Prva prijava kod tog pružatelja povezuje račun; kod drugoga je WRM odbija umjesto da napravi drugi račun. Kad prijeđete na drugog pružatelja, odaberite ga ovdje.

Korisnici iz imenika se ne mogu prijaviti lokalnom lozinkom osim ako to dopustite; break-glass administrator uvijek može.
