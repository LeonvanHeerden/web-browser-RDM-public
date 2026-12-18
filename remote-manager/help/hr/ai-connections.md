---
id: ai-connections
title: AI aplikacije preko MCP-a
section: AI
order: 110
summary: Neka Claude, ChatGPT, Claude Code, Codex, Cursor i druge MCP aplikacije rade na vašim serverima kroz WRM, uz vaše odobrenje.
keywords: mcp, model context protocol, claude desktop, claude.ai, chatgpt, claude code, cursor, gemini cli, opencode, codex, konektor, token, oauth, ai veza, plugin, mcpb, most, odobri, connector, ai connection, bridge, approve
ui: #st-mcp, #mcp-pane, #btn-mcp
open: mcp_setup
---
WRM je MCP server. AI aplikacija na vašem računalu može otvoriti WRM sesiju na server koji ste dopustili i raditi na njemu po istim pravilima kao ugrađeni asistent. Model radi u aplikaciji; WRM za to nikad ne treba ključ pružatelja.

## Spajanje aplikacije
1. Administrator uključuje **AI veze** (*✦ AI → 🧭 Postavi AI* ili *Admin → AI veze*).
2. **Postavke → AI veze → Spoji AI aplikaciju** i odaberite aplikaciju:
   - **Claude Desktop:** preuzmite WRM proširenje (`.mcpb`) i otvorite ga.
   - **claude.ai / ChatGPT:** dodajte WRM-ovu MCP adresu kao konektor (za njih WRM mora biti dostupan s interneta).
   - **Claude Code, Codex, Gemini CLI, Cursor, OpenCode:** kopirajte prikazanu naredbu ili konfiguracijsku datoteku.
   - **Sve AI aplikacije odjednom:** jedna skripta za Windows ili Linux/macOS postavlja svaku pronađenu aplikaciju.
3. Odaberite **servere**, **način** (samo čitanje, pitaj, automatski) i koliko dugo pristup traje. Aplikacija se prijavljuje OAuthom ili osobnim tokenom. Nove veze počinju s opsezima samo za čitanje (`read_logs`, `run_readonly`); opsezi za pisanje, uređivanje, prijenos, pohranu i addone biraju se posebno kad ih administrator dopusti. Jedna AI veza može imati do 1000 servera (administrator to mijenja postavkom **Poslužitelja po AI vezi**).

## Dok radi
**🤖 AI spojen** u gornjoj traci pokazuje sesije uživo; pregled uživo pokazuje svaki korak. Promjene čekaju vaše odobrenje u WRM-u (ili, za obične naredbe, u aplikaciji kad ona može pitati i administrator je to omogućio). Destruktivne naredbe i promjene addona uvijek se odobravaju samo u WRM-u; AI pokaže poveznicu koja otvara upravo taj zahtjev. Što AI smije i gdje odobravate određuje vaš **AI profil** (vidi *AI profili i odobrenja*). Vezu opozovete jednim klikom; administratori ih sve vide u *Admin → AI veze*.

## Ako aplikacija traži ponovno spajanje
WRM dodatak i proširenje čuvaju prijavu cijelo odobreno vrijeme. Kad WRM ne odgovara dok se aplikacija pokreće (WRM se ponovno pokreće, računalo se upravo probudilo), i dalje nude WRM alate i spajaju se pri sljedećem pozivu, pa se ne morate ponovno prijavljivati. Most zapisuje što se dogodilo u MCP zapisnik aplikacije (retci koji počinju s `wrm-mcp-bridge:`).

## Pomoć u vašoj AI aplikaciji
Svaka AI aplikacija spojena na WRM dobiva i alat **wrm_help**: pitajte je *kako dodati jump host u WRM-u?* i ona čita ovu pomoć.
