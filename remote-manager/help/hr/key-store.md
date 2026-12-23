---
id: key-store
title: Spremište ključeva i ključ za šifriranje
section: Administracija
order: 156
summary: Drži ključ za spremljene lozinke u HashiCorp Vaultu, Azure Key Vaultu ili AWS KMS-u umjesto na serveru i zamijeni ga jednom naredbom.
keywords: izgubljen ključ, novi ključ, new-encryption-key, ključ za šifriranje, spremište ključeva, zamjena ključa, rotacija, omotani ključ, šifriranje, encryption key, key store, kms, vault, transit, hashicorp, azure key vault, aws kms, envelope, wrapped key, keystore-wrap, rotate, rotation, rotate-encryption-key, ENCRYPTION_KEY, WRM_KEYSTORE, managed identity, approle
ui: #modal-admin
open: admin:security
admin: true
---
WRM šifrira spremljene lozinke, privatne ključeve i tokene jednim **podatkovnim ključem**. Taj je ključ obično datoteka na serveru (`remote_manager.db.key` ili `keys/wrm.key`) ili varijabla `ENCRYPTION_KEY`. Tko s diska ili iz backupa kopira bazu **i** ključ, može pročitati svaku tajnu.

Uz **spremište ključeva** na serveru je samo *omotana* (šifrirana) kopija podatkovnog ključa. WRM je pri pokretanju šalje spremištu i dobiva podatkovni ključ natrag, samo u memoriju. Spremište odlučuje tko to smije, bilježi svaku upotrebu i može odbiti u svakom trenutku.

**Administracija → Sigurnost** pokazuje gdje je ključ sada (**Ključ za spremljene tajne**). Otvoreni ključ na serveru je upozorenje na razini Enterprise.

## Što štiti, a što ne
- **Da:** ukradeni disk, sliku virtualnog računala, backup ili kopiju mape s podacima. Bez pristupa spremištu ključeva ne vrijede ništa.
- **Da:** svima možeš uzeti pristup tajnama tako da WRM-u oduzmeš pristup spremištu i zaustaviš WRM.
- **Ne:** WRM koji radi ima podatkovni ključ u memoriji. Tko upravlja serverom koji radi, ili njegovim računom u spremištu, i dalje može pročitati tajne. Spremište ključeva ne zamjenjuje ažuriranja, 2FA i popis dopuštenih adresa.
- **Ne:** kad spremište nije dostupno, WRM se **ne pokreće** (pokušava oko pola minute). WRM koji već radi nastavlja raditi.

**Nikad ne briši ključ u spremištu** (i ne daj da istekne) dok ga WRM koristi. Bez njega, i bez kopije otvorenog podatkovnog ključa izvan servera, spremljene tajne su izgubljene. Uključi zaštitu od brisanja.

## Premjesti instalaciju u spremište ključeva
1. Napravi ključ i pristup u spremištu (sljedeći odjeljci).
2. Dodaj varijable `WRM_KEYSTORE…` u okruženje WRM-a. Sistemski servis ima ih u `wrm.env` u svojoj mapi s podacima (`-install-service` ih tamo kopira iz okruženja u kojem radi); u Docker Composeu su pod `environment:`. Nema ih na stranici Postavke jer ih WRM treba prije nego što može pročitati postavke.
3. Omotaj ključ naredbom `wrm -keystore-wrap` (dolje). WRM pritom smije raditi. Naredba omota sadašnji ključ, za provjeru ga odmah odmota i upiše `encryption.key.wrapped` u mapu s podacima. Ako nešto ne uspije, ništa se ne mijenja.
4. Ponovno pokreni WRM. U logu piše `Encryption key for stored secrets: key store …`.
5. Kopiraj otvoreni ključ na sigurno mjesto **izvan ovog servera** (to je tvoj put natrag, a trebaju ga i stari backupi). Zatim ga obriši sa servera. WRM nikad ne briše ključeve; naredba, `wrm doctor` i stranica Sigurnost pokazuju što je ostalo. Ako koristiš `ENCRYPTION_KEY`, ukloni varijablu.
```
wrm -env-file /var/lib/wrm/wrm.env -keystore-wrap      # servis (kao root / administrator)
docker compose run --rm wrm -keystore-wrap             # Docker Compose
```

