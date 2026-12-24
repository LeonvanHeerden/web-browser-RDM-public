---
id: audit-siem
title: Audit log, recordings, SIEM and lockdown
section: Administration
order: 165
summary: Who did what and when, session recordings, file edits, export to a SIEM, security alerts and the emergency lockdown.
keywords: audit, log, history, who, recording, replay, session, file edit, transfer, siem, syslog, splunk, elastic, alert, lockdown, stop user, kill switch, integrity, hash chain, csv
ui: #modal-admin, #modal-replay, #modal-siem
open: admin:audit
admin: true
---
## Audit log
**Admin → Audit log:** sign-ins, account and policy changes, connections, shares, terminal sessions, file transfers and edits, AI actions, help AI questions. Filter by text, event, user and date; **CSV export**; **Verify integrity** checks the hash chain (entries cannot be changed or removed before the retention time), also whether entries are missing at the start or the end. A gap raises an alert.

While the database takes no entries, WRM keeps them in memory and stores them later, in order and with their own time. They are also in the program log at once (lines with `AUDIT`). An alert says when entries could not be stored.

## Sessions and recordings
**Admin → Sessions & recordings:** every terminal and desktop session, with replay. Users see their own in *Settings → Session history*. A session that WRM cannot record because the database does not answer does not open. When the recording file cannot be written (disk full, folder not writable), administrators get a security alert. At the levels Business and Enterprise the session does not open then, except for a break-glass administrator; at the level Home it goes on without a recording. When a recording fails in the middle, the alert comes and the session goes on. **Admin → File edits** shows every changed file with its diff.

## SIEM export and alerts
**Admin → Security → SIEM export:** syslog, HTTP (Splunk HEC, Elastic and others) with *Test*. A syslog server that asks for a client certificate shows an error until the right one is entered; no entry is lost meanwhile. An entry that Elasticsearch refuses for good is left out after five tries, so that the others go on; the audit log (`siem.entries_skipped`) and an alert name it, and it stays in the audit log of WRM. A syslog server may end the connection at a message that is too long for it (syslog-ng: `log-msg-size`, at least 16 KB is a good value); WRM then sends the entries again, fewer at a time, so some can arrive twice and only the long one is missing.

**Security alerts** notify administrators about failed sign-in waves, new administrators, lockdown and similar.

## When something is wrong
- **Stop user:** signs a person out everywhere, ends their terminals, transfers, tunnels and AI sessions, pauses their shares and disables the account.
- **Lockdown:** only break-glass administrators can sign in, AI stops and shares pause (`wrm -lockdown on` works from the server too). What to do next, and the list of every stored secret: *After an incident*.
- **AI kill switch:** *Admin → AI assistant*.
