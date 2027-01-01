---
id: keys-credentials
title: SSH ključevi, vjerodajnice i Bitwarden
section: Pristup
order: 50
summary: Generirajte i rasporedite SSH ključeve, dijelite prijave bez otkrivanja, rotirajte lozinke, koristite certifikate i Bitwarden.
keywords: ključ, ssh ključ, ed25519, rsa, rasporedi ključ, ssh-copy-id, vjerodajnica, lozinka, trezor, dijeli prijavu, rotacija, tko ima pristup, certifikat, opkssh, bitwarden, passphrase, ppk, key, credential, password, vault, rotate, certificate
ui: #modal-vault, #modal-keynew, #modal-keydeploy, #modal-cred, #modal-rotate, #modal-authkeys, #btn-vault
open: vault
---
**🔑 Ključevi** u gornjoj traci otvara trezor. Sve u njemu je šifrirano spremljeno na WRM serveru i nikad se ne šalje natrag u preglednik.

## SSH ključevi
1. **Generiraj ključ** (preporuka ED25519) ili **Uvezi ključ** (OpenSSH ili PEM; passphrase se traži jednom). PuTTY `.ppk`: najprije ga u PuTTYgenu izvezite kao OpenSSH ključ.
2. **Rasporedi**: odaberite veze i WRM dodaje javni ključ u njihov `authorized_keys` (kao `ssh-copy-id`), i kroz jump hostove.
3. U vezi odaberite **Prijava: ključ iz spremišta ključeva**.
4. **Tko ima pristup** na SSH vezi navodi ključeve u njezinom `authorized_keys` i koji su od njih vaši.

## Vjerodajnice
Vjerodajnica je jedna prijava (korisnik + lozinka ili ključ) koju koristi više veza, npr. `root@dc1`. Promijenite je jednom i sve veze koriste novu.
- **Podijelite** je s kolegama: mogu je koristiti, ali je nikad ne vide.
- **Samo za hostove** (`*.dc1.example.com`, `10.0.0.0/8`, po želji s portom: `bastion.example.com:22`) sprječava slanje dijeljene lozinke na tuđi server. Osobama s kojima je dijelite popisu moraju odgovarati i svaki jump host, proxy i RD Gateway na putu. Vaši i administratorovi proxyji uvijek su dopušteni.
- **Spremljena lozinka ostaje uz svoju adresu.** Kad vezi, proxyju ili BMC-u sa spremljenom lozinkom date drugu adresu, port ili put, ili promijenite popis hostova, WRM traži potvrdu vašom lozinkom (ili ponovni upis spremljene lozinke). Potvrda je potrebna i kad spremljenu vjerodajnicu podijelite s još nekim. Promjena samo imena ili oznaka nikad ne pita, kao ni vjerodajnica čiji popis hostova sadrži novu adresu i sve na putu do nje. Potvrdu (kad je uključen step-up) traži i Git instalacija koja lozinku iz trezora upisuje u datoteku na serveru, jer se ondje može pročitati.
- **Rotacija:** *Provjeri* se prijavljuje svugdje bez ikakve promjene; *Rotiraj* postavlja novu lozinku na svim njezinim SSH serverima i vraća staru ako jedan ne uspije. Nova lozinka je u trezoru prije nego što je dobije prvi server. Ako se WRM zaustavi ili server usred toga postane nedostupan, vjerodajnica ima oznaku *rotacija nedovršena*: otvorite *Prikaži*, provjerite koja lozinka radi na navedenom serveru i spremite je kroz *Uredi*.

## Certifikati i Bitwarden
- OpenSSH korisnički certifikat (i iz `opkssh login`) može se spremiti uz ključ: **📜 Certifikat**.
- **WRM SSH CA:** administrator može izraditi CA u **Administracija → SSH CA** i odabrati **WRM SSH certifikat (WRM CA)** kao prijavu veze; WRM tada potpisuje kratkotrajni certifikat za ključ koji postoji samo u memoriji u trenutku spajanja (vidi članak pomoći *SSH certifikacijsko tijelo (WRM CA)*).
- **Bitwarden:** prijavite se u svoj trezor u **Ključevi → Bitwarden**, otključajte ga i u vezi odaberite *Bitwarden SSH ključ*; ključ se dohvaća na serveru samo pri prijavi. Native buildovi pripreme službeni runtime (pinani Node.js i Bitwarden CLI) kad administrator otvori karticu i klikne **Pripremi runtime**; nije potreban terminal ni ručna instalacija, a ništa se ne preuzima prije tog klika. Uz auth aplikaciju upiši njezin trenutni 6-znamenkasti kod u **Kod za dvostruku prijavu** (ostavi prazno ako dvostruka prijava nije uključena); neobavezni osobni API ključ je u sklopljenom odjeljku. Greške (potreban kod, pogrešna lozinka, API ključ, certifikat poslužitelja ili mreža) prikazuju se unutar panela. Docker već sadrži CLI, a `WRM_BITWARDEN_CLI` ili sistemski `bw` i dalje imaju prednost. Nakon nadogradnje WRM-a pripremljeni runtime i dalje radi; **Pripremi ponovno** ga osvježava.