`wrm` je program koji si instalirao. Na Linuxu mu to ime možeš dati jednom naredbom: `sudo ln -sfn /putanja/do/wrm-pro-… /usr/local/bin/wrm`.

Na **novoj** instalaciji korak 3 možeš pokrenuti prije prvog pokretanja: ključ tada nastaje u memoriji i nikad nije na disku. U tom slučaju nema otvorene kopije; vidi *Vrati otvoreni ključ*.

Tajne se čitaju iz **datoteke** (`…_FILE`) ili iz varijable bez `_FILE`; datoteka ima prednost. Bolje su datoteke koje smije čitati samo račun WRM-a. WRM te vrijednosti ne upisuje u svoj log. Adresa mora biti `https://`, a certifikat se uvijek provjerava; za privatni CA postavi `WRM_KEYSTORE_CA_FILE` na njegovu PEM datoteku. `HTTPS_PROXY` se koristi kad je postavljen.

## HashiCorp Vault (transit)
Koristi *transit*: ključ nikad ne napušta Vault.
```
vault secrets enable transit
vault write -f transit/keys/wrm

vault policy write wrm-data-key - <<'POLICY'
path "transit/encrypt/wrm" { capabilities = ["update"] }
path "transit/decrypt/wrm" { capabilities = ["update"] }
POLICY

vault auth enable approle
vault write auth/approle/role/wrm token_policies=wrm-data-key token_ttl=5m token_max_ttl=10m \
    secret_id_bound_cidrs=192.0.2.10/32 token_bound_cidrs=192.0.2.10/32
vault read -field=role_id auth/approle/role/wrm/role-id
vault write -f -field=secret_id auth/approle/role/wrm/secret-id > /etc/wrm/vault-secret-id
```
`192.0.2.10` je adresa WRM servera. Daj samo `update`: uz `create` bi pogreška u imenu ključa napravila novi ključ.
```
WRM_KEYSTORE=vault-transit
WRM_KEYSTORE_URL=https://vault.example.com:8200
WRM_KEYSTORE_KEY=wrm
WRM_KEYSTORE_ROLE_ID=<role_id>
WRM_KEYSTORE_SECRET_ID_FILE=/etc/wrm/vault-secret-id
```
- Umjesto AppRolea može i token: `WRM_KEYSTORE_TOKEN_FILE` (na primjer datoteka koju obnavlja Vault Agent) ili `WRM_KEYSTORE_TOKEN`.
- `WRM_KEYSTORE_MOUNT` kad *transit* nije na putanji `transit`; `WRM_KEYSTORE_NAMESPACE` za Vault namespace.
- Upiši adresu samog Vaulta: WRM ne slijedi preusmjeravanja.

## Azure Key Vault
Koristi RSA ključ. `<principal>` je object ID upravljanog identiteta (managed identity) računala ili registrirane aplikacije.
```
az keyvault create --name <vault> --resource-group <group> --enable-rbac-authorization true --enable-purge-protection true
az keyvault key create --vault-name <vault> --name wrm --kty RSA --size 3072 --ops wrapKey unwrapKey
az role assignment create --assignee <principal> --role "Key Vault Crypto Service Encryption User" \
    --scope $(az keyvault show --name <vault> --query id -o tsv)
```
Ta uloga smije čitati javni dio ključeva, omotati i odmotati, ništa drugo. Daj WRM-u zaseban vault ili na kraj opsega (scope) dodaj `/keys/wrm`. U vaultu s *access policies* dopusti ovlasti za ključeve **Get**, **Wrap Key** i **Unwrap Key**.
```
WRM_KEYSTORE=azure-keyvault
WRM_KEYSTORE_URL=https://<vault>.vault.azure.net
WRM_KEYSTORE_KEY=wrm
```
- **Managed identity** (Azure VM, App Service, Container Apps): ništa drugo ne treba. `WRM_KEYSTORE_CLIENT_ID` bira user-assigned identitet.
- **Registrirana aplikacija** (WRM izvan Azurea): `WRM_KEYSTORE_TENANT_ID`, `WRM_KEYSTORE_CLIENT_ID` i `WRM_KEYSTORE_CLIENT_SECRET_FILE` (ili `WRM_KEYSTORE_CLIENT_SECRET`). Zapiši kad client secret istječe: s isteklim se WRM ne pokreće.
- `WRM_KEYSTORE_KEY=wrm/<verzija>` određuje verziju. Bez nje WRM omata najnovijom i pamti koja je to bila. Stare verzije ostavi uključene dok ponovno ne pokreneš `-keystore-wrap`.
- Nacionalni oblaci: postavi `WRM_KEYSTORE_AUTHORITY` (na primjer `https://login.microsoftonline.us`).

