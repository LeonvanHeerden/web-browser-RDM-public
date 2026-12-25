---
id: sharing
title: Dijeljenje i suradnja
section: Pristup
order: 65
summary: Dijelite veze ili mape s ulogama i poveznicama, radite zajedno u sobi uživo s chatom, glasom i dijeljenim terminalima.
keywords: dijeli, dijeljenje, poveznica, link, gost, uloga, promatrač, čitatelj, operater, moderator, suradnja, soba, chat, glas, poziv, ljudi, digni ruku, zajedno, share, guest, role, observer, viewer, operator, collaboration, room, voice, share listener, osobno, https
ui: #modal-share, #modal-manage-shares, #collab-bar, #btn-shares
open: shares
---
Primatelji koriste dijeljene veze **s vašom spremljenom prijavom, a da je nikad ne vide**.

## Dijeljenje
1. Desni klik na vezu → **🤝 Podijeli** (mapa → *Podijeli mapu*, ili označite više njih i koristite 🤝).
2. Označite veze i mape u stablu; ▶ otvara mapu. Mapa uključuje i podmape te veze dodane kasnije.
3. Odaberite tko smije otvoriti poveznicu: odabrani WRM korisnici ili timovi, ili bilo tko s poveznicom (gosti), s neobaveznom lozinkom i istekom.
4. Odaberite **ulogu**: *Promatrač* (gleda), *Čitatelj* (čita datoteke), *Operater* (terminali i datoteke), *Moderator* (upravlja i sobom).
5. Napravite, pa kopirajte poveznicu. **🤝 Dijeljenja** u izborniku pod vašim imenom prikazuje vaša dijeljenja: možete ih pauzirati, urediti, obrisati i vidjeti tko ih je koristio.

Kad pauzirate ili obrišete dijeljenje, uklonite osobu ili joj smanjite ulogu, sve što kroz njega ima otvoreno odmah završava: terminali, radne površine, prijenosi, tuneli i AI sesije. Kad dijeljenje istekne, završava u roku od pola minute. Dok je vaš račun onemogućen, vaša su dijeljenja pauzirana za sve.

## Share listener na osobnom računalu
Osobna instalacija drži glavno WRM sučelje na localhostu. Dijalog dijeljenja tada nudi **Uključi share listener** (`share_listen_addr`, npr. `0.0.0.0:8443`). Share listener uvijek koristi HTTPS (konfigurirani certifikat ili samopotpisani) i poslužuje samo stranicu dijeljenja, prijavu gosta, share WebSockete, share rute za datoteke i statičke datoteke koje trebaju; svaka druga putanja vraća 404, a kolačić administratora ondje ne daje ništa osim samog dijeljenja. Poveznice dijeljenja tada koriste adresu tog listenera. Nakon promjene adrese ponovno pokreni WRM. Iza tunela ili pristupnog proxyja listener slijedi način pristupa poslužitelju (vidi *Razine sigurnosti i stanje*).

## Soba uživo
Svi koji otvore istu poveznicu ulaze u njezinu sobu: traka na vrhu pokazuje tko je online. **💬 Chat** (s poviješću i datotekama), **🎙 Uđi u glasovni razgovor** (push-to-talk, suzbijanje šuma), **📡 podijeli terminal** da ga drugi gledaju i *zatraži kontrolu* da netko drugi tipka. Moderatori mogu utišati, ukloniti ili zabraniti. Koga moderator utiša, ostaje utišan i nakon ponovnog ulaska, dok mu moderator opet ne dopusti govoriti.

Mape dijeljenja u odjeljku **Podijeljeno sa mnom** na početku su zatvorene i imaju ikone i boje vlasnika. 🔀 uz vezu znači da ima tunele koje smijete koristiti; klik prikazuje tunele te veze.

## Dopustite timu uređivanje
U dijeljenju *Timsko upravljanje* ima tri prekidača za prijavljene operatere: dodavanje i uređivanje veza i mapa, pokretanje i zaustavljanje tunela te dodavanje i uređivanje tunela. Tada desnim klikom na dijeljenu vezu → *Uredi vezu…* dobiju isti dijalog kao vi.

- Nikad ne vide vaše spremljene prijave i ne mogu birati vaše ključeve ni vjerodajnice. Mogu upisati lozinku ili zalijepiti privatni ključ, što zamjenjuje prijavu za sve u dijeljenju.
- Za jump host mogu odabrati samo drugu vezu iz istog dijeljenja. Proxy, nadzor, upravljanje izvan mreže (BMC) i postavke udaljene radne površine ostaju vama.
- Ako član promijeni host, protokol ili put do poslužitelja, a ne upiše prijavu, spremljena prijava se briše da nikad ne stigne do drugog poslužitelja. Uz drugi jump host ostaje samo ako WRM poznaje ključ (host key) tog poslužitelja.

Terminal otvoren kroz dijeljenje nikad ne pokreće snippete za automatsko pokretanje ni početnu mapu, ni vaše ni članove vlastite.

Sve što ljudi rade kroz dijeljenje nalazi se u revizijskom zapisu vlasnika i administratora.
