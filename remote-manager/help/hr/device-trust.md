---
id: device-trust
title: Povjerenje u uređaje (samo upravljani uređaji)
section: Administracija
order: 162
summary: Neka se u WRM prijavljuju samo upravljani, usklađeni uređaji, preko uvjetnog pristupa (Conditional Access) i konteksta autentifikacije u Microsoft Entri ili preko zero-trust proxyja s pravilima o stanju uređaja.
keywords: povjerenje u uređaje, usklađen uređaj, upravljani uređaj, uvjetni pristup, kontekst autentifikacije, device trust, compliant device, managed device, conditional access, authentication context, acrs, acr, claims, entra, azure ad, intune, zero trust, device posture, cloudflare access, trusted proxies, byod
ui: #modal-sso
open: admin:sso
admin: true
---
WRM sam ne pregledava uređaje. **Pružatelj identiteta** (ili **zero-trust proxy** ispred WRM-a) odlučuje je li uređaj pouzdan, a WRM odbija prijave koje nisu prošle tu odluku.

## Kako WRM to traži
U **Administracija → Prijava preko direktorija** pružatelj s uključenim **Traži MFA koji potvrđuje provider** i vrijednostima u polju ispod (npr. `c1`) čini da WRM:
- traži te vrijednosti pri svakoj prijavi: za Microsoft Entra ID kao **kontekst autentifikacije** u `claims` zahtjevu (`acrs`, obavezno), za druge pružatelje kao `acr_values`;
- odbije ID token koji ne pokazuje ni drugi faktor (`amr`) ni jednu od vrijednosti (`acr` ili `acrs`).

**Prihvati samo ove vrijednosti** čini provjeru strogom: jedna od vrijednosti mora biti u tokenu, a sam drugi faktor nije dovoljan. **Povjerenje u uređaje treba tu opciju.** Zahtjev ide kroz korisnikov preglednik, pa bi netko mogao izbaciti vrijednosti iz njega i prijaviti se s bilo kojeg uređaja. Ako pružatelj tada u tokenu javi drugi faktor, WRM bi ga bez ove opcije prihvatio. (Microsoft Entra v2.0 tokeni ga obično ne javljaju, ali ne oslanjaj se na to.)

Entra dodaje kontekst autentifikacije u token tek kad je zadovoljeno pravilo uvjetnog pristupa za taj kontekst. Pravilo koje traži **usklađen uređaj** zato ograničava prijavu u WRM na upravljane uređaje.

## Microsoft Entra: korak po korak
Potrebni su Entra ID P1 (Conditional Access) i uređaji kojima upravlja Intune s pravilom usklađenosti.
1. **Entra admin centar → Entra ID → Conditional Access → Authentication context → New authentication context.** Daj mu ime (npr. "Upravljani uređaj za WRM"), označi **Publish to apps**, zapamti njegov ID (`c1` do `c99`) i spremi.
2. **Conditional Access → Policies → New policy.**
   - *Users:* korisnici ili grupe koji koriste WRM. Izuzmi račune za hitni pristup (break-glass).
   - *Target resources:* pod *Select what this policy applies to* odaberi **Authentication context**, zatim kontekst koji si napravio.
   - *Grant:* **Grant access** uz **Require device to be marked as compliant** (po želji i **Require multifactor authentication**, uz **Require all the selected controls**).
   - Počni u načinu **Report-only**, provjeri zapise prijava, zatim uključi pravilo (**On**).
3. U WRM-u uredi Entra pružatelja: označi **Traži MFA koji potvrđuje provider**, upiši `c1` i označi **Prihvati samo ove vrijednosti**. Od više konteksta (odvojenih zarezom) dovoljan je jedan. Spremi i pokreni **Testiraj vezu**.
4. Prijavi se s upravljanog i s neupravljanog uređaja: neupravljani zaustavlja Entra, ili ga WRM odbija ako token nema `c1`.

Savjeti:
- Preglednik mora Entri predati identitet uređaja: Microsoft Edge prijavljen poslovnim profilom ili Chrome s Microsoftovim proširenjem za jedinstvenu prijavu na Windowsima te Company Portal na macOS-u.
- Radi i pravilo uvjetnog pristupa koje izravno cilja registraciju WRM aplikacije, i ne može se preskočiti iz preglednika. Kontekst autentifikacije dodaje provjeru u samom WRM-u. Možeš koristiti oboje.
- Ponovna autentifikacija (step-up) u WRM-u ponovno traži isti kontekst.
- Postavka treba na svakom uključenom pružatelju: inače bi se korisnik mogao prijaviti preko pružatelja bez nje. WRM lozinke i LDAP lozinke zaobilaze pružatelja i rade s bilo kojeg uređaja: postavi **Prijava lozinkom** (`local_login`) na **Samo break-glass administratori**, a LDAP korisnike stavi iza zero-trust proxyja.

## Drugi pružatelji identiteta
Okta, Keycloak, ADFS i drugi dobivaju vrijednosti kao `acr_values`. Podesi pružatelja tako da traženi `acr` izdaje tek nakon provjere uređaja (npr. pravilo autentifikacije koje traži upravljani uređaj) i upiši tu `acr` vrijednost u WRM.

## Umjesto toga zero-trust proxy
Stavi WRM iza pristupnog proxyja koji provjerava stanje uređaja prije nego što ijedan zahtjev stigne do WRM-a (npr. Cloudflare Access s pravilima o stanju uređaja ili drugi proxy svjestan identiteta):
- postavi **način pristupa** na `proxy` u **Administracija → Sigurnosna pravila** i navedi adrese proxyja u `WRM_TRUSTED_PROXIES`, tako da WRM prihvaća zahtjeve samo od njega;
- za Cloudflare Access postavi i `cf_access_team_domain` i `cf_access_aud`, tako da WRM na svakom zahtjevu provjerava `Cf-Access-Jwt-Assertion`.

## Stanje sigurnosti
**Administracija → Sigurnost** prikazuje **Povjerenje u uređaje pri prijavi preko direktorija** na razinama Business i Enterprise, a na razini Home dok je uključen neki direktorij. Stavka je u redu u dva slučaja:
- svaki uključeni pružatelj ima uključeno **Prihvati samo ove vrijednosti**, prijava lozinkom ograničena je na break-glass administratore i nijedan LDAP direktorij nije uključen;
- način pristupa je `proxy` s popisom pouzdanih proxyja. WRM ne vidi provjerava li taj proxy uređaje, pa to provjeri na njemu.

Inače je savjet na razini Home i Business te upozorenje na razini Enterprise. *Prijava preko pružatelja je pokrivena, ali WRM i LDAP lozinke rade s bilo kojeg uređaja* znači da su pružatelji ispravno postavljeni i da preostaju samo lozinke.