## AWS KMS
Koristi simetrični ključ (zadano).
```
aws kms create-key --description "WRM data key"
aws kms create-alias --alias-name alias/wrm --target-key-id <key-id>
aws kms enable-key-rotation --key-id <key-id>
```
Politika za ulogu ili korisnika WRM-a. `Resource` mora biti ARN ključa, a ne aliasa:
```
{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect": "Allow",
    "Action": ["kms:Encrypt", "kms:Decrypt"],
    "Resource": "arn:aws:kms:eu-central-1:111122223333:key/<key-id>",
    "Condition": {"StringEquals": {"kms:EncryptionContext:wrm": "data-key"}}
  }]
}
```
```
WRM_KEYSTORE=aws-kms
WRM_KEYSTORE_KEY=arn:aws:kms:eu-central-1:111122223333:key/<key-id>
```
- `WRM_KEYSTORE_KEY` može biti i ID ključa ili `alias/wrm`; tada postavi `WRM_KEYSTORE_REGION`.
- Vjerodajnice, prva koja se nađe: `AWS_ACCESS_KEY_ID` + `AWS_SECRET_ACCESS_KEY` (+ `AWS_SESSION_TOKEN`); datoteka u `AWS_SHARED_CREDENTIALS_FILE` (profil `AWS_PROFILE`); uloga ECS taska ili EKS Pod Identity; uloga EC2 instance (IMDSv2). Najbolja je uloga: tada nijedna tajna nije spremljena.
- WRM u kontejneru na EC2 dolazi do uloge instance samo kad je *hop limit* metadata servisa 2.
- `WRM_KEYSTORE_URL` za privatni (VPC) endpoint. EKS *IRSA* (web identity) nije podržan; koristi Pod Identity.

## Zamijeni podatkovni ključ (rotacija)
Rotacija pravi **novi** podatkovni ključ i njime šifrira svaku spremljenu tajnu. Napravi je nakon curenja ključa ili nezaštićenog backupa, kad ode administrator s pristupom ključu ili po rasporedu. Radi sa spremištem ključeva i bez njega. **WRM mora biti zaustavljen**; naredba odbija raditi dok WRM koristi bazu i još jednu minutu nakon rušenja.
```
systemctl stop wrm
wrm -env-file /var/lib/wrm/wrm.env -rotate-encryption-key
systemctl start wrm

docker compose stop wrm
docker compose run --rm wrm -rotate-encryption-key
docker compose up -d
```
- Novi ključ zamjenjuje datoteku ključa (ili omotanu datoteku). Prethodni ostaje pokraj nje kao `….old-<id>`; trebaju ga samo backupi od prije rotacije. Premjesti ga sa servera.
- Uz `ENCRYPTION_KEY` novi ključ ide u datoteku u mapi s podacima jer WRM ne može promijeniti vlastito okruženje. Nakon toga ukloni varijablu.
- **Prekinuto** (nestanak struje, ubijen proces)? Pokreni WRM ili ponovi naredbu. Novi je ključ na disku prije promjene baze, a baza se mijenja cijela ili nikako; WRM sam utvrdi koji je od dva ključa pravi.
- Revizijski zapis ostaje provjerljiv: zapisi od prije rotacije provjeravaju se ključem svojeg vremena, a taj se ključ prihvaća samo za njih.
- Vrijednosti koje ne otvara ni stari ključ naredba navede i ostavi kakve jesu.
- **Više WRM poslužitelja:** zaustavi ih sve, naredbu pokreni na jednom i prije pokretanja ostalih na njih kopiraj novu datoteku ključa (ili omotanu datoteku).
- Nakon toga napravi novi backup. Backup od prije rotacije treba svoj stari ključ.

