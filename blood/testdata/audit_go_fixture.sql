-- Fixture: the audit_log of a WRM database as the Go binary (remote-manager/, v14.63.4)
-- wrote it, with the signed mark that the same write path keeps in app_settings.
--
-- Scenario (invented names only): demo-admin registers as the first administrator, a
-- sign-in with a wrong password, a sign-in as an unknown user whose name has < > & in it,
-- a successful sign-in, demo-admin creates demo-user, a wrong-password sign-in for
-- demo-user, an administrator settings change, the chain check through the API, a sign-out.
-- Client address: 127.0.0.1 (loopback).
--
-- Data key: the 32 bytes of the test key wrm-audit-fixture-key-only-test1, given to the
-- Go binary as ENCRYPTION_KEY. It protects nothing: it is a test value, not a secret.
-- The chain key is SHA-256(data key || "wrm-audit-chain"), as auditChainKeyOf in audit.go.
--
-- Loaded by blood/audit_go_fixture.blood. Keep the rows exactly as Go wrote them: every hash
-- covers the bytes of the row.

CREATE TABLE audit_log (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		ts TEXT NOT NULL,
		user_id INTEGER DEFAULT NULL,
		username TEXT NOT NULL DEFAULT '',
		ip TEXT NOT NULL DEFAULT '',
		action TEXT NOT NULL,
		target TEXT NOT NULL DEFAULT '',
		details TEXT NOT NULL DEFAULT '', conn_id INTEGER DEFAULT NULL, session_id INTEGER DEFAULT NULL, prev_hash TEXT NOT NULL DEFAULT '', hash TEXT NOT NULL DEFAULT '');

CREATE TABLE app_settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL);

INSERT INTO audit_log VALUES(1,'2026-12-29T17:07:17Z',1,'demo-admin','127.0.0.1','auth.register','','{"admin":true}',NULL,NULL,'','h2:2c68b4b666049de335ac20518f1bd1cc686722defa915ac939f5447da3d0957b');
INSERT INTO audit_log VALUES(2,'2026-12-29T17:07:17Z',1,'demo-admin','127.0.0.1','security.level_changed','home','{"by":"first-run screen","from":"home","to":"home"}',NULL,NULL,'h2:2c68b4b666049de335ac20518f1bd1cc686722defa915ac939f5447da3d0957b','h2:20e7bf9d3a90b131e15bdbfbc9722f42642b2b890ea762c717773f2022ddf658');
INSERT INTO audit_log VALUES(3,'2026-12-29T17:07:17Z',1,'demo-admin','127.0.0.1','auth.login','','{"method":"register","user_agent":"demo-client/1.0"}',NULL,NULL,'h2:20e7bf9d3a90b131e15bdbfbc9722f42642b2b890ea762c717773f2022ddf658','h2:35fcf47ac4956c3804c7cbd48a12a52ca5aead25a8b9847a2a5933dfc9e251b0');
INSERT INTO audit_log VALUES(4,'2026-12-29T17:07:18Z',1,'demo-admin','127.0.0.1','auth.login_failed','','{"reason":"wrong password"}',NULL,NULL,'h2:35fcf47ac4956c3804c7cbd48a12a52ca5aead25a8b9847a2a5933dfc9e251b0','h2:285ec2464149289f7926b24d21cdfcebf70a7a47bf6d550bb4d72e7a363da77b');
INSERT INTO audit_log VALUES(5,'2026-12-29T17:07:18Z',NULL,'demo<ghost>&co','127.0.0.1','auth.login_failed','','{"reason":"unknown user"}',NULL,NULL,'h2:285ec2464149289f7926b24d21cdfcebf70a7a47bf6d550bb4d72e7a363da77b','h2:e5546a3cde4e2076ee4bdf3b054d45711c0e5b189b45e87075d4babb7d3dca99');
INSERT INTO audit_log VALUES(6,'2026-12-29T17:07:18Z',1,'demo-admin','127.0.0.1','auth.login','','{"method":"password","user_agent":"demo-client/1.0"}',NULL,NULL,'h2:e5546a3cde4e2076ee4bdf3b054d45711c0e5b189b45e87075d4babb7d3dca99','h2:d57bfebbd9ef29dbdd1728a07afac08f9443c386d15c6f9cd28111ecbc7b8682');
INSERT INTO audit_log VALUES(7,'2026-12-29T17:07:18Z',1,'demo-admin','127.0.0.1','admin.user_created','demo-user','{"admin":false,"must_change_password":true,"recording_level":"","role":"user"}',NULL,NULL,'h2:d57bfebbd9ef29dbdd1728a07afac08f9443c386d15c6f9cd28111ecbc7b8682','h2:7c8fe5876400942d6477a80b0cdca3996013a18ef294b18f9c0221e8886f6304');
INSERT INTO audit_log VALUES(8,'2026-12-29T17:07:18Z',2,'demo-user','127.0.0.1','auth.login_failed','','{"reason":"wrong password"}',NULL,NULL,'h2:7c8fe5876400942d6477a80b0cdca3996013a18ef294b18f9c0221e8886f6304','h2:a07e914d168c4a356f6dc0d8b576e3df0327911ece7c3e13acce9a2f96ab5161');
INSERT INTO audit_log VALUES(9,'2026-12-29T17:07:18Z',1,'demo-admin','127.0.0.1','admin.settings','','{"audit_retention_days":"30"}',NULL,NULL,'h2:a07e914d168c4a356f6dc0d8b576e3df0327911ece7c3e13acce9a2f96ab5161','h2:0fa0fbb6fc7f9059d09de297ac42fce52a4cabd801db4461e7228332c19d529b');
INSERT INTO audit_log VALUES(10,'2026-12-29T17:07:18Z',1,'demo-admin','127.0.0.1','admin.audit_verify','','{"broken_at":0,"checked":9,"ok":true}',NULL,NULL,'h2:0fa0fbb6fc7f9059d09de297ac42fce52a4cabd801db4461e7228332c19d529b','h2:ab74119345a953b89e87a2f3f522c107d63b692de44ce7c3a28bb653dba25acb');
INSERT INTO audit_log VALUES(11,'2026-12-29T17:07:18Z',1,'demo-admin','127.0.0.1','auth.logout','','',NULL,NULL,'h2:ab74119345a953b89e87a2f3f522c107d63b692de44ce7c3a28bb653dba25acb','h2:6dcc25c0d7a34075ebde0079b0c7fc5b95333c931034f7e5590d0f6f6173b33c');
INSERT INTO app_settings VALUES('_audit_mark','{"first_id":1,"first_ts":"2026-12-29T17:07:17Z","last_id":11,"last_ts":"2026-12-29T17:07:18Z","hash":"h2:6dcc25c0d7a34075ebde0079b0c7fc5b95333c931034f7e5590d0f6f6173b33c","keyed_from":1,"mac":"e0d9eb63712aa8412a01a63d6168a0df185332a93fd14e8c45834c1203927e7b"}');
