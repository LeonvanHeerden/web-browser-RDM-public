---
id: ai-profiles
title: AI profili i odobrenja
section: AI
order: 112
summary: Svakom korisniku dodijelite jedan AI profil (AI promatrač, AI rookie, AI operater, AI god) umjesto upisivanja opsega i načina rada i pogledajte gdje se daje koje odobrenje.
keywords: ai profil, uloga, ai god, ai rookie, promatrač, operater, ovlasti, dopuštenja, opsezi, načini rada, odobri, odobrenje, elicitation, puni pristup, brisanje, find -delete, blokirano, pravila načina rada, ai profile, role, permissions, approval
ui: #ai-profiles, #mcp-my-profile
---
**AI profil** je jedan izbor koji određuje sve što AI smije za korisnika, u ugrađenom asistentu i u AI aplikacijama poput Claudea spojenima preko MCP-a. Administrator ga bira u *Admin → AI asistent → Potrošnja po korisniku → Profil*; **Zadani AI profil** vrijedi za sve koji nemaju vlastiti.

| Profil | Načini rada | Promjene | Brisanje | Puni pristup | Odobravanje u AI aplikaciji |
|---|---|---|---|---|---|
| **Po AI pravilima** | kako je postavljeno u pravilima | kako je postavljeno | kako je postavljeno | kako je postavljeno | kako je postavljeno |
| **AI promatrač** | samo čitanje | nikad | nikad | ne | da |
| **AI rookie** | samo čitanje, pitaj | svaka promjena uz odobrenje | nikad (naredbe za brisanje i brisanje u spremištima se odbijaju) | ne | da |
| **AI operater** | samo čitanje, pitaj, automatski | uz odobrenje ili automatski u granicama | uz odobrenje | ne | da |
| **AI god** | samo čitanje, pitaj, automatski | uz odobrenje | uz odobrenje | da, na AI vezama koje ga odaberu | da |

„Po AI pravilima” je zadano, pa nadogradnja ništa ne mijenja dok administrator ne odabere profil. Profil za tog korisnika zamjenjuje popise *Dopušteni načini rada*, *Dopušteni opsezi*, *Odobrenja u AI aplikaciji* i prekidač punog pristupa. **Pravila načina rada** (po oznaci, mapi, vezi ili hostu) i dalje sužavaju svaki profil, pa npr. oznaka `prod` može ostati samo za čitanje i za AI goda. Sigurnosna razina također ima prednost: na razini Business i Enterprise nijedan profil ne dobiva puni pristup, automatski način ni odobravanje u AI aplikaciji.

Kad administrator suzi profil korisnika, AI veze tog korisnika koje traže više nego što novi profil dopušta se opozivaju i aplikacija se ponovno spaja.

## Gdje se daju odobrenja
- **Obične promjene** (naredbe, uređivanje datoteka, prijenosi, brisanje datoteka uz odobrenje): u samoj AI aplikaciji kad profil to dopušta i aplikacija podržava MCP pitanja (elicitation), inače u WRM-u.
- **Razorne naredbe** (osnovna klasa poput `rm -rf /` ili `mkfs`, koju samo puni pristup može pretvoriti u odobrenje) i promjene dodataka: samo u WRM-u. AI pokaže poveznicu koja u WRM-u otvara upravo taj zahtjev s Odobri / Odbij, pa ga ne morate tražiti.
- Osnovnu razornu klasu (`rm -rf /`, `mkfs`, `dd` na disk …) ne pokreće nijedan profil. AI to zna i predloži ograničenu naredbu ili vas zamoli da je pokrenete sami.

## Brisanje datoteka izravno u /
Servis koji je napisao zalutale datoteke u `/` može se počistiti ograničenom naredbom poput `find / -maxdepth 1 -type f \( -name '*.m4s' -o -name '*_init.mp4' \) -delete` ili `rm -f /p1.m3u8 /p2.m3u8`. WRM oblik s `find` više ne odbija unaprijed: uvijek traži odobrenje (nikad automatski) kad naredba briše samo imenovane datoteke (`-type f`, izričiti `-name` uzorci, `-maxdepth 1`) u jednoj mapi koja nije sistemsko stablo poput `/etc`, `/usr` ili `/boot`. Rekurzivno brisanje `/` ili sistemskih mapa i dalje se odbija.

## Kvačice umjesto upisivanja
*Dopušteni načini rada*, *Dopušteni opsezi* i *Dopuštene vrste pružatelja* biraju se kvačicama s popisa, a **Pravila načina rada** dodaju se red po red (gdje, vrijednost, dopušteni načini) umjesto pisanja JSON-a.