Procurjeli podatkovni ključ znači i procurjele lozinke za svakoga tko ima kopiju baze. **Rotacija ih ne poništava:** promijeni lozinke i ključeve i na serverima.

**Nova verzija ključa u spremištu** (na primjer godišnja rotacija u KMS-u) ne mijenja podatkovni ključ. Još jednom pokreni `wrm -keystore-wrap` da ga omotaš najnovijom verzijom.

## Vrati otvoreni ključ
Prije izlaska iz spremišta ključeva ili zatvaranja tog računa odmotaj ključ i spremi 64 znaka u datoteku koju imenuje `ENCRYPTION_KEY_FILE`. Vrijednost je `ciphertext` u `encryption.key.wrapped`.
```
vault write -field=plaintext transit/decrypt/wrm ciphertext=vault:v1:… | base64 -d | xxd -p -c 64

base64 -d <<< '<ciphertext>' > wrapped.bin
aws kms decrypt --ciphertext-blob fileb://wrapped.bin --encryption-context wrm=data-key --query Plaintext --output text | base64 -d | xxd -p -c 64
```
Za Azure koristi REST operaciju *unwrapkey* s `RSA-OAEP-256`. Zatim ukloni varijable `WRM_KEYSTORE…` i ponovno pokreni WRM.

## Ako je server kompromitiran
1. Oduzmi WRM-u pristup u spremištu (isključi ulogu, AppRole ili identitet) i zaustavi WRM. WRM koji radi ima ključ dok se ne ugasi.
2. Pročitaj log spremišta: svaka upotreba ključa izvan pokretanja WRM-a traži objašnjenje.
3. Podigni čisti server, daj mu novi pristup, rotiraj podatkovni ključ i promijeni lozinke koje je WRM spremao. Svi koraci su u članku *Nakon incidenta*.

## Kad se WRM ne pokreće
Log i `wrm doctor` navode razlog, nikad tajne.
- **no wrapped key**: `-keystore-wrap` nije pokrenut s ovom mapom podataka ili `WRM_KEYSTORE_WRAPPED_FILE` pokazuje drugamo.
- **WRM_KEYSTORE is not set**: omotani ključ postoji, ali u ovom okruženju nema varijabli. WRM tada ne pravi novi ključ jer s njim ne bi mogao pročitati spremljene tajne.
- **permission denied**, **HTTP 403**: politika ili vjerodajnice. **certificate**: `WRM_KEYSTORE_CA_FILE`.
- **is not the key this database is encrypted with**: baza i ključ su iz različitih vremena, najčešće nakon vraćanja backupa. Upotrijebi ključ koji pripada tom backupu.
- **the key … was not found**: datoteka ključa ne postoji ili je prazna. Poruka navodi koja. Stavi onamo svoju kopiju; mora pripadati računu pod kojim WRM radi. Za bazu u kojoj već ima šifriranih vrijednosti WRM nikad ne pravi novi ključ, i nikad ne prepisuje datoteku ključa.
- **permission denied** za datoteku ključa: kopirana je kao root. Daj je računu servisa.

**Ključ je zauvijek izgubljen?** Dok je WRM zaustavljen, pokreni `wrm -env-file /var/lib/wrm/wrm.env -new-encryption-key`. WRM nastavlja s novim ključem (ili s onim koji navodi `ENCRYPTION_KEY` ili `ENCRYPTION_KEY_FILE`) i ispiše što je izgubljeno: svaka spremljena lozinka, privatni ključ, token i 2FA tajna. Upiši ih ponovno; administratora pušta unutra `wrm -reset-password KORISNIK -reset-2fa`. Provjera revizijskog zapisa od tog trenutka javlja grešku, jer su stariji zapisi potpisani izgubljenim ključem.

Uz postavljeno spremište ključeva ne pokreći WRM stariji od ove mogućnosti: ne poznaje te varijable i napravio bi novi ključ.
